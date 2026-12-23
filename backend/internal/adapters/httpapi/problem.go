package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/errorsx/httpx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

const problemBaseURI = "https://sdlc-control-plane.internal/problems/"

type payloadTooLargeError struct {
	limitBytes int64
}

func (e *payloadTooLargeError) Error() string {
	return fmt.Sprintf("request body exceeds maximum allowed size of %d bytes", e.limitBytes)
}

// ProblemDetails represents RFC 9457 application/problem+json payloads.
type ProblemDetails struct {
	Type            string `json:"type"`
	Title           string `json:"title"`
	Status          int    `json:"status"`
	Detail          string `json:"detail"`
	Instance        string `json:"instance,omitempty"`
	Code            string `json:"code,omitempty"`
	AggregateID     string `json:"aggregate_id,omitempty"`
	ExpectedVersion *int64 `json:"expected_version,omitempty"`
	CurrentVersion  *int64 `json:"current_version,omitempty"`
	CurrentETag     string `json:"current_etag,omitempty"`
}

// WriteProblem translates err into an RFC 9457 application/problem+json response.
func WriteProblem(w http.ResponseWriter, r *http.Request, err error) {
	pd := translateProblem(r, err)
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(pd.Status)
	_ = json.NewEncoder(w).Encode(pd)
}

func translateProblem(r *http.Request, err error) ProblemDetails {
	instance := ""
	if r != nil && r.URL != nil {
		instance = r.URL.Path
	}

	var tooLarge *payloadTooLargeError
	if errors.As(err, &tooLarge) {
		return ProblemDetails{
			Type:     problemBaseURI + "payload-too-large",
			Title:    http.StatusText(http.StatusRequestEntityTooLarge),
			Status:   http.StatusRequestEntityTooLarge,
			Detail:   tooLarge.Error(),
			Instance: instance,
			Code:     "PAYLOAD_TOO_LARGE",
		}
	}

	var ex *errorsx.Error
	if errors.As(err, &ex) {
		status := httpx.StatusFromCode(ex.Code)
		if ex.Code == errorsx.CodeConflict {
			if pd, ok := conflictProblemFromErrorsx(ex, instance); ok {
				return pd
			}
		}
		detail := ex.Message
		if status >= http.StatusInternalServerError {
			detail = "internal server error"
		}
		return ProblemDetails{
			Type:     problemBaseURI + string(ex.Code),
			Title:    http.StatusText(status),
			Status:   status,
			Detail:   detail,
			Instance: instance,
			Code:     string(ex.Code),
		}
	}

	var conflict *auditstore.ConcurrencyConflictError
	if errors.As(err, &conflict) {
		exp := conflict.ExpectedVersion
		cur := conflict.CurrentVersion
		return ProblemDetails{
			Type:            problemBaseURI + "concurrency-conflict",
			Title:           "Optimistic Locking Conflict",
			Status:          http.StatusConflict,
			Detail:          conflict.Error(),
			Instance:        instance,
			Code:            "CONCURRENCY_CONFLICT",
			AggregateID:     conflict.AggregateID,
			ExpectedVersion: &exp,
			CurrentVersion:  &cur,
			CurrentETag:     fmt.Sprintf("\"%d\"", cur),
		}
	}

	var rv *ddd.RuleViolation
	if errors.As(err, &rv) {
		return ProblemDetails{
			Type:     problemBaseURI + "rule-violation",
			Title:    "Business Rule Violation",
			Status:   http.StatusUnprocessableEntity,
			Detail:   rv.Message,
			Instance: instance,
			Code:     rv.Code,
		}
	}

	if errors.Is(err, auditstore.ErrNotFound) {
		return ProblemDetails{
			Type:     problemBaseURI + string(errorsx.CodeNotFound),
			Title:    http.StatusText(http.StatusNotFound),
			Status:   http.StatusNotFound,
			Detail:   err.Error(),
			Instance: instance,
			Code:     string(errorsx.CodeNotFound),
		}
	}

	return ProblemDetails{
		Type:     problemBaseURI + string(errorsx.CodeInternal),
		Title:    http.StatusText(http.StatusInternalServerError),
		Status:   http.StatusInternalServerError,
		Detail:   "internal server error",
		Instance: instance,
		Code:     string(errorsx.CodeInternal),
	}
}

func conflictProblemFromErrorsx(ex *errorsx.Error, instance string) (ProblemDetails, bool) {
	if ex.Details == nil {
		return ProblemDetails{}, false
	}
	cur, hasCur := int64FromDetail(ex.Details["current_version"])
	exp, hasExp := int64FromDetail(ex.Details["expected_version"])
	aggID, _ := ex.Details["aggregate_id"].(string)
	if !hasCur || !hasExp {
		return ProblemDetails{}, false
	}
	return ProblemDetails{
		Type:            problemBaseURI + "concurrency-conflict",
		Title:           "Optimistic Locking Conflict",
		Status:          http.StatusConflict,
		Detail:          ex.Message,
		Instance:        instance,
		Code:            "CONCURRENCY_CONFLICT",
		AggregateID:     aggID,
		ExpectedVersion: &exp,
		CurrentVersion:  &cur,
		CurrentETag:     fmt.Sprintf("\"%d\"", cur),
	}, true
}

func int64FromDetail(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		return int64(n), true
	default:
		return 0, false
	}
}
