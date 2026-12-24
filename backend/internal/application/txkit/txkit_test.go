package txkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type spyTxManager struct {
	withinCalls int
}

func (s *spyTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	s.withinCalls++
	return fn(ctx)
}

type spyIdemStore struct {
	recs      map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord
	ops       []string
	lockCalls int
	getCalls  int
	saveCalls int
}

func newSpyIdemStore() *spyIdemStore {
	return &spyIdemStore{recs: make(map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord)}
}

func (s *spyIdemStore) LockScope(_ context.Context, _ auditstore.IdempotencyKey) error {
	s.lockCalls++
	s.ops = append(s.ops, "LockScope")
	return nil
}

func (s *spyIdemStore) Get(_ context.Context, key auditstore.IdempotencyKey) (auditstore.IdempotencyRecord, bool, error) {
	s.getCalls++
	s.ops = append(s.ops, "Get")
	rec, ok := s.recs[key]
	return rec, ok, nil
}

func (s *spyIdemStore) Save(_ context.Context, rec auditstore.IdempotencyRecord) error {
	s.saveCalls++
	s.ops = append(s.ops, "Save")
	s.recs[rec.Scope] = rec
	return nil
}

func TestExecuteIdempotent_FirstRunAndReplayAndOrder(t *testing.T) {
	tx := &spyTxManager{}
	idem := newSpyIdemStore()
	exec := NewIdempotentExecutor(tx)
	key := auditstore.IdempotencyKey{
		PrincipalUserID: "usr-1",
		BUID:            "bu-alpha",
		Operation:       "create_node",
		Key:             "550e8400-e29b-41d4-a716-446655440000",
	}
	expires := time.Now().UTC().Add(time.Hour)

	actionCalls := 0
	first, err := exec.ExecuteIdempotent(context.Background(), idem, key, "fp-abc", expires, func(txCtx context.Context) (IdempotentActionResult, error) {
		actionCalls++
		return IdempotentActionResult{
			Status:           201,
			ResponseBody:     json.RawMessage(`{"id":"node-1"}`),
			AggregateID:      "node-1",
			ResultingVersion: 1,
		}, nil
	})
	if err != nil {
		t.Fatalf("first execute failed: %v", err)
	}
	if first.Replayed || first.Status != 201 || first.ResultingVersion != 1 || actionCalls != 1 {
		t.Fatalf("unexpected first result: %+v actionCalls=%d", first, actionCalls)
	}
	if strings.Join(idem.ops, ",") != "LockScope,Get,Save" {
		t.Fatalf("unexpected idempotency call order: %v", idem.ops)
	}

	replay, err := exec.ExecuteIdempotent(context.Background(), idem, key, "fp-abc", expires, func(txCtx context.Context) (IdempotentActionResult, error) {
		actionCalls++
		return IdempotentActionResult{}, errors.New("must not run on replay")
	})
	if err != nil {
		t.Fatalf("replay execute failed: %v", err)
	}
	if !replay.Replayed || replay.Status != 201 || string(replay.ResponseBody) != `{"id":"node-1"}` || actionCalls != 1 {
		t.Fatalf("unexpected replay result: %+v actionCalls=%d", replay, actionCalls)
	}
}

