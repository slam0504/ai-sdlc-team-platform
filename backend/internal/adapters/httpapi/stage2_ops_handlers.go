package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	domainops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type startPlanFromFeedbackRequest struct {
	VisibilityGroup string `json:"visibility_group"`
}

type opsMetricDTO struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Delta string `json:"delta"`
}

type opsFeedbackItemDTO struct {
	FeedbackID    string    `json:"feedback_id"`
	BUID          string    `json:"bu_id"`
	WeekStart     time.Time `json:"week_start"`
	Source        string    `json:"source"`
	Category      string    `json:"category"`
	Severity      string    `json:"severity"`
	Title         string    `json:"title"`
	Summary       string    `json:"summary"`
	MetricDelta   string    `json:"metric_delta,omitempty"`
	SuggestedGoal string    `json:"suggested_goal,omitempty"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

type opsWeeklyReportDTO struct {
	ReportID  string               `json:"report_id"`
	BUID      string               `json:"bu_id"`
	WeekStart time.Time            `json:"week_start"`
	Title     string               `json:"title"`
	Summary   string               `json:"summary"`
	Metrics   []opsMetricDTO       `json:"metrics"`
	Items     []opsFeedbackItemDTO `json:"items"`
	CreatedAt time.Time            `json:"created_at"`
}

func toOpsWeeklyReportDTO(rep domainops.WeeklyReport) opsWeeklyReportDTO {
	metrics := make([]opsMetricDTO, 0, len(rep.Metrics))
	for _, m := range rep.Metrics {
		metrics = append(metrics, opsMetricDTO{Name: m.Name, Value: m.Value, Delta: m.Delta})
	}
	items := make([]opsFeedbackItemDTO, 0, len(rep.Items))
	for _, it := range rep.Items {
		items = append(items, opsFeedbackItemDTO{
			FeedbackID: it.ID, BUID: it.BUID, WeekStart: it.WeekStart, Source: it.Source,
			Category: it.Category, Severity: string(it.Severity), Title: it.Title, Summary: it.Summary,
			MetricDelta: it.MetricDelta, SuggestedGoal: it.SuggestedGoal, Status: string(it.Status),
			CreatedAt: it.CreatedAt,
		})
	}
	return opsWeeklyReportDTO{
		ReportID: rep.ID, BUID: rep.BUID, WeekStart: rep.WeekStart, Title: rep.Title,
		Summary: rep.Summary, Metrics: metrics, Items: items, CreatedAt: rep.CreatedAt,
	}
}

func (h *Stage2Handler) handleListOpsFeedback(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authorizeStage2Read(r, buID, "ops:feedback_read", "ops_feedback")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	reports, err := h.opsSvc.ListWeeklyReports(r.Context(), principal, buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	out := make([]opsWeeklyReportDTO, 0, len(reports))
	for _, rep := range reports {
		out = append(out, toOpsWeeklyReportDTO(rep))
	}
	writeJSON(w, http.StatusOK, map[string]any{"bu_id": buID, "reports": out})
}

func (h *Stage2Handler) handleStartPlanFromFeedback(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	feedbackID := strings.TrimSpace(r.PathValue("feedback_id"))
	principal, err := h.authorizeStage2Write(r, buID, "ops:feedback_write", "ops_feedback")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	opName := "stage2_start_plan_from_feedback:" + feedbackID
	// Enforce full Plan Group ACL (including auto-accumulated source_groups) BEFORE IdempotencyStore fingerprint check.
	if err := h.checkExistingIdempotentPlanACL(r.Context(), principal, buID, opName, r.Header.Get("Idempotency-Key")); err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	runner := func(ctx context.Context, idem auditstore.IdempotencyStore, key auditstore.IdempotencyKey, fp string, exp time.Time, fn func(context.Context) (txkit.IdempotentActionResult, error)) (txkit.IdempotentReplayResult, error) {
		res, err := h.idemExec.ExecuteIdempotent(ctx, idem, key, fp, exp, fn)
		if err != nil {
			return res, err
		}
		if err := h.verifyReplayedPlanACL(ctx, principal, buID, res); err != nil {
			return txkit.IdempotentReplayResult{}, err
		}
		return res, nil
	}
	serveIdempotentWrite(w, r, principal, buID, opName, h.idem, runner, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req startPlanFromFeedbackRequest
		var fp string
		if len(bytes.TrimSpace(rawBody)) == 0 {
			fp = hashRequestBody([]byte("{}"))
		} else {
			fp, err = decodeStrictJSON(rawBody, &req)
			if err != nil {
				return nil, "", err
			}
		}
		if err := h.checkPlanCreateGroups(r.Context(), principal, buID, req.VisibilityGroup, nil); err != nil {
			return nil, "", err
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			if expectedVer != 0 {
				return 0, nil, "", 0, errorsx.New(errorsx.CodeConflict, `If-Match must be "0" when starting a plan from feedback`)
			}
			created, err := h.opsSvc.StartPlanFromFeedback(txCtx, principal, buID, feedbackID, req.VisibilityGroup)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusCreated, toPlanResponse(created), created.ID, int64(created.Version), nil
		}, fp, nil
	})
}
