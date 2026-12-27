package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func seedPlanTestBUs(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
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

func fetchPlanGroupRelations(t *testing.T, ctx context.Context, pool *pgxpool.Pool, planID string) (vis []string, src []string) {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT group_name, relation FROM plan_groups WHERE plan_id = $1 ORDER BY relation, group_name`, planID)
	if err != nil {
		t.Fatalf("query plan_groups: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var grp, rel string
		if err := rows.Scan(&grp, &rel); err != nil {
			t.Fatalf("scan plan_groups: %v", err)
		}
		if rel == "visibility" {
			vis = append(vis, grp)
		} else if rel == "source" {
			src = append(src, grp)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate plan_groups: %v", err)
	}
	return vis, src
}

func TestPlanRepository_CRUD_GroupConsistency_And_OptimisticLock(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)

	repo := postgres.NewPlanRepository(pool)
	now := time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)

	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-pg-1",
		BUID:            "bu-alpha",
		Title:           "Enterprise API SLA",
		Goal:            "Align Q1 SLA promises with API contracts",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core", "grp-exec"},
		SourceGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions: []plan.Question{
			{
				ID:               "plan-pg-1-q-1",
				Layer:            plan.LayerBusiness,
				Prompt:           "Select impacted tiers",
				Options:          []plan.Option{{ID: "ent", Label: "Enterprise"}, {ID: "smb", Label: "SMB"}},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "seller",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:         "plan-pg-1-q-2",
				Layer:      plan.LayerProduct,
				Prompt:     "Rollout mode",
				Options:    []plan.Option{{ID: "ga", Label: "GA"}},
				TargetRole: "bu_owner",
				Required:   true,
				Status:     plan.QuestionPending,
			},
		},
		Now: now,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}
	if err := repo.Create(ctx, p); err != nil {
		t.Fatalf("repo.Create: %v", err)
	}

	got, err := repo.GetByID(ctx, "bu-alpha", "plan-pg-1")
	if err != nil {
		t.Fatalf("repo.GetByID: %v", err)
	}
	if got.Title != p.Title || got.Version != 1 || len(got.Questions) != 2 || !slices.Equal(got.SourceGroups, []string{"grp-alpha-core"}) {
		t.Fatalf("GetByID mismatch: %+v", got)
	}

	visRows, srcRows := fetchPlanGroupRelations(t, ctx, pool, "plan-pg-1")
	if !slices.Equal(visRows, []string{"grp-alpha-core"}) || !slices.Equal(srcRows, []string{"grp-alpha-core"}) {
		t.Fatalf("plan_groups after Create: vis=%v src=%v", visRows, srcRows)
	}

	// Mutate aggregate: answer question, add restricted source group, add node draft, advance layer
	if err := got.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "plan-pg-1-q-1",
		SelectedOptions: []string{"ent", "smb"},
		OtherText:       "Strategic accounts",
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      now.Add(time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer: %v", err)
	}
	if err := got.AddSourceGroups("grp-exec"); err != nil {
		t.Fatalf("AddSourceGroups: %v", err)
	}
	if err := got.SetNodeDrafts([]plan.NodeDraft{
		{
			ID:                    "plan-pg-1-draft-1",
			Title:                 "Enterprise 99.95% SLA",
			NodeType:              decision.NodePromise,
			Summary:               "Updated uptime commitment",
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 15,
			ImpactEdges:           []plan.DraftEdge{{TargetNodeID: "node-goal-1", EdgeType: decision.EdgeSupports}},
		},
	}, "usr-seller-1", now.Add(2*time.Minute)); err != nil {
		t.Fatalf("SetNodeDrafts: %v", err)
	}
	if err := got.AdvanceLayerAt("usr-seller-1", now.Add(3*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt: %v", err)
	}

	if err := repo.UpdateWithVersion(ctx, got, 1); err != nil {
		t.Fatalf("repo.UpdateWithVersion: %v", err)
	}
	updatedVer := got.Version

	reloaded, err := repo.GetByID(ctx, "bu-alpha", "plan-pg-1")
	if err != nil {
		t.Fatalf("repo.GetByID reloaded: %v", err)
	}
	if reloaded.Version != updatedVer || reloaded.Layer != plan.LayerProduct || len(reloaded.Answers) != 1 || len(reloaded.NodeDrafts) != 1 {
		t.Fatalf("reloaded mismatch: ver=%d layer=%s answers=%d drafts=%d", reloaded.Version, reloaded.Layer, len(reloaded.Answers), len(reloaded.NodeDrafts))
	}
	if !slices.Equal(reloaded.SourceGroups, []string{"grp-alpha-core", "grp-exec"}) {
		t.Fatalf("reloaded.SourceGroups = %v, want [grp-alpha-core grp-exec]", reloaded.SourceGroups)
	}

	// Verify plans.source_groups and plan_groups stay synchronized after UpdateWithVersion
	visRows, srcRows = fetchPlanGroupRelations(t, ctx, pool, "plan-pg-1")
	if !slices.Equal(visRows, []string{"grp-alpha-core"}) || !slices.Equal(srcRows, []string{"grp-alpha-core", "grp-exec"}) {
		t.Fatalf("plan_groups out of sync after update: vis=%v src=%v", visRows, srcRows)
	}

	// Optimistic lock conflict returns VersionConflictError (and unwraps to auditstore.ConcurrencyConflictError for 409)
	err = repo.UpdateWithVersion(ctx, reloaded, 1)
	var vConflict *planstore.VersionConflictError
	var aConflict *auditstore.ConcurrencyConflictError
	if !errors.As(err, &vConflict) || !errors.As(err, &aConflict) {
		t.Fatalf("expected VersionConflictError & ConcurrencyConflictError, got %v", err)
	}
	if vConflict.ExpectedVersion != 1 || vConflict.CurrentVersion != updatedVer {
		t.Fatalf("unexpected conflict versions: %+v", vConflict)
	}

	// ListByBU & ListPendingQuestions (only q-2 is pending now)
	listed, err := repo.ListByBU(ctx, "bu-alpha")
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListByBU got len=%d err=%v", len(listed), err)
	}
	pending, err := repo.ListPendingQuestions(ctx, "bu-alpha")
	if err != nil || len(pending) != 1 || pending[0].Question.ID != "plan-pg-1-q-2" {
		t.Fatalf("ListPendingQuestions = %+v, err=%v", pending, err)
	}
	if !slices.Equal(pending[0].SourceGroups, []string{"grp-alpha-core", "grp-exec"}) {
		t.Fatalf("pending SourceGroups mismatch: %v", pending[0].SourceGroups)
	}

	// Missing / wrong-BU lookup returns ErrNotFound
	if _, err := repo.GetByID(ctx, "bu-beta", "plan-pg-1"); !errors.Is(err, planstore.ErrNotFound) {
		t.Fatalf("cross-BU GetByID err = %v, want ErrNotFound", err)
	}
	if err := repo.UpdateWithVersion(ctx, reloaded, updatedVer); err != nil {
		t.Fatalf("valid UpdateWithVersion failed: %v", err)
	}
	reloaded.BUID = "bu-beta"
	if err := repo.UpdateWithVersion(ctx, reloaded, reloaded.Version); !errors.Is(err, planstore.ErrNotFound) {
		t.Fatalf("wrong-BU UpdateWithVersion err = %v, want ErrNotFound", err)
	}
}

func TestPlanRepository_DecisionSnapshotReader(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)

	decRepo := postgres.NewDecisionRepository(pool)
	decSvc := appdecision.NewService(pgxdb.NewTxManager(pool), postgres.NewEventStore(pool), decRepo, platform.NewULIDGenerator(), idgen.UUIDv4())
	actor, err := identity.NewActor("usr-owner", identity.RoleBUOwner, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	goalNode, err := decSvc.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
		BUID: "bu-alpha", ExpectedVersion: 0, NodeType: "goal",
		Title: "Alpha Goal", Summary: "Deliver Q1 SLA",
		OwnerUserID: "usr-owner", OwnerRole: string(identity.RoleBUOwner),
		Actor: actor, CorrelationID: "test-plan-snap-1",
	})
	if err != nil {
		t.Fatalf("CreateNodeTx goal: %v", err)
	}
	specNode, err := decSvc.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
		BUID: "bu-alpha", ExpectedVersion: 0, NodeType: "spec",
		Title: "Alpha Spec", Summary: "API Spec",
		OwnerUserID: "usr-owner", OwnerRole: string(identity.RoleBUOwner),
		Actor: actor, CorrelationID: "test-plan-snap-2",
	})
	if err != nil {
		t.Fatalf("CreateNodeTx spec: %v", err)
	}
	if _, err := decSvc.CreateImpactEdgeTx(ctx, appdecision.CreateImpactEdgeCommand{
		BUID: "bu-alpha", ExpectedVersion: 0,
		SourceNodeID: specNode.NodeID, TargetNodeID: goalNode.NodeID,
		EdgeType: "supports", Actor: actor, CorrelationID: "test-plan-snap-3",
	}); err != nil {
		t.Fatalf("CreateImpactEdgeTx: %v", err)
	}

	repo := postgres.NewPlanRepository(pool)
	visGrp, err := repo.GetBusinessUnitVisibilityGroup(ctx, "bu-alpha")
	if err != nil || visGrp != "grp-alpha-core" {
		t.Fatalf("GetBusinessUnitVisibilityGroup = (%q, %v), want grp-alpha-core", visGrp, err)
	}
	if _, err := repo.GetBusinessUnitVisibilityGroup(ctx, "bu-missing"); !errors.Is(err, planstore.ErrNotFound) {
		t.Fatalf("missing BU err = %v, want ErrNotFound", err)
	}

	nodes, err := repo.ListDecisionNodes(ctx, "bu-alpha")
	if err != nil || len(nodes) != 2 {
		t.Fatalf("ListDecisionNodes = (%+v, %v)", nodes, err)
	}
	for _, n := range nodes {
		if n.VisibilityGroup != "grp-alpha-core" || n.Version != 1 {
			t.Fatalf("snapshot inherited visibility_group/version mismatch: %+v", n)
		}
	}

	edges, err := repo.ListImpactEdges(ctx, "bu-alpha")
	if err != nil || len(edges) != 1 || edges[0].SourceNodeID != specNode.NodeID || edges[0].TargetNodeID != goalNode.NodeID {
		t.Fatalf("ListImpactEdges = (%+v, %v)", edges, err)
	}
}

func TestPlanRepository_ReadSnapshotConsistency_ConcurrentUpdate(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)

	repo := postgres.NewPlanRepository(pool)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-snap-1",
		BUID:            "bu-alpha",
		Title:           "Initial Core Plan",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		SourceGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller",
		Questions: []plan.Question{{
			ID: "q-core-1", Layer: plan.LayerBusiness, Prompt: "Core Q",
			AllowOther: true, TargetRole: "seller", Required: false, Status: plan.QuestionPending,
		}},
		Now: now,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}
	if err := repo.Create(ctx, p); err != nil {
		t.Fatalf("repo.Create: %v", err)
	}

	assertConsistent := func(got *plan.Plan, source string) error {
		hasExecGroup := slices.Contains(got.SourceGroups, "grp-exec")
		hasExecChild := false
		for _, q := range got.Questions {
			if q.ID != "q-core-1" {
				hasExecChild = true
			}
		}
		for _, d := range got.NodeDrafts {
			if d.ID != "" {
				hasExecChild = true
			}
		}
		if hasExecChild && !hasExecGroup {
			return fmt.Errorf("%s torn snapshot: restricted child present without grp-exec in source_groups=%v (ver=%d)", source, got.SourceGroups, got.Version)
		}
		return nil
	}

	errCh := make(chan error, 64)
	stopCh := make(chan struct{})
	startCh := make(chan struct{})
	var ready sync.WaitGroup
	var readers sync.WaitGroup
	var readCount atomic.Int64
	for r := 0; r < 4; r++ {
		ready.Add(1)
		readers.Add(1)
		go func() {
			defer readers.Done()
			// Warm-up read before writer starts to guarantee overlap across the grp-exec transition.
			if got, err := repo.GetByID(ctx, "bu-alpha", "plan-snap-1"); err != nil {
				ready.Done()
				errCh <- err
				return
			} else if err := assertConsistent(got, "GetByID(warmup)"); err != nil {
				ready.Done()
				errCh <- err
				return
			}
			ready.Done()
			<-startCh
			for {
				select {
				case <-stopCh:
					return
				default:
				}
				got, err := repo.GetByID(ctx, "bu-alpha", "plan-snap-1")
				if err != nil {
					errCh <- err
					return
				}
				if err := assertConsistent(got, "GetByID"); err != nil {
					errCh <- err
					return
				}
				listed, err := repo.ListByBU(ctx, "bu-alpha")
				if err != nil {
					errCh <- err
					return
				}
				for _, item := range listed {
					if err := assertConsistent(item, "ListByBU"); err != nil {
						errCh <- err
						return
					}
				}
				pending, err := repo.ListPendingQuestions(ctx, "bu-alpha")
				if err != nil {
					errCh <- err
					return
				}
				for _, pq := range pending {
					if pq.Question.ID != "q-core-1" && !slices.Contains(pq.SourceGroups, "grp-exec") {
						errCh <- fmt.Errorf("ListPendingQuestions torn snapshot: question=%s source_groups=%v", pq.Question.ID, pq.SourceGroups)
						return
					}
				}
				readCount.Add(1)
			}
		}()
	}
	ready.Wait()
	close(startCh)

	for iter := 1; iter <= 20; iter++ {
		cur, err := repo.GetByID(ctx, "bu-alpha", "plan-snap-1")
		if err != nil {
			close(stopCh)
			readers.Wait()
			t.Fatalf("writer GetByID(%d): %v", iter, err)
		}
		expectedVer := cur.Version
		if iter == 1 {
			if err := cur.AddSourceGroups("grp-exec"); err != nil {
				close(stopCh)
				readers.Wait()
				t.Fatalf("AddSourceGroups: %v", err)
			}
		}
		qID := fmt.Sprintf("q-exec-%d", iter)
		if err := cur.AddQuestions([]plan.Question{{
			ID: qID, Layer: plan.LayerBusiness, Prompt: "Exec Q",
			AllowOther: true, TargetRole: "seller", Required: false, Status: plan.QuestionPending,
		}}, "usr-exec", now.Add(time.Duration(iter)*time.Second)); err != nil {
			close(stopCh)
			readers.Wait()
			t.Fatalf("AddQuestions(%d): %v", iter, err)
		}
		if err := cur.SetNodeDrafts([]plan.NodeDraft{{
			ID: fmt.Sprintf("draft-exec-%d", iter), Title: "Exec Draft",
			NodeType: decision.NodePromise, Summary: "Exec summary", Operation: plan.OperationUpsert,
		}}, "usr-exec", now.Add(time.Duration(iter)*time.Second)); err != nil {
			close(stopCh)
			readers.Wait()
			t.Fatalf("SetNodeDrafts(%d): %v", iter, err)
		}
		if err := repo.UpdateWithVersion(ctx, cur, expectedVer); err != nil {
			close(stopCh)
			readers.Wait()
			t.Fatalf("UpdateWithVersion(%d): %v", iter, err)
		}
	}

	close(stopCh)
	readers.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	if gotReads := readCount.Load(); gotReads < 20 {
		t.Fatalf("expected at least 20 concurrent read cycles during updates, got %d", gotReads)
	}
}

func TestPlanRepository_LookupUniqueDropPlanIDByTargetNode(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)

	repo := postgres.NewPlanRepository(pool)
	now := time.Date(2026, 12, 26, 12, 30, 0, 0, time.UTC)

	seedPlan := func(id string, status plan.Status, op plan.DraftOperation, targetNodeID string) {
		p := plan.RehydratePlan(plan.RehydratePlanParams{
			ID:              id,
			BUID:            "bu-alpha",
			Title:           "Plan " + id,
			Goal:            "Goal " + id,
			Status:          status,
			Layer:           plan.LayerTechnical,
			VisibilityGroup: "grp-alpha-core",
			SourceGroups:    []string{"grp-alpha-core"},
			Version:         1,
			CreatedBy:       "usr-seller",
			UpdatedBy:       "usr-seller",
			NodeDrafts: []plan.NodeDraft{{
				ID:                    id + "-d1",
				Title:                 "Draft " + id,
				NodeType:              decision.NodePromise,
				Summary:               "Summary",
				Operation:             op,
				TargetNodeID:          targetNodeID,
				TargetVersion:         1,
				ActivePayingCustomers: 10,
			}},
			CreatedAt: now,
			UpdatedAt: now,
		})
		if err := repo.Create(ctx, p); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
	}

	const nodeA = "node-paying-a"
	// Unapplied drop plan and applied upsert plan on nodeA must not match.
	seedPlan("plan-upsert-applied", plan.StatusApplied, plan.OperationUpsert, nodeA)
	seedPlan("plan-drop-ready", plan.StatusReady, plan.OperationDrop, nodeA)
	if got, err := repo.LookupUniqueDropPlanIDByTargetNode(ctx, "bu-alpha", nodeA); err != nil || got != "" {
		t.Fatalf("expected empty before applied drop plan, got (%q, %v)", got, err)
	}

	// Single applied drop plan on nodeA resolves uniquely.
	seedPlan("plan-drop-applied-1", plan.StatusApplied, plan.OperationDrop, nodeA)
	if got, err := repo.LookupUniqueDropPlanIDByTargetNode(ctx, "bu-alpha", nodeA); err != nil || got != "plan-drop-applied-1" {
		t.Fatalf("got (%q, %v), want plan-drop-applied-1", got, err)
	}

	// Second applied drop plan on nodeA makes lookup ambiguous -> empty string.
	seedPlan("plan-drop-applied-2", plan.StatusApplied, plan.OperationDrop, nodeA)
	if got, err := repo.LookupUniqueDropPlanIDByTargetNode(ctx, "bu-alpha", nodeA); err != nil || got != "" {
		t.Fatalf("expected empty on ambiguous applied drop plans, got (%q, %v)", got, err)
	}
}

func TestPlanRepository_SkippedQuestions_And_ReopenClarifyingLayer(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)

	repo := postgres.NewPlanRepository(pool)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	// 1. Clarifying plan with skipped optional question: persisted/reloaded and excluded from ListPendingQuestions.
	pClarifying, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-skip-1",
		BUID:            "bu-alpha",
		Title:           "Optional Skip Persistence Plan",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		SourceGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions: []plan.Question{
			{
				ID: "q-biz-req", Layer: plan.LayerBusiness, Prompt: "Required business question",
				AllowOther: true, TargetRole: "seller", Required: true, Status: plan.QuestionPending,
			},
			{
				ID: "q-biz-opt", Layer: plan.LayerBusiness, Prompt: "Optional business question",
				AllowOther: true, TargetRole: "seller", Required: false, Status: plan.QuestionPending,
			},
			{
				ID: "q-prod-pending", Layer: plan.LayerProduct, Prompt: "Pending product question",
				AllowOther: true, TargetRole: "bu_owner", Required: false, Status: plan.QuestionPending,
			},
		},
		Now: now,
	})
	if err != nil {
		t.Fatalf("NewPlan clarifying: %v", err)
	}
	if err := repo.Create(ctx, pClarifying); err != nil {
		t.Fatalf("repo.Create clarifying: %v", err)
	}

	if err := pClarifying.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-biz-opt",
		SkippedBy:  "usr-seller-1",
		SkippedAt:  now.Add(time.Minute),
	}); err != nil {
		t.Fatalf("SkipQuestion: %v", err)
	}
	if err := repo.UpdateWithVersion(ctx, pClarifying, 1); err != nil {
		t.Fatalf("UpdateWithVersion after skip: %v", err)
	}

	reloadedSkip, err := repo.GetByID(ctx, "bu-alpha", "plan-skip-1")
	if err != nil {
		t.Fatalf("GetByID plan-skip-1: %v", err)
	}
	if reloadedSkip.Status != plan.StatusClarifying || reloadedSkip.Layer != plan.LayerBusiness || reloadedSkip.Version != 2 {
		t.Fatalf("reloadedSkip state = (%s, %s, v%d), want (clarifying, business, v2)", reloadedSkip.Status, reloadedSkip.Layer, reloadedSkip.Version)
	}
	statusByID := make(map[string]plan.QuestionStatus, len(reloadedSkip.Questions))
	for _, q := range reloadedSkip.Questions {
		statusByID[q.ID] = q.Status
	}
	if statusByID["q-biz-opt"] != plan.QuestionSkipped || statusByID["q-biz-req"] != plan.QuestionPending || statusByID["q-prod-pending"] != plan.QuestionPending {
		t.Fatalf("reloaded question statuses mismatch: %+v", statusByID)
	}

	listedByBU, err := repo.ListByBU(ctx, "bu-alpha")
	if err != nil || len(listedByBU) != 1 || listedByBU[0].Questions[1].Status != plan.QuestionSkipped {
		t.Fatalf("ListByBU skipped reload mismatch: len=%d err=%v", len(listedByBU), err)
	}

	pendingItems, err := repo.ListPendingQuestions(ctx, "bu-alpha")
	if err != nil {
		t.Fatalf("ListPendingQuestions: %v", err)
	}
	pendingIDs := make([]string, 0, len(pendingItems))
	for _, it := range pendingItems {
		pendingIDs = append(pendingIDs, it.Question.ID)
	}
	if !slices.Equal(pendingIDs, []string{"q-biz-req", "q-prod-pending"}) {
		t.Fatalf("ListPendingQuestions IDs = %v, want [q-biz-req q-prod-pending] (skipped excluded)", pendingIDs)
	}

	// 2. Ready plan reopened by answering a Product-layer question -> status=clarifying, layer=product, optimistic lock persisted.
	readyPlan := plan.RehydratePlan(plan.RehydratePlanParams{
		ID:              "plan-reopen-ready",
		BUID:            "bu-alpha",
		Title:           "Ready Reopen Plan",
		Status:          plan.StatusReady,
		Layer:           plan.LayerTechnical,
		VisibilityGroup: "grp-alpha-core",
		SourceGroups:    []string{"grp-alpha-core"},
		Version:         4,
		CreatedBy:       "usr-owner",
		UpdatedBy:       "usr-owner",
		Questions: []plan.Question{
			{
				ID: "q-ready-biz-skipped", Layer: plan.LayerBusiness, Prompt: "Already skipped",
				AllowOther: true, TargetRole: "seller", Required: false, Status: plan.QuestionSkipped,
			},
			{
				ID: "q-ready-prod-opt", Layer: plan.LayerProduct, Prompt: "Late product clarification",
				AllowOther: true, TargetRole: "bu_owner", Required: false, Status: plan.QuestionPending,
			},
			{
				ID: "q-ready-tech-opt", Layer: plan.LayerTechnical, Prompt: "Remaining pending tech optional",
				AllowOther: true, TargetRole: "builder", Required: false, Status: plan.QuestionPending,
			},
		},
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err := repo.Create(ctx, readyPlan); err != nil {
		t.Fatalf("Create readyPlan: %v", err)
	}

	if err := readyPlan.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:   "q-ready-prod-opt",
		OtherText:    "Include audit trail export",
		AnsweredBy:   "usr-owner",
		AnsweredRole: "bu_owner",
		AnsweredAt:   now.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer readyPlan: %v", err)
	}
	if err := repo.UpdateWithVersion(ctx, readyPlan, 4); err != nil {
		t.Fatalf("UpdateWithVersion readyPlan: %v", err)
	}

	reloadedReady, err := repo.GetByID(ctx, "bu-alpha", "plan-reopen-ready")
	if err != nil {
		t.Fatalf("GetByID plan-reopen-ready: %v", err)
	}
	if reloadedReady.Status != plan.StatusClarifying || reloadedReady.Layer != plan.LayerProduct || reloadedReady.Version != 5 {
		t.Fatalf("reloadedReady = (%s, %s, v%d), want (clarifying, product, v5)", reloadedReady.Status, reloadedReady.Layer, reloadedReady.Version)
	}
	if len(reloadedReady.Answers) != 1 || reloadedReady.Answers[0].QuestionID != "q-ready-prod-opt" {
		t.Fatalf("reloadedReady answers mismatch: %+v", reloadedReady.Answers)
	}

	// Stale version fails with VersionConflictError.
	err = repo.UpdateWithVersion(ctx, reloadedReady, 4)
	var vConflict *planstore.VersionConflictError
	if !errors.As(err, &vConflict) || vConflict.ExpectedVersion != 4 || vConflict.CurrentVersion != 5 {
		t.Fatalf("expected VersionConflictError(4->5), got %v", err)
	}

	// ListPendingQuestions now includes q-ready-tech-opt (reopened clarifying plan) while excluding skipped & answered.
	pendingAfterReopen, err := repo.ListPendingQuestions(ctx, "bu-alpha")
	if err != nil {
		t.Fatalf("ListPendingQuestions after reopen: %v", err)
	}
	reopenPending := make([]string, 0)
	for _, it := range pendingAfterReopen {
		if it.PlanID == "plan-reopen-ready" {
			reopenPending = append(reopenPending, it.Question.ID)
		}
	}
	if !slices.Equal(reopenPending, []string{"q-ready-tech-opt"}) {
		t.Fatalf("reopened plan pending questions = %v, want [q-ready-tech-opt]", reopenPending)
	}

	// 3. Applied plan reopened by answering a Business-layer question -> status=clarifying, layer=business, optimistic lock persisted.
	appliedPlan := plan.RehydratePlan(plan.RehydratePlanParams{
		ID:              "plan-reopen-applied",
		BUID:            "bu-alpha",
		Title:           "Applied Reopen Plan",
		Status:          plan.StatusApplied,
		Layer:           plan.LayerTechnical,
		VisibilityGroup: "grp-alpha-core",
		SourceGroups:    []string{"grp-alpha-core"},
		Version:         7,
		CreatedBy:       "usr-owner",
		UpdatedBy:       "usr-owner",
		Questions: []plan.Question{
			{
				ID: "q-applied-biz-opt", Layer: plan.LayerBusiness, Prompt: "Late business detail",
				AllowOther: true, TargetRole: "seller", Required: false, Status: plan.QuestionPending,
			},
		},
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err := repo.Create(ctx, appliedPlan); err != nil {
		t.Fatalf("Create appliedPlan: %v", err)
	}
	if err := appliedPlan.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:   "q-applied-biz-opt",
		OtherText:    "Add APAC rollout scope",
		AnsweredBy:   "usr-seller-1",
		AnsweredRole: "seller",
		AnsweredAt:   now.Add(3 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer appliedPlan: %v", err)
	}
	if err := repo.UpdateWithVersion(ctx, appliedPlan, 7); err != nil {
		t.Fatalf("UpdateWithVersion appliedPlan: %v", err)
	}

	reloadedApplied, err := repo.GetByID(ctx, "bu-alpha", "plan-reopen-applied")
	if err != nil {
		t.Fatalf("GetByID plan-reopen-applied: %v", err)
	}
	if reloadedApplied.Status != plan.StatusClarifying || reloadedApplied.Layer != plan.LayerBusiness || reloadedApplied.Version != 8 {
		t.Fatalf("reloadedApplied = (%s, %s, v%d), want (clarifying, business, v8)", reloadedApplied.Status, reloadedApplied.Layer, reloadedApplied.Version)
	}

	err = repo.UpdateWithVersion(ctx, reloadedApplied, 7)
	vConflict = nil
	if !errors.As(err, &vConflict) || vConflict.ExpectedVersion != 7 || vConflict.CurrentVersion != 8 {
		t.Fatalf("expected VersionConflictError(7->8), got %v", err)
	}
}
