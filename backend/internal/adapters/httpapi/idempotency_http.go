package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type idempotentWriteRunner func(
	ctx context.Context,
	idem auditstore.IdempotencyStore,
	key auditstore.IdempotencyKey,
	fingerprint string,
	expiresAt time.Time,
	fn func(txCtx context.Context) (txkit.IdempotentActionResult, error),
) (txkit.IdempotentReplayResult, error)

type preparedWriteFunc func(txCtx context.Context) (status int, resp any, aggID string, version int64, err error)

func serveIdempotentWrite(
	w http.ResponseWriter,
	r *http.Request,
	principal identity.Principal,
	buID string,
	operation string,
	idem auditstore.IdempotencyStore,
	runner idempotentWriteRunner,
	prepare func(rawBody []byte, expectedVersion int64) (preparedWriteFunc, string, error),
) {
	expectedVersion, idemKey, err := parseWriteHeaders(r)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	execInTx, fingerprint, err := prepare(rawBody, expectedVersion)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	scope := auditstore.IdempotencyKey{
		PrincipalUserID: idempotencyPrincipalID(principal),
		BUID:            buID,
		Operation:       operation,
		Key:             idemKey,
	}

	res, err := runner(
		r.Context(),
		idem,
		scope,
		fingerprint,
		time.Now().UTC().Add(24*time.Hour),
		func(txCtx context.Context) (txkit.IdempotentActionResult, error) {
			st, resp, aggID, version, err := execInTx(txCtx)
			if err != nil {
				return txkit.IdempotentActionResult{}, err
			}
			respBytes, err := json.Marshal(resp)
			if err != nil {
				return txkit.IdempotentActionResult{}, err
			}
			canonBody, err := txkit.CanonicalJSON(respBytes)
			if err != nil {
				canonBody = bytes.TrimSpace(respBytes)
			}
			return txkit.IdempotentActionResult{
				Status:           st,
				ResponseBody:     canonBody,
				AggregateID:      aggID,
				ResultingVersion: version,
			}, nil
		},
	)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	if res.ResultingVersion > 0 {
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", res.ResultingVersion))
	}
	if res.Status >= 400 {
		w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	w.WriteHeader(res.Status)
	outBody, err := txkit.CanonicalJSON(res.ResponseBody)
	if err != nil {
		outBody = bytes.TrimSpace(res.ResponseBody)
	}
	_, _ = w.Write(outBody)
}
