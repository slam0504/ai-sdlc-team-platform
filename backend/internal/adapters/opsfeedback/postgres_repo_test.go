package opsfeedback_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	ddd "github.com/slam0504/go-ddd-core/domain"

	adapterops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	ports "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func seedOpsTestBUs(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	decRepo := postgres.NewDecisionRepository(pool)
	for _, bu := range []auditstore.BusinessUnitView{
		{BUID: "bu-alpha", Name: "Alpha", VisibilityGroup: "grp-alpha-core"},
		{BUID: "bu-beta", Name: "Beta", VisibilityGroup: "grp-beta-core"},
	} {
		if err := decRepo.UpsertBusinessUnit(ctx, bu); err != nil {
			t.Fatalf("upsert bu %s: %v", bu.BUID, err)
		}
	}
}

func countTableRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestPostgresRepository_WeeklyReportAndFeedbackCRUD(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedOpsTestBUs(t, ctx, pool)

	repo := adapterops.NewPostgresRepository(pool)
	week := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

	openItem, err := domain.NewFeedbackItem(domain.NewFeedbackItemParams{
		ID:            "fb-crud-1",
		BUID:          "bu-alpha",
		WeekStart:     week,
		Source:        "support_ticket",
		Category:      "onboarding",
		Severity:      domain.SeverityHigh,
		Title:         "SSO onboarding failure",
		Summary:       "14% trials fail SAML validation",
		MetricDelta:   "-14% activation",
		SuggestedGoal: "Fix SAML validation UX",
		Status:        domain.StatusOpen,
		CreatedAt:     week.Add(2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("NewFeedbackItem open: %v", err)
	}
	resolvedItem, err := domain.NewFeedbackItem(domain.NewFeedbackItemParams{
		ID:        "fb-crud-2",
		BUID:      "bu-alpha",
		WeekStart: week,
		Source:    "telemetry_alert",
		Category:  "latency",
		Severity:  domain.SeverityLow,
		Title:     "Cache warm-up spike",
		Summary:   "Resolved after CDN tune",
		Status:    domain.StatusResolved,
		CreatedAt: week.Add(3 * time.Hour),
	})
	if err != nil {
		t.Fatalf("NewFeedbackItem resolved: %v", err)
	}

	report, err := domain.NewWeeklyReport(domain.NewWeeklyReportParams{
		ID:        "rep-crud-1",
		BUID:      "bu-alpha",
		WeekStart: week,
		Title:     "Alpha W52",
		Summary:   "Initial summary",
		Metrics:   []domain.MetricSnapshot{{Name: "Activation", Value: "62%", Delta: "-14%"}},
		Items:     []domain.FeedbackItem{openItem, resolvedItem},
		CreatedAt: week.Add(4 * time.Hour),
	})
	if err != nil {
		t.Fatalf("NewWeeklyReport: %v", err)
	}
	if err := repo.UpsertWeeklyReport(ctx, report); err != nil {
		t.Fatalf("UpsertWeeklyReport: %v", err)
	}

	reports, err := repo.ListWeeklyReports(ctx, "bu-alpha")
	if err != nil {
		t.Fatalf("ListWeeklyReports: %v", err)
	}
	if len(reports) != 1 || len(reports[0].Items) != 2 || len(reports[0].Metrics) != 1 {
		t.Fatalf("ListWeeklyReports unexpected result: %+v", reports)
	}

	gotItem, err := repo.GetFeedbackItem(ctx, "bu-alpha", "fb-crud-1")
	if err != nil {
		t.Fatalf("GetFeedbackItem: %v", err)
	}
	if gotItem.Title != openItem.Title || gotItem.Status != domain.StatusOpen || gotItem.SuggestedGoal != openItem.SuggestedGoal {
		t.Fatalf("GetFeedbackItem mismatch: %+v", gotItem)
	}

	// Upsert same report ID updates cleanly without duplicating rows
	report.Title = "Alpha W52 Updated"
	report.Items[0].Title = "SSO onboarding failure (v2)"
	if err := repo.UpsertWeeklyReport(ctx, report); err != nil {
		t.Fatalf("UpsertWeeklyReport update: %v", err)
	}
	if got := countTableRows(t, ctx, pool, "ops_feedback_reports"); got != 1 {
		t.Fatalf("report count = %d, want 1", got)
	}
	if got := countTableRows(t, ctx, pool, "ops_feedback"); got != 2 {
		t.Fatalf("feedback count = %d, want 2", got)
	}

	// Link open item to a Plan
	if err := repo.MarkFeedbackLinkedToPlan(ctx, "bu-alpha", "fb-crud-1", "plan-alpha-42"); err != nil {
		t.Fatalf("MarkFeedbackLinkedToPlan: %v", err)
	}
	linkedItem, err := repo.GetFeedbackItem(ctx, "bu-alpha", "fb-crud-1")
	if err != nil {
		t.Fatalf("GetFeedbackItem after link: %v", err)
	}
	if linkedItem.Status != domain.StatusPlanned {
		t.Fatalf("linkedItem.Status = %s, want planned", linkedItem.Status)
	}
	var linkedPlanID string
	if err := pool.QueryRow(ctx, `SELECT linked_plan_id FROM ops_feedback WHERE bu_id = 'bu-alpha' AND feedback_id = 'fb-crud-1'`).Scan(&linkedPlanID); err != nil {
		t.Fatalf("query linked_plan_id: %v", err)
	}
	if linkedPlanID != "plan-alpha-42" {
		t.Fatalf("linked_plan_id = %q, want plan-alpha-42", linkedPlanID)
	}

	// Linking a resolved item must fail closed
	err = repo.MarkFeedbackLinkedToPlan(ctx, "bu-alpha", "fb-crud-2", "plan-alpha-43")
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) || rv.Code != "FEEDBACK_CLOSED" {
		t.Fatalf("expected FEEDBACK_CLOSED on resolved item, got %v", err)
	}
}

func TestPostgresRepository_CrossBUIsolation(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedOpsTestBUs(t, ctx, pool)

	repo := adapterops.NewPostgresRepository(pool)
	if err := adapterops.SeedOperationsFeedback(ctx, repo, "bu-alpha", "bu-beta"); err != nil {
		t.Fatalf("SeedOperationsFeedback: %v", err)
	}

	// Cross-BU GetFeedbackItem returns ErrNotFound and never leaks bu-beta data
	if _, err := repo.GetFeedbackItem(ctx, "bu-alpha", "fb-bu-beta-001"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-BU GetFeedbackItem err = %v, want ErrNotFound", err)
	}

	// ListWeeklyReports strictly scoped to requested BU
	alphaReports, err := repo.ListWeeklyReports(ctx, "bu-alpha")
	if err != nil || len(alphaReports) != 1 || alphaReports[0].BUID != "bu-alpha" {
		t.Fatalf("ListWeeklyReports(bu-alpha) = (%+v, %v)", alphaReports, err)
	}
	for _, it := range alphaReports[0].Items {
		if it.BUID != "bu-alpha" {
			t.Fatalf("cross-BU item leaked into bu-alpha report: %+v", it)
		}
	}

	// Cross-BU MarkFeedbackLinkedToPlan returns ErrNotFound and does not mutate bu-beta item
	if err := repo.MarkFeedbackLinkedToPlan(ctx, "bu-alpha", "fb-bu-beta-001", "plan-hijack"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-BU MarkFeedbackLinkedToPlan err = %v, want ErrNotFound", err)
	}
	betaItem, err := repo.GetFeedbackItem(ctx, "bu-beta", "fb-bu-beta-001")
	if err != nil || betaItem.Status != domain.StatusOpen {
		t.Fatalf("bu-beta item unexpectedly mutated: %+v (err=%v)", betaItem, err)
	}

	// Cross-BU report_id collision on UpsertWeeklyReport is rejected without overwriting bu-alpha
	week := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	hijackReport, err := domain.NewWeeklyReport(domain.NewWeeklyReportParams{
		ID:        "rep-bu-alpha-2026w52",
		BUID:      "bu-beta",
		WeekStart: week,
		Title:     "Hijack Attempt",
		Summary:   "Should not overwrite bu-alpha",
	})
	if err != nil {
		t.Fatalf("NewWeeklyReport hijack: %v", err)
	}
	var rv *ddd.RuleViolation
	if err := repo.UpsertWeeklyReport(ctx, hijackReport); !errors.As(err, &rv) || rv.Code != "CROSS_BU_REPORT_CONFLICT" {
		t.Fatalf("expected CROSS_BU_REPORT_CONFLICT, got %v", err)
	}
}

func TestSeedOperationsFeedback_IdempotentAndPreservesPlannedState(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedOpsTestBUs(t, ctx, pool)

	repo := adapterops.NewPostgresRepository(pool)
	if err := adapterops.SeedOperationsFeedback(ctx, repo, "bu-alpha", "bu-beta"); err != nil {
		t.Fatalf("SeedOperationsFeedback run 1: %v", err)
	}
	reportsAfter1 := countTableRows(t, ctx, pool, "ops_feedback_reports")
	itemsAfter1 := countTableRows(t, ctx, pool, "ops_feedback")
	if reportsAfter1 != 2 || itemsAfter1 != 3 {
		t.Fatalf("run 1 counts = (%d reports, %d items), want (2, 3)", reportsAfter1, itemsAfter1)
	}

	// Re-run seed identically
	if err := adapterops.SeedOperationsFeedback(ctx, repo, "bu-alpha", "bu-beta"); err != nil {
		t.Fatalf("SeedOperationsFeedback run 2: %v", err)
	}
	reportsAfter2 := countTableRows(t, ctx, pool, "ops_feedback_reports")
	itemsAfter2 := countTableRows(t, ctx, pool, "ops_feedback")
	if reportsAfter2 != reportsAfter1 || itemsAfter2 != itemsAfter1 {
		t.Fatalf("run 2 changed row counts: (%d,%d) vs (%d,%d)", reportsAfter2, itemsAfter2, reportsAfter1, itemsAfter1)
	}

	// Link an item to a Plan, then run default seed again -> count unchanged & planned status preserved
	if err := repo.MarkFeedbackLinkedToPlan(ctx, "bu-alpha", "fb-bu-alpha-001", "plan-seed-link-1"); err != nil {
		t.Fatalf("MarkFeedbackLinkedToPlan: %v", err)
	}
	if err := adapterops.SeedOperationsFeedback(ctx, repo); err != nil {
		t.Fatalf("SeedOperationsFeedback run 3: %v", err)
	}
	if countTableRows(t, ctx, pool, "ops_feedback_reports") != reportsAfter1 || countTableRows(t, ctx, pool, "ops_feedback") != itemsAfter1 {
		t.Fatalf("run 3 duplicated rows")
	}
	item, err := repo.GetFeedbackItem(ctx, "bu-alpha", "fb-bu-alpha-001")
	if err != nil || item.Status != domain.StatusPlanned {
		t.Fatalf("item status after re-seed = %s (err=%v), want planned", item.Status, err)
	}
	var linkedPlanID string
	if err := pool.QueryRow(ctx, `SELECT linked_plan_id FROM ops_feedback WHERE bu_id = 'bu-alpha' AND feedback_id = 'fb-bu-alpha-001'`).Scan(&linkedPlanID); err != nil {
		t.Fatalf("query linked_plan_id: %v", err)
	}
	if linkedPlanID != "plan-seed-link-1" {
		t.Fatalf("linked_plan_id after re-seed = %q, want plan-seed-link-1", linkedPlanID)
	}
}

type hookedSeedRepo struct {
	ports.Repository
	onList func(reps []domain.WeeklyReport, err error)
}

func (h *hookedSeedRepo) ListWeeklyReports(ctx context.Context, buID string) ([]domain.WeeklyReport, error) {
	reps, err := h.Repository.ListWeeklyReports(ctx, buID)
	if h.onList != nil {
		h.onList(reps, err)
	}
	return reps, err
}

func TestSeedOperationsFeedback_InterleavedAndConcurrentLinkPreservation(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedOpsTestBUs(t, ctx, pool)

	repo := adapterops.NewPostgresRepository(pool)
	if err := adapterops.SeedOperationsFeedback(ctx, repo, "bu-alpha", "bu-beta"); err != nil {
		t.Fatalf("initial SeedOperationsFeedback: %v", err)
	}

	// Part A: Controlled interleaving matching review-p4-r1:
	// seed reads existing 'open' -> MarkFeedbackLinkedToPlan commits 'planned' -> seed calls UpsertWeeklyReport.
	listedOpenCh := make(chan struct{})
	proceedUpsertCh := make(chan struct{})
	hooked := &hookedSeedRepo{
		Repository: repo,
		onList: func(reps []domain.WeeklyReport, err error) {
			if err == nil && len(reps) == 1 && len(reps[0].Items) == 2 && reps[0].Items[0].Status == domain.StatusOpen {
				close(listedOpenCh)
				<-proceedUpsertCh
			}
		},
	}

	seedErrCh := make(chan error, 1)
	go func() {
		seedErrCh <- adapterops.SeedOperationsFeedback(ctx, hooked, "bu-alpha")
	}()

	<-listedOpenCh
	if err := repo.MarkFeedbackLinkedToPlan(ctx, "bu-alpha", "fb-bu-alpha-001", "plan-interleave-1"); err != nil {
		close(proceedUpsertCh)
		t.Fatalf("interleaved MarkFeedbackLinkedToPlan: %v", err)
	}
	close(proceedUpsertCh)

	if err := <-seedErrCh; err != nil {
		t.Fatalf("interleaved SeedOperationsFeedback: %v", err)
	}

	alphaItem, err := repo.GetFeedbackItem(ctx, "bu-alpha", "fb-bu-alpha-001")
	if err != nil {
		t.Fatalf("GetFeedbackItem after interleaved seed: %v", err)
	}
	if alphaItem.Status != domain.StatusPlanned {
		t.Fatalf("interleaved alpha status = %s, want planned", alphaItem.Status)
	}
	var alphaLinkedPlanID string
	if err := pool.QueryRow(ctx, `SELECT linked_plan_id FROM ops_feedback WHERE bu_id = 'bu-alpha' AND feedback_id = 'fb-bu-alpha-001'`).Scan(&alphaLinkedPlanID); err != nil {
		t.Fatalf("query alpha linked_plan_id: %v", err)
	}
	if alphaLinkedPlanID != "plan-interleave-1" {
		t.Fatalf("interleaved alpha linked_plan_id = %q, want plan-interleave-1", alphaLinkedPlanID)
	}

	// Part B: Concurrent seed runs alongside MarkFeedbackLinkedToPlan; all errors checked.
	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := adapterops.SeedOperationsFeedback(ctx, repo, "bu-beta"); err != nil {
				errCh <- fmt.Errorf("concurrent seed: %w", err)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := repo.MarkFeedbackLinkedToPlan(ctx, "bu-beta", "fb-bu-beta-001", "plan-concurrent-beta-1"); err != nil {
			errCh <- fmt.Errorf("concurrent link: %w", err)
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent seed/link error: %v", err)
	}

	betaItem, err := repo.GetFeedbackItem(ctx, "bu-beta", "fb-bu-beta-001")
	if err != nil {
		t.Fatalf("GetFeedbackItem bu-beta: %v", err)
	}
	if betaItem.Status != domain.StatusPlanned {
		t.Fatalf("concurrent beta status = %s, want planned", betaItem.Status)
	}
	var betaLinkedPlanID string
	if err := pool.QueryRow(ctx, `SELECT linked_plan_id FROM ops_feedback WHERE bu_id = 'bu-beta' AND feedback_id = 'fb-bu-beta-001'`).Scan(&betaLinkedPlanID); err != nil {
		t.Fatalf("query beta linked_plan_id: %v", err)
	}
	if betaLinkedPlanID != "plan-concurrent-beta-1" {
		t.Fatalf("concurrent beta linked_plan_id = %q, want plan-concurrent-beta-1", betaLinkedPlanID)
	}
}

func TestPostgresRepository_ConcurrentReadSnapshotConsistency(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedOpsTestBUs(t, ctx, pool)

	repo := adapterops.NewPostgresRepository(pool)
	if err := adapterops.SeedOperationsFeedback(ctx, repo, "bu-alpha"); err != nil {
		t.Fatalf("SeedOperationsFeedback: %v", err)
	}

	// Verify RepeatableRead snapshot isolation across two ListWeeklyReports calls while a write commits concurrently.
	snapTx, err := pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		t.Fatalf("begin snapshot tx: %v", err)
	}
	defer func() { _ = snapTx.Rollback(context.Background()) }()
	snapCtx := pgxdb.WithTx(ctx, snapTx)

	firstSnap, err := repo.ListWeeklyReports(snapCtx, "bu-alpha")
	if err != nil || len(firstSnap) != 1 || len(firstSnap[0].Items) != 2 {
		t.Fatalf("first snapshot ListWeeklyReports = (%+v, %v)", firstSnap, err)
	}
	if firstSnap[0].Items[0].Status != domain.StatusOpen {
		t.Fatalf("expected initial status open in snapshot, got %s", firstSnap[0].Items[0].Status)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 12)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sawPlanned := false
			for j := 0; j < 5; j++ {
				reps, err := repo.ListWeeklyReports(ctx, "bu-alpha")
				if err != nil {
					errCh <- err
					return
				}
				if len(reps) != 1 || len(reps[0].Items) != 2 || reps[0].ID != "rep-bu-alpha-2026w52" {
					errCh <- errors.New("inconsistent snapshot read")
					return
				}
				st := reps[0].Items[0].Status
				if st != domain.StatusOpen && st != domain.StatusPlanned {
					errCh <- fmt.Errorf("unexpected status %q", st)
					return
				}
				if sawPlanned && st == domain.StatusOpen {
					errCh <- errors.New("non-monotonic status regression from planned to open")
					return
				}
				if st == domain.StatusPlanned {
					sawPlanned = true
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := repo.MarkFeedbackLinkedToPlan(ctx, "bu-alpha", "fb-bu-alpha-001", "plan-conc-1"); err != nil {
			errCh <- fmt.Errorf("concurrent MarkFeedbackLinkedToPlan: %w", err)
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent read/write error: %v", err)
	}

	// Second read inside the same RepeatableRead snapshot must still match the first snapshot ('open').
	secondSnap, err := repo.ListWeeklyReports(snapCtx, "bu-alpha")
	if err != nil || len(secondSnap) != 1 || len(secondSnap[0].Items) != 2 {
		t.Fatalf("second snapshot ListWeeklyReports = (%+v, %v)", secondSnap, err)
	}
	if secondSnap[0].Items[0].Status != firstSnap[0].Items[0].Status {
		t.Fatalf("snapshot drift within RepeatableRead tx: first=%s second=%s", firstSnap[0].Items[0].Status, secondSnap[0].Items[0].Status)
	}
	if err := snapTx.Commit(ctx); err != nil {
		t.Fatalf("commit snapshot tx: %v", err)
	}

	// Fresh read after commit must reflect planned + linked_plan_id.
	finalItem, err := repo.GetFeedbackItem(ctx, "bu-alpha", "fb-bu-alpha-001")
	if err != nil || finalItem.Status != domain.StatusPlanned {
		t.Fatalf("final item status = %s (err=%v), want planned", finalItem.Status, err)
	}
	var linkedPlanID string
	if err := pool.QueryRow(ctx, `SELECT linked_plan_id FROM ops_feedback WHERE bu_id = 'bu-alpha' AND feedback_id = 'fb-bu-alpha-001'`).Scan(&linkedPlanID); err != nil {
		t.Fatalf("query final linked_plan_id: %v", err)
	}
	if linkedPlanID != "plan-conc-1" {
		t.Fatalf("final linked_plan_id = %q, want plan-conc-1", linkedPlanID)
	}
}