func TestExecuteIdempotent_PayloadMismatchAndFailureSkipsSave(t *testing.T) {
	tx := &spyTxManager{}
	idem := newSpyIdemStore()
	exec := NewIdempotentExecutor(tx)
	key := auditstore.IdempotencyKey{
		PrincipalUserID: "usr-1",
		BUID:            "bu-alpha",
		Operation:       "revise_node",
		Key:             "550e8400-e29b-41d4-a716-446655440001",
	}
	expires := time.Now().UTC().Add(time.Hour)

	// Failure inside fn must NOT write to IdempotencyStore.
	boom := errors.New("domain validation failed")
	_, err := exec.ExecuteIdempotent(context.Background(), idem, key, "fp-1", expires, func(context.Context) (IdempotentActionResult, error) {
		return IdempotentActionResult{}, boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
	if idem.saveCalls != 0 {
		t.Fatalf("saveCalls = %d, want 0 when action fails", idem.saveCalls)
	}

	// Succeed with fp-1, then mismatch with fp-2.
	if _, err := exec.ExecuteIdempotent(context.Background(), idem, key, "fp-1", expires, func(context.Context) (IdempotentActionResult, error) {
		return IdempotentActionResult{Status: 200, ResponseBody: json.RawMessage(`{"ok":true}`)}, nil
	}); err != nil {
		t.Fatalf("seed execute failed: %v", err)
	}

	_, err = exec.ExecuteIdempotent(context.Background(), idem, key, "fp-2", expires, func(context.Context) (IdempotentActionResult, error) {
		t.Fatal("fn must not execute on fingerprint mismatch")
		return IdempotentActionResult{}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "IDEMPOTENCY_PAYLOAD_MISMATCH") {
		t.Fatalf("expected IDEMPOTENCY_PAYLOAD_MISMATCH, got %v", err)
	}
}

func TestExecuteIdempotent_CallerAuthzPrecheckContract(t *testing.T) {
	tx := &spyTxManager{}
	idem := newSpyIdemStore()
	exec := NewIdempotentExecutor(tx)
	key := auditstore.IdempotencyKey{
		PrincipalUserID: "usr-revoked",
		BUID:            "bu-alpha",
		Operation:       "create_node",
		Key:             "550e8400-e29b-41d4-a716-446655440002",
	}
	// Seed cached record to prove pre-authz failure never reaches LockScope/Get.
	idem.recs[key] = auditstore.IdempotencyRecord{
		Scope:              key,
		RequestFingerprint: "fp-valid",
		ResponseStatus:     201,
		ResponseBody:       json.RawMessage(`{"cached":true}`),
	}

	handleAuthorizedWrite := func(authorized bool) (IdempotentReplayResult, error) {
		if !authorized {
			return IdempotentReplayResult{}, errorsx.New(errorsx.CodeForbidden, "access denied")
		}
		return exec.ExecuteIdempotent(context.Background(), idem, key, "fp-valid", time.Now().UTC().Add(time.Hour), func(context.Context) (IdempotentActionResult, error) {
			return IdempotentActionResult{}, nil
		})
	}

	_, err := handleAuthorizedWrite(false)
	if errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected CodeForbidden, got %v", err)
	}
	if tx.withinCalls != 0 || idem.lockCalls != 0 || idem.getCalls != 0 {
		t.Fatalf("authz failure touched txkit/idempotency: within=%d lock=%d get=%d", tx.withinCalls, idem.lockCalls, idem.getCalls)
	}
}

type customTypedResponse struct {
	NodeID  string   `json:"node_id"`
	Version int64    `json:"version"`
	Tags    []string `json:"tags"`
}

func TestExecuteIdempotent_GenericTypedStructAndRawBytesPreserved(t *testing.T) {
	tx := &spyTxManager{}
	idem := newSpyIdemStore()
	expires := time.Now().UTC().Add(time.Hour)
	key := auditstore.IdempotencyKey{
		PrincipalUserID: "usr-1",
		BUID:            "bu-alpha",
		Operation:       "typed_op",
		Key:             "550e8400-e29b-41d4-a716-446655440010",
	}

	actionCalls := 0
	first, err := ExecuteIdempotent[customTypedResponse](
		context.Background(),
		tx,
		idem,
		key,
		"fp-typed-1",
		expires,
		func(context.Context) (TypedActionResult[customTypedResponse], error) {
			actionCalls++
			return TypedActionResult[customTypedResponse]{
				Status:           201,
				Response:         customTypedResponse{NodeID: "node-9", Version: 3, Tags: []string{"a", "b"}},
				AggregateID:      "node-9",
				ResultingVersion: 3,
			}, nil
		},
	)
	if err != nil {
		t.Fatalf("first generic execute failed: %v", err)
	}
	if first.Replayed || first.Status != 201 || first.ResultingVersion != 3 || first.Response.NodeID != "node-9" || actionCalls != 1 {
		t.Fatalf("unexpected first generic result: %+v actionCalls=%d", first, actionCalls)
	}
	if strings.Join(idem.ops, ",") != "LockScope,Get,Save" {
		t.Fatalf("unexpected idempotency call order: %v", idem.ops)
	}

	// Replay decodes back into strongly-typed customTypedResponse without invoking fn.
	replay, err := ExecuteIdempotent[customTypedResponse](
		context.Background(),
		tx,
		idem,
		key,
		"fp-typed-1",
		expires,
		func(context.Context) (TypedActionResult[customTypedResponse], error) {
			actionCalls++
			return TypedActionResult[customTypedResponse]{}, errors.New("must not run on replay")
		},
	)
	if err != nil {
		t.Fatalf("replay generic execute failed: %v", err)
	}
	if !replay.Replayed || replay.Status != 201 || replay.ResultingVersion != 3 ||
		replay.Response.NodeID != "node-9" || replay.Response.Version != 3 ||
		len(replay.Response.Tags) != 2 || replay.Response.Tags[0] != "a" || replay.Response.Tags[1] != "b" ||
		actionCalls != 1 {
		t.Fatalf("unexpected replay generic result: %+v actionCalls=%d", replay, actionCalls)
	}

	// Fingerprint mismatch returns IDEMPOTENCY_PAYLOAD_MISMATCH.
	_, err = ExecuteIdempotent[customTypedResponse](
		context.Background(),
		tx,
		idem,
		key,
		"fp-typed-other",
		expires,
		func(context.Context) (TypedActionResult[customTypedResponse], error) {
			t.Fatal("fn must not execute on mismatch")
			return TypedActionResult[customTypedResponse]{}, nil
		},
	)
	if err == nil || !strings.Contains(err.Error(), "IDEMPOTENCY_PAYLOAD_MISMATCH") {
		t.Fatalf("expected IDEMPOTENCY_PAYLOAD_MISMATCH, got %v", err)
	}

	// Action failure skips Save.
	failKey := auditstore.IdempotencyKey{PrincipalUserID: "usr-1", BUID: "bu-alpha", Operation: "typed_fail", Key: "550e8400-e29b-41d4-a716-446655440011"}
	boom := errors.New("typed action failed")
	prevSaveCalls := idem.saveCalls
	_, err = ExecuteIdempotent[customTypedResponse](
		context.Background(),
		tx,
		idem,
		failKey,
		"fp-fail",
		expires,
		func(context.Context) (TypedActionResult[customTypedResponse], error) {
			return TypedActionResult[customTypedResponse]{}, boom
		},
	)
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom, got %v", err)
	}
	if idem.saveCalls != prevSaveCalls {
		t.Fatalf("saveCalls changed from %d to %d on failure", prevSaveCalls, idem.saveCalls)
	}

	// json.RawMessage preserves exact bytes (no key reordering or whitespace stripping).
	rawKey := auditstore.IdempotencyKey{PrincipalUserID: "usr-1", BUID: "bu-alpha", Operation: "raw_op", Key: "550e8400-e29b-41d4-a716-446655440012"}
	rawBytes := json.RawMessage(`{ "z": 1, "a": 2 }`)
	if _, err := ExecuteIdempotent[json.RawMessage](
		context.Background(),
		tx,
		idem,
		rawKey,
		"fp-raw",
		expires,
		func(context.Context) (TypedActionResult[json.RawMessage], error) {
			return TypedActionResult[json.RawMessage]{Status: 200, Response: rawBytes}, nil
		},
	); err != nil {
		t.Fatalf("raw first execute failed: %v", err)
	}
	rawReplay, err := ExecuteIdempotent[json.RawMessage](
		context.Background(),
		tx,
		idem,
		rawKey,
		"fp-raw",
		expires,
		func(context.Context) (TypedActionResult[json.RawMessage], error) {
			return TypedActionResult[json.RawMessage]{}, errors.New("must not run on raw replay")
		},
	)
	if err != nil {
		t.Fatalf("raw replay failed: %v", err)
	}
	if string(rawReplay.Response) != string(rawBytes) {
		t.Fatalf("raw bytes reordered/modified: got=%q want=%q", rawReplay.Response, rawBytes)
	}
}

func TestWrapConflict(t *testing.T) {
	plain := errors.New("other error")
	if got := WrapConflict(plain); !errors.Is(got, plain) || errorsx.CodeOf(got) == errorsx.CodeConflict {
		t.Fatalf("non-conflict error was altered: %v", got)
	}

	wrapped := WrapConflict(&auditstore.ConcurrencyConflictError{
		AggregateID:     "node-42",
		ExpectedVersion: 2,
		CurrentVersion:  5,
	})
	if errorsx.CodeOf(wrapped) != errorsx.CodeConflict {
		t.Fatalf("expected CodeConflict, got %v", errorsx.CodeOf(wrapped))
	}
	var ex *errorsx.Error
	if !errors.As(wrapped, &ex) {
		t.Fatalf("expected *errorsx.Error, got %T", wrapped)
	}
	if ex.Details["current_version"] != int64(5) ||
		ex.Details["expected_version"] != int64(2) ||
		ex.Details["aggregate_id"] != "node-42" {
		t.Fatalf("unexpected conflict details: %+v", ex.Details)
	}
}

func TestParseIfMatchVersionAndIdempotencyUUID(t *testing.T) {
	validIfMatch := []struct {
		raw  string
		want int64
	}{
		{`"0"`, 0},
		{`  "12" `, 12},
	}
	for _, tc := range validIfMatch {
		got, err := ParseIfMatchVersion(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("ParseIfMatchVersion(%q) = (%d, %v), want (%d, nil)", tc.raw, got, err, tc.want)
		}
	}

	invalidIfMatch := []string{"", "   ", "*", `"*"`, "0", "12", `"-1"`, `"abc"`, `"1.0"`, `W/"1"`}
	for _, raw := range invalidIfMatch {
		if _, err := ParseIfMatchVersion(raw); errorsx.CodeOf(err) != errorsx.CodeInvalidArgument {
			t.Fatalf("ParseIfMatchVersion(%q) code = %v, want CodeInvalidArgument", raw, errorsx.CodeOf(err))
		}
	}

	gotUUID, err := ParseIdempotencyUUID("  550E8400-E29B-41D4-A716-446655440000 ")
	if err != nil || gotUUID != "550e8400-e29b-41d4-a716-446655440000" {
		t.Fatalf("ParseIdempotencyUUID uppercase = (%q, %v)", gotUUID, err)
	}
	for _, bad := range []string{"", "   ", "not-a-uuid", "12345"} {
		if _, err := ParseIdempotencyUUID(bad); errorsx.CodeOf(err) != errorsx.CodeInvalidArgument {
			t.Fatalf("ParseIdempotencyUUID(%q) code = %v, want CodeInvalidArgument", bad, errorsx.CodeOf(err))
		}
	}

	// ParseStrictUUID enforces strict 36-char hyphenated UUID (MCP contract), rejecting compact/braced/URN forms.
	strictGot, err := ParseStrictUUID("  550E8400-E29B-41D4-A716-446655440000 ")
	if err != nil || strictGot != "550e8400-e29b-41d4-a716-446655440000" {
		t.Fatalf("ParseStrictUUID uppercase = (%q, %v)", strictGot, err)
	}
	for _, bad := range []string{
		"",
		"   ",
		"not-a-uuid",
		"550e8400e29b41d4a716446655440000",
		"{550e8400-e29b-41d4-a716-446655440000}",
		"urn:uuid:550e8400-e29b-41d4-a716-446655440000",
	} {
		if _, err := ParseStrictUUID(bad); errorsx.CodeOf(err) != errorsx.CodeInvalidArgument {
			t.Fatalf("ParseStrictUUID(%q) code = %v, want CodeInvalidArgument", bad, errorsx.CodeInvalidArgument)
		}
	}
}

type fakeAggregate struct {
	events  []ddd.DomainEvent
	cleared bool
}

func (f *fakeAggregate) DomainEvents() []ddd.DomainEvent { return f.events }
func (f *fakeAggregate) ClearEvents()                    { f.cleared = true; f.events = nil }

type fakeEventStore struct {
	inputs []auditstore.AppendInput
	err    error
}

func (f *fakeEventStore) Append(_ context.Context, in auditstore.AppendInput) (auditstore.EventEnvelope, error) {
	if f.err != nil {
		return auditstore.EventEnvelope{}, f.err
	}
	f.inputs = append(f.inputs, in)
	seq := int64(len(f.inputs))
	return auditstore.EventEnvelope{EventSeq: seq, AggregateVersion: in.ExpectedVersion + 1}, nil
}
func (f *fakeEventStore) ListEvents(context.Context, string, int) ([]auditstore.EventEnvelope, error) {
	return nil, nil
}
func (f *fakeEventStore) ListAggregateEvents(context.Context, string, string) ([]auditstore.EventEnvelope, error) {
	return nil, nil
}
func (f *fakeEventStore) ReadChainHead(context.Context) (auditstore.ChainHead, error) {
	return auditstore.ChainHead{}, nil
}
func (f *fakeEventStore) VerifyHashChain(context.Context) (auditstore.ChainVerificationResult, error) {
	return auditstore.ChainVerificationResult{Valid: true}, nil
}

func TestAppendAggregateEvents(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 123456789, time.FixedZone("CST", 8*3600))
	agg := &fakeAggregate{
		events: []ddd.DomainEvent{
			ddd.BaseEvent{ID: "evt-1", Name: "NodeCreated", AggregateKey: "node-1", AggregateKind: "decision_node", At: now, Ver: 1},
			ddd.BaseEvent{ID: "", Name: "NodeUpdated", AggregateKey: "node-1", AggregateKind: "decision_node", Ver: 2},
		},
	}
	es := &fakeEventStore{}
	seq := 0
	gen := idgen.GeneratorFunc(func() string { seq++; return "gen-" + string(rune('a'+seq-1)) })

	lastSeq, err := AppendAggregateEvents(context.Background(), AppendEventsParams{
		Events:    es,
		Aggregate: agg,
		Base: auditstore.AppendInput{
			BUID:          "bu-alpha",
			AggregateType: "decision_node",
			AggregateID:   "node-1",
		},
		ExpectedBaseVersion: 0,
		Now:                 now,
		EventIDGen:          gen,
		EntityIDGen:         gen,
	})
	if err != nil {
		t.Fatalf("AppendAggregateEvents failed: %v", err)
	}
	if lastSeq != 2 || !agg.cleared || len(es.inputs) != 2 {
		t.Fatalf("unexpected state: lastSeq=%d cleared=%v inputs=%d", lastSeq, agg.cleared, len(es.inputs))
	}
	if es.inputs[0].ExpectedVersion != 0 || es.inputs[1].ExpectedVersion != 1 {
		t.Fatalf("unexpected versions: %d -> %d", es.inputs[0].ExpectedVersion, es.inputs[1].ExpectedVersion)
	}
	if es.inputs[1].EventID == "" || es.inputs[0].CausationID == "" || es.inputs[0].CorrelationID == "" {
		t.Fatalf("expected generated IDs: %+v", es.inputs)
	}
}

