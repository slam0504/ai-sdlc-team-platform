package postgres

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestEventStore_ComputeEventHashGoldenVectors(t *testing.T) {
	taipeiLoc := time.FixedZone("UTC+8", 8*3600)

	const (
		goldenHash1 = "sha256:f8ba6087ff1cf625d3c0b999188ff13f390d09c53529744b4e9d3f4ce3a7f4a7"
		goldenHash2 = "sha256:f0b020a17ea29bbc143f060539a944afc3f919b50375c652d2da4aa2b61ab617"
		goldenHash3 = "sha256:a3f09a558f4a182927d77b0dbfcc47165fa0dd61af78577e5a5d6a5d216256df"
		goldenHash4 = "sha256:bb9f2baab49a56eb42d0c39f334203515139c6706637fd9946258591b85d5d00"
	)

	type goldenCase struct {
		name             string
		seq              int64
		eventID          string
		buID             string
		aggregateType    string
		aggregateID      string
		aggregateVersion int64
		eventType        string
		schemaVersion    int
		occurredAt       time.Time
		actor            identity.Actor
		causationID      string
		correlationID    string
		piiClass         string
		prevHash         string
		rawPayload       json.RawMessage
		canonicalPayload string
		wantHash         string
	}

	cases := []goldenCase{
		{
			name:             "empty_payload_genesis",
			seq:              1,
			eventID:          "01JD0000000000000000000001",
			buID:             "bu-alpha",
			aggregateType:    "decision_node",
			aggregateID:      "node-golden-1",
			aggregateVersion: 1,
			eventType:        "DecisionNodeProposed",
			schemaVersion:    1,
			occurredAt:       time.Date(2026, 12, 24, 1, 2, 3, 456789999, time.UTC),
			actor: identity.Actor{
				UserID: "usr-builder-1",
				Role:   identity.RoleBuilder,
				Via:    identity.ViaWeb,
			},
			causationID:      "cmd-golden-1",
			correlationID:    "corr-golden-1",
			piiClass:         "none",
			prevHash:         genesisPrevHash,
			rawPayload:       nil,
			canonicalPayload: `{}`,
			wantHash:         goldenHash1,
		},
		{
			name:             "nested_json_sorted_keys",
			seq:              2,
			eventID:          "01JD0000000000000000000002",
			buID:             "bu-alpha",
			aggregateType:    "decision_node",
			aggregateID:      "node-golden-1",
			aggregateVersion: 2,
			eventType:        "DecisionNodeRevised",
			schemaVersion:    2,
			occurredAt:       time.Date(2026, 12, 24, 9, 2, 3, 456789000, taipeiLoc),
			actor: identity.Actor{
				UserID: "usr-seller-1",
				Role:   identity.RoleSeller,
				Via:    identity.ViaMeetIngest,
			},
			causationID:      "cmd-golden-2",
			correlationID:    "corr-golden-2",
			piiClass:         "internal",
			prevHash:         goldenHash1,
			rawPayload:       json.RawMessage(`{"z":1,"a":{"d":true,"b":[3,2,1]},"m":null}`),
			canonicalPayload: `{"a":{"b":[3,2,1],"d":true},"m":null,"z":1}`,
			wantHash:         goldenHash2,
		},
		{
			name:             "unicode_html_and_full_18_fields_with_owner",
			seq:              3,
			eventID:          "01JD0000000000000000000003",
			buID:             "bu-beta",
			aggregateType:    "gate_decision",
			aggregateID:      "gate-golden-1",
			aggregateVersion: 1,
			eventType:        "GateApproved",
			schemaVersion:    1,
			occurredAt:       time.Date(2026, 12, 24, 15, 30, 0, 1000, time.UTC),
			actor: identity.Actor{
				UserID:      "usr-agent-1",
				Role:        identity.RoleAgent,
				Via:         identity.ViaMCP,
				OwnerUserID: "usr-owner-1",
			},
			causationID:      "cmd-golden-3",
			correlationID:    "corr-golden-3",
			piiClass:         "confidential",
			prevHash:         goldenHash2,
			rawPayload:       json.RawMessage(`{"msg":"a < b & c > d","zh":"繁體中文與架構決策🚀","meta":{"k2":"v2","k1":42}}`),
			canonicalPayload: `{"meta":{"k1":42,"k2":"v2"},"msg":"a < b & c > d","zh":"繁體中文與架構決策🚀"}`,
			wantHash:         goldenHash3,
		},
		{
			name:             "whitespace_and_integers",
			seq:              4,
			eventID:          "01JD0000000000000000000004",
			buID:             "bu-gamma",
			aggregateType:    "impact_edge",
			aggregateID:      "edge-golden-1",
			aggregateVersion: 1,
			eventType:        "ImpactEdgeLinked",
			schemaVersion:    3,
			occurredAt:       time.Date(2026, 12, 24, 23, 59, 59, 999999400, taipeiLoc),
			actor: identity.Actor{
				UserID: "usr-bu-owner-1",
				Role:   identity.RoleBUOwner,
				Via:    identity.ViaWeb,
			},
			causationID:      "cmd-golden-4",
			correlationID:    "corr-golden-4",
			piiClass:         "restricted_pii",
			prevHash:         goldenHash3,
			rawPayload:       json.RawMessage(" \n\t { \"big\": 9007199254740993, \"arr\": [ \"x\", \"y\" ] } \t "),
			canonicalPayload: `{"arr":["x","y"],"big":9007199254740993}`,
			wantHash:         goldenHash4,
		},
	}

	pool := testutil.NewTestDB(t)
	es := NewEventStore(pool)
	ctx := context.Background()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotDirect := computeEventHash(
				tc.seq,
				tc.eventID,
				tc.buID,
				tc.aggregateType,
				tc.aggregateID,
				tc.aggregateVersion,
				tc.eventType,
				tc.schemaVersion,
				tc.occurredAt,
				tc.actor,
				tc.causationID,
				tc.correlationID,
				tc.piiClass,
				tc.prevHash,
				[]byte(tc.canonicalPayload),
			)
			if gotDirect != tc.wantHash {
				t.Fatalf("computeEventHash = %q, want %q", gotDirect, tc.wantHash)
			}

			expectedVersion := tc.aggregateVersion - 1
			env, err := es.Append(ctx, auditstore.AppendInput{
				EventID:         tc.eventID,
				BUID:            tc.buID,
				AggregateType:   tc.aggregateType,
				AggregateID:     tc.aggregateID,
				ExpectedVersion: expectedVersion,
				EventType:       tc.eventType,
				SchemaVersion:   tc.schemaVersion,
				OccurredAt:      tc.occurredAt,
				Actor:           tc.actor,
				CausationID:     tc.causationID,
				CorrelationID:   tc.correlationID,
				PIIClass:        tc.piiClass,
				Payload:         tc.rawPayload,
			})
			if err != nil {
				t.Fatalf("append event: %v", err)
			}
			if env.PrevHash != tc.prevHash {
				t.Fatalf("Append PrevHash = %q, want %q", env.PrevHash, tc.prevHash)
			}
			if env.Hash != tc.wantHash {
				t.Fatalf("Append Hash = %q, want %q", env.Hash, tc.wantHash)
			}
		})
	}

	res, err := es.VerifyHashChain(ctx)
	if err != nil {
		t.Fatalf("verify hash chain: %v", err)
	}
	if !res.Valid || res.TotalEvents != int64(len(cases)) || res.LastHash != goldenHash4 {
		t.Fatalf("expected valid chain with %d events ending at %s, got %+v", len(cases), goldenHash4, res)
	}
}