// referenceEventStoreCanonicalJSON duplicates postgres/eventstore.go:448-469 for golden differential testing.
func referenceEventStoreCanonicalJSON(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []byte("{}"), nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("trailing tokens after JSON value")
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func TestCanonicalJSON_GoldenDifferential(t *testing.T) {
	goldenCases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty", raw: "", want: "{}"},
		{name: "whitespace", raw: " \n\t ", want: "{}"},
		{name: "null", raw: "null", want: "null"},
		{name: "sorted_keys_and_nested", raw: `{"z":1,"a":{"d":true,"b":[3,2,1]}}`, want: `{"a":{"b":[3,2,1],"d":true},"z":1}`},
		{name: "html_unescaped_and_unicode", raw: `{"msg":"a < b & c > d","zh":"繁體中文🚀"}`, want: `{"msg":"a < b & c > d","zh":"繁體中文🚀"}`},
		{name: "numbers_preserved", raw: `{"int":9007199254740993,"dec":1.00,"sci":1e5,"neg":-0}`, want: `{"dec":1.00,"int":9007199254740993,"neg":-0,"sci":1e5}`},
	}

	for _, tc := range goldenCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CanonicalJSON(json.RawMessage(tc.raw))
			if err != nil {
				t.Fatalf("CanonicalJSON error: %v", err)
			}
			ref, err := referenceEventStoreCanonicalJSON([]byte(tc.raw))
			if err != nil {
				t.Fatalf("reference error: %v", err)
			}
			if !bytes.Equal(got, ref) {
				t.Fatalf("mismatch vs reference: got=%q ref=%q", got, ref)
			}
			if string(got) != tc.want {
				t.Fatalf("mismatch vs golden: got=%q want=%q", got, tc.want)
			}
		})
	}

	errorCases := []string{
		`{"a":1}{"b":2}`,
		`{"a":1} trailing`,
		`{"unclosed":`,
	}
	for _, raw := range errorCases {
		_, gotErr := CanonicalJSON(json.RawMessage(raw))
		_, refErr := referenceEventStoreCanonicalJSON([]byte(raw))
		if gotErr == nil || refErr == nil {
			t.Fatalf("expected both errors for %q: gotErr=%v refErr=%v", raw, gotErr, refErr)
		}
	}
}
