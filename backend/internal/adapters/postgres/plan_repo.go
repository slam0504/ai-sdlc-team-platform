package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

// PlanRepository implements planstore.Repository and planstore.DecisionSnapshotReader backed by PostgreSQL 16.
type PlanRepository struct {
	pool *pgxpool.Pool
}

// NewPlanRepository constructs a PostgreSQL PlanRepository.
func NewPlanRepository(pool *pgxpool.Pool) *PlanRepository {
	return &PlanRepository{pool: pool}
}

func (r *PlanRepository) Create(ctx context.Context, p *plan.Plan) error {
	if p == nil {
		return errors.New("postgres create plan: plan must not be nil")
	}
	return r.withTx(ctx, func(exec pgxdb.PgxExecutor) error {
		sourceGroups := nonNilSlice(p.SourceGroups)
		if _, err := exec.Exec(
			ctx,
			`INSERT INTO plans (
				plan_id, bu_id, title, goal, domain_pack, status, layer,
				visibility_group, source_groups, version,
				created_by, updated_by, source_feedback_id, created_at, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
			p.ID, p.BUID, p.Title, p.Goal, string(p.DomainPack), string(p.Status), string(p.Layer),
			p.VisibilityGroup, sourceGroups, p.Version,
			p.CreatedBy, p.UpdatedBy, p.SourceFeedbackID, p.CreatedAt.UTC(), p.UpdatedAt.UTC(),
		); err != nil {
			return fmt.Errorf("postgres insert plan: %w", err)
		}
		if err := syncPlanGroups(ctx, exec, p.ID, p.VisibilityGroup, sourceGroups); err != nil {
			return err
		}
		return syncPlanChildren(ctx, exec, p)
	})
}

func (r *PlanRepository) GetByID(ctx context.Context, buID, planID string) (*plan.Plan, error) {
	var out *plan.Plan
	err := r.withReadTx(ctx, func(exec pgxdb.PgxExecutor) error {
		row := exec.QueryRow(
			ctx,
			`SELECT plan_id, bu_id, title, goal, domain_pack, status, layer,
				visibility_group, source_groups, version,
				created_by, updated_by, source_feedback_id, created_at, updated_at
			FROM plans
			WHERE bu_id = $1 AND plan_id = $2`,
			buID, planID,
		)
		params, err := scanPlanRow(row)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return planstore.ErrNotFound
			}
			return fmt.Errorf("postgres get plan: %w", err)
		}
		if err := loadPlanChildren(ctx, exec, &params); err != nil {
			return err
		}
		out = plan.RehydratePlan(params)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *PlanRepository) ListByBU(ctx context.Context, buID string) ([]*plan.Plan, error) {
	var out []*plan.Plan
	err := r.withReadTx(ctx, func(exec pgxdb.PgxExecutor) error {
		rows, err := exec.Query(
			ctx,
			`SELECT plan_id, bu_id, title, goal, domain_pack, status, layer,
				visibility_group, source_groups, version,
				created_by, updated_by, source_feedback_id, created_at, updated_at
			FROM plans
			WHERE bu_id = $1
			ORDER BY updated_at DESC, plan_id ASC`,
			buID,
		)
		if err != nil {
			return fmt.Errorf("postgres list plans: %w", err)
		}
		defer rows.Close()

		var paramsList []plan.RehydratePlanParams
		planIDs := make([]string, 0)
		for rows.Next() {
			p, err := scanPlanRow(rows)
			if err != nil {
				return fmt.Errorf("postgres scan plan: %w", err)
			}
			paramsList = append(paramsList, p)
			planIDs = append(planIDs, p.ID)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("postgres iterate plans: %w", err)
		}
		if len(paramsList) == 0 {
			out = []*plan.Plan{}
			return nil
		}

		questionsByPlan, err := loadQuestionsForPlans(ctx, exec, planIDs)
		if err != nil {
			return err
		}
		answersByPlan, err := loadAnswersForPlans(ctx, exec, planIDs)
		if err != nil {
			return err
		}
		draftsByPlan, err := loadDraftsForPlans(ctx, exec, planIDs)
		if err != nil {
			return err
		}

		out = make([]*plan.Plan, 0, len(paramsList))
		for i := range paramsList {
			id := paramsList[i].ID
			paramsList[i].Questions = questionsByPlan[id]
			paramsList[i].Answers = answersByPlan[id]
			paramsList[i].NodeDrafts = draftsByPlan[id]
			out = append(out, plan.RehydratePlan(paramsList[i]))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *PlanRepository) UpdateWithVersion(ctx context.Context, p *plan.Plan, expectedVersion int) error {
	if p == nil {
		return errors.New("postgres update plan: plan must not be nil")
	}
	if expectedVersion < 1 {
		return errors.New("postgres update plan: expectedVersion must be >= 1")
	}
	nextVersion := p.Version
	if nextVersion <= expectedVersion {
		nextVersion = expectedVersion + 1
	}

	return r.withTx(ctx, func(exec pgxdb.PgxExecutor) error {
		sourceGroups := nonNilSlice(p.SourceGroups)
		tag, err := exec.Exec(
			ctx,
			`UPDATE plans
			SET title = $3, goal = $4, domain_pack = $5, status = $6, layer = $7,
				visibility_group = $8, source_groups = $9, version = $10,
				updated_by = $11, source_feedback_id = $12, updated_at = $13
			WHERE plan_id = $1 AND bu_id = $2 AND version = $14`,
			p.ID, p.BUID, p.Title, p.Goal, string(p.DomainPack), string(p.Status), string(p.Layer),
			p.VisibilityGroup, sourceGroups, nextVersion,
			p.UpdatedBy, p.SourceFeedbackID, p.UpdatedAt.UTC(), expectedVersion,
		)
		if err != nil {
			return fmt.Errorf("postgres update plan: %w", err)
		}
		if tag.RowsAffected() == 0 {
			var currentVersion int
			qErr := exec.QueryRow(
				ctx,
				`SELECT version FROM plans WHERE plan_id = $1 AND bu_id = $2`,
				p.ID, p.BUID,
			).Scan(&currentVersion)
			if qErr != nil {
				if errors.Is(qErr, pgx.ErrNoRows) {
					return planstore.ErrNotFound
				}
				return fmt.Errorf("postgres check plan version: %w", qErr)
			}
			return &planstore.VersionConflictError{
				PlanID:          p.ID,
				ExpectedVersion: expectedVersion,
				CurrentVersion:  currentVersion,
			}
		}

		p.Version = nextVersion
		if err := syncPlanGroups(ctx, exec, p.ID, p.VisibilityGroup, sourceGroups); err != nil {
			return err
		}
		return syncPlanChildren(ctx, exec, p)
	})
}

func (r *PlanRepository) ListPendingQuestions(ctx context.Context, buID string) ([]planstore.PendingQuestionItem, error) {
	var items []planstore.PendingQuestionItem
	err := r.withReadTx(ctx, func(exec pgxdb.PgxExecutor) error {
		rows, err := exec.Query(
			ctx,
			`SELECT p.plan_id, p.bu_id, p.title, p.status, p.layer,
				p.visibility_group, p.source_groups,
				q.question_id, q.layer, q.prompt, q.options,
				q.allow_multi_select, q.allow_other, q.target_role, q.required, q.status
			FROM plan_questions q
			JOIN plans p ON p.plan_id = q.plan_id
			WHERE p.bu_id = $1
			  AND p.status = 'clarifying'
			  AND q.status = 'pending'
			ORDER BY p.updated_at DESC, q.sort_order ASC, q.question_id ASC`,
			buID,
		)
		if err != nil {
			return fmt.Errorf("postgres list pending questions: %w", err)
		}
		defer rows.Close()

		items = make([]planstore.PendingQuestionItem, 0)
		for rows.Next() {
			var (
				it         planstore.PendingQuestionItem
				planStatus string
				planLayer  string
				qLayer     string
				qStatus    string
				optsBytes  []byte
			)
			if err := rows.Scan(
				&it.PlanID, &it.BUID, &it.PlanTitle, &planStatus, &planLayer,
				&it.VisibilityGroup, &it.SourceGroups,
				&it.Question.ID, &qLayer, &it.Question.Prompt, &optsBytes,
				&it.Question.AllowMultiSelect, &it.Question.AllowOther, &it.Question.TargetRole,
				&it.Question.Required, &qStatus,
			); err != nil {
				return fmt.Errorf("postgres scan pending question: %w", err)
			}
			it.PlanStatus = plan.Status(planStatus)
			it.PlanLayer = plan.Layer(planLayer)
			it.Question.Layer = plan.Layer(qLayer)
			it.Question.Status = plan.QuestionStatus(qStatus)
			it.SourceGroups = nonNilSlice(it.SourceGroups)
			if len(optsBytes) > 0 {
				if err := json.Unmarshal(optsBytes, &it.Question.Options); err != nil {
					return fmt.Errorf("postgres unmarshal pending question options: %w", err)
				}
			}
			items = append(items, it)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (r *PlanRepository) GetBusinessUnitVisibilityGroup(ctx context.Context, buID string) (string, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	var visGroup string
	err := exec.QueryRow(
		ctx,
		`SELECT visibility_group FROM business_units_projection WHERE bu_id = $1`,
		buID,
	).Scan(&visGroup)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", planstore.ErrNotFound
		}
		return "", fmt.Errorf("postgres get bu visibility_group: %w", err)
	}
	return visGroup, nil
}

func (r *PlanRepository) ListDecisionNodes(ctx context.Context, buID string) ([]planstore.DecisionNodeSnapshot, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT n.node_id, n.bu_id, n.node_type, n.lifecycle_state, n.aggregate_version,
			n.title, n.summary,
			COALESCE(NULLIF(BTRIM(n.visibility_group), ''), NULLIF(BTRIM(b.visibility_group), ''), '') AS effective_group,
			n.active_paying_customers,
			n.why_refs
		FROM decision_nodes_projection n
		LEFT JOIN business_units_projection b ON b.bu_id = n.bu_id
		WHERE n.bu_id = $1
		ORDER BY n.created_at ASC, n.node_id ASC`,
		buID,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list decision node snapshots: %w", err)
	}
	defer rows.Close()

	out := make([]planstore.DecisionNodeSnapshot, 0)
	for rows.Next() {
		var (
			s        planstore.DecisionNodeSnapshot
			idStr    string
			typeStr  string
			stateStr string
			whyBytes []byte
		)
		if err := rows.Scan(
			&idStr, &s.BUID, &typeStr, &stateStr, &s.Version,
			&s.Title, &s.Summary, &s.VisibilityGroup, &s.ActivePayingCustomers,
			&whyBytes,
		); err != nil {
			return nil, fmt.Errorf("postgres scan decision node snapshot: %w", err)
		}
		s.NodeID = decision.NodeID(idStr)
		s.NodeType = decision.NodeType(typeStr)
		s.LifecycleState = decision.LifecycleState(stateStr)
		if len(whyBytes) > 0 {
			if err := json.Unmarshal(whyBytes, &s.WhyRefs); err != nil {
				return nil, fmt.Errorf("postgres unmarshal decision node why_refs: %w", err)
			}
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *PlanRepository) ListImpactEdges(ctx context.Context, buID string) ([]decision.ImpactEdge, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT edge_id, bu_id, source_node_id, target_node_id, edge_type, aggregate_version, is_active, updated_at
		FROM impact_edges_projection
		WHERE bu_id = $1
		ORDER BY updated_at ASC, edge_id ASC`,
		buID,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list plan impact edges: %w", err)
	}
	defer rows.Close()
	return scanEdgeRows(rows)
}

func (r *PlanRepository) withTx(ctx context.Context, fn func(pgxdb.PgxExecutor) error) error {
	return r.withTxOpts(ctx, pgx.TxOptions{}, fn)
}

func (r *PlanRepository) withReadTx(ctx context.Context, fn func(pgxdb.PgxExecutor) error) error {
	return r.withTxOpts(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	}, fn)
}

func (r *PlanRepository) withTxOpts(ctx context.Context, opts pgx.TxOptions, fn func(pgxdb.PgxExecutor) error) error {
	if _, hasTx := pgxdb.TxFromContext(ctx); hasTx {
		return fn(pgxdb.Executor(ctx, r.pool))
	}
	tx, err := r.pool.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("postgres plan begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres plan commit tx: %w", err)
	}
	committed = true
	return nil
}

func syncPlanGroups(ctx context.Context, exec pgxdb.PgxExecutor, planID, visGroup string, sourceGroups []string) error {
	if _, err := exec.Exec(ctx, `DELETE FROM plan_groups WHERE plan_id = $1`, planID); err != nil {
		return fmt.Errorf("postgres delete plan_groups: %w", err)
	}
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO plan_groups (plan_id, group_name, relation) VALUES ($1, $2, 'visibility')`,
		planID, visGroup,
	); err != nil {
		return fmt.Errorf("postgres insert visibility plan_group: %w", err)
	}
	for _, sg := range sourceGroups {
		if _, err := exec.Exec(
			ctx,
			`INSERT INTO plan_groups (plan_id, group_name, relation) VALUES ($1, $2, 'source') ON CONFLICT DO NOTHING`,
			planID, sg,
		); err != nil {
			return fmt.Errorf("postgres insert source plan_group: %w", err)
		}
	}
	return nil
}

func syncPlanChildren(ctx context.Context, exec pgxdb.PgxExecutor, p *plan.Plan) error {
	for _, stmt := range []string{
		`DELETE FROM plan_answers WHERE plan_id = $1`,
		`DELETE FROM plan_questions WHERE plan_id = $1`,
		`DELETE FROM plan_node_drafts WHERE plan_id = $1`,
	} {
		if _, err := exec.Exec(ctx, stmt, p.ID); err != nil {
			return fmt.Errorf("postgres clear plan children: %w", err)
		}
	}

	for i, q := range p.Questions {
		optsJSON, err := marshalJSONOrEmptyArray(q.Options)
		if err != nil {
			return fmt.Errorf("postgres marshal question options: %w", err)
		}
		if _, err := exec.Exec(
			ctx,
			`INSERT INTO plan_questions (
				question_id, plan_id, layer, prompt, options,
				allow_multi_select, allow_other, target_role, required, status, sort_order
			) VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9, $10, $11)`,
			q.ID, p.ID, string(q.Layer), q.Prompt, optsJSON,
			q.AllowMultiSelect, q.AllowOther, q.TargetRole, q.Required, string(q.Status), i,
		); err != nil {
			return fmt.Errorf("postgres insert plan_question: %w", err)
		}
	}

	for _, a := range p.Answers {
		selJSON, err := marshalJSONOrEmptyArray(a.SelectedOptions)
		if err != nil {
			return fmt.Errorf("postgres marshal answer selected_options: %w", err)
		}
		answerID := fmt.Sprintf("%s:%s", p.ID, a.QuestionID)
		if _, err := exec.Exec(
			ctx,
			`INSERT INTO plan_answers (
				answer_id, plan_id, question_id, selected_options, other_text,
				answered_by, answered_role, answered_at
			) VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8)`,
			answerID, p.ID, a.QuestionID, selJSON, a.OtherText,
			a.AnsweredBy, a.AnsweredRole, a.AnsweredAt.UTC(),
		); err != nil {
			return fmt.Errorf("postgres insert plan_answer: %w", err)
		}
	}

	for i, d := range p.NodeDrafts {
		draftID := strings.TrimSpace(d.ID)
		if draftID == "" {
			draftID = fmt.Sprintf("%s-draft-%d", p.ID, i+1)
		}
		edgesJSON, err := marshalJSONOrEmptyArray(d.ImpactEdges)
		if err != nil {
			return fmt.Errorf("postgres marshal draft impact_edges: %w", err)
		}
		if _, err := exec.Exec(
			ctx,
			`INSERT INTO plan_node_drafts (
				draft_id, plan_id, title, node_type, summary, why_context,
				operation, target_node_id, target_version, active_paying_customers,
				impact_edges, sort_order, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, $13)`,
			draftID, p.ID, d.Title, string(d.NodeType), d.Summary, d.WhyContext,
			string(d.Operation), d.TargetNodeID, d.TargetVersion, d.ActivePayingCustomers,
			edgesJSON, i, p.UpdatedAt.UTC(),
		); err != nil {
			return fmt.Errorf("postgres insert plan_node_draft: %w", err)
		}
	}
	return nil
}

func scanPlanRow(row rowScanner) (plan.RehydratePlanParams, error) {
	var (
		out        plan.RehydratePlanParams
		domainPack string
		status     string
		layer      string
		srcGrps    []string
		createdT   time.Time
		updatedT   time.Time
	)
	if err := row.Scan(
		&out.ID, &out.BUID, &out.Title, &out.Goal, &domainPack, &status, &layer,
		&out.VisibilityGroup, &srcGrps, &out.Version,
		&out.CreatedBy, &out.UpdatedBy, &out.SourceFeedbackID, &createdT, &updatedT,
	); err != nil {
		return plan.RehydratePlanParams{}, err
	}
	out.DomainPack = plan.DomainPack(domainPack)
	out.Status = plan.Status(status)
	out.Layer = plan.Layer(layer)
	out.SourceGroups = nonNilSlice(srcGrps)
	out.CreatedAt = createdT.UTC()
	out.UpdatedAt = updatedT.UTC()
	return out, nil
}

func loadPlanChildren(ctx context.Context, exec pgxdb.PgxExecutor, p *plan.RehydratePlanParams) error {
	ids := []string{p.ID}
	qs, err := loadQuestionsForPlans(ctx, exec, ids)
	if err != nil {
		return err
	}
	as, err := loadAnswersForPlans(ctx, exec, ids)
	if err != nil {
		return err
	}
	ds, err := loadDraftsForPlans(ctx, exec, ids)
	if err != nil {
		return err
	}
	p.Questions = qs[p.ID]
	p.Answers = as[p.ID]
	p.NodeDrafts = ds[p.ID]
	return nil
}

func loadQuestionsForPlans(ctx context.Context, exec pgxdb.PgxExecutor, planIDs []string) (map[string][]plan.Question, error) {
	rows, err := exec.Query(
		ctx,
		`SELECT plan_id, question_id, layer, prompt, options,
			allow_multi_select, allow_other, target_role, required, status
		FROM plan_questions
		WHERE plan_id = ANY($1)
		ORDER BY sort_order ASC, question_id ASC`,
		planIDs,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres load plan_questions: %w", err)
	}
	defer rows.Close()

	res := make(map[string][]plan.Question)
	for rows.Next() {
		var (
			pid      string
			q        plan.Question
			layer    string
			status   string
			optBytes []byte
		)
		if err := rows.Scan(
			&pid, &q.ID, &layer, &q.Prompt, &optBytes,
			&q.AllowMultiSelect, &q.AllowOther, &q.TargetRole, &q.Required, &status,
		); err != nil {
			return nil, fmt.Errorf("postgres scan plan_question: %w", err)
		}
		q.Layer = plan.Layer(layer)
		q.Status = plan.QuestionStatus(status)
		if len(optBytes) > 0 {
			if err := json.Unmarshal(optBytes, &q.Options); err != nil {
				return nil, fmt.Errorf("postgres unmarshal question options: %w", err)
			}
		}
		res[pid] = append(res[pid], q)
	}
	return res, rows.Err()
}

func loadAnswersForPlans(ctx context.Context, exec pgxdb.PgxExecutor, planIDs []string) (map[string][]plan.Answer, error) {
	rows, err := exec.Query(
		ctx,
		`SELECT plan_id, question_id, selected_options, other_text, answered_by, answered_role, answered_at
		FROM plan_answers
		WHERE plan_id = ANY($1)
		ORDER BY answered_at ASC, question_id ASC`,
		planIDs,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres load plan_answers: %w", err)
	}
	defer rows.Close()

	res := make(map[string][]plan.Answer)
	for rows.Next() {
		var (
			pid      string
			a        plan.Answer
			selBytes []byte
		)
		if err := rows.Scan(&pid, &a.QuestionID, &selBytes, &a.OtherText, &a.AnsweredBy, &a.AnsweredRole, &a.AnsweredAt); err != nil {
			return nil, fmt.Errorf("postgres scan plan_answer: %w", err)
		}
		a.AnsweredAt = a.AnsweredAt.UTC()
		if len(selBytes) > 0 {
			if err := json.Unmarshal(selBytes, &a.SelectedOptions); err != nil {
				return nil, fmt.Errorf("postgres unmarshal selected_options: %w", err)
			}
		}
		res[pid] = append(res[pid], a)
	}
	return res, rows.Err()
}

func loadDraftsForPlans(ctx context.Context, exec pgxdb.PgxExecutor, planIDs []string) (map[string][]plan.NodeDraft, error) {
	rows, err := exec.Query(
		ctx,
		`SELECT plan_id, draft_id, title, node_type, summary, why_context,
			operation, target_node_id, target_version, active_paying_customers, impact_edges
		FROM plan_node_drafts
		WHERE plan_id = ANY($1)
		ORDER BY sort_order ASC, draft_id ASC`,
		planIDs,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres load plan_node_drafts: %w", err)
	}
	defer rows.Close()

	res := make(map[string][]plan.NodeDraft)
	for rows.Next() {
		var (
			pid       string
			d         plan.NodeDraft
			nodeType  string
			op        string
			edgeBytes []byte
		)
		if err := rows.Scan(
			&pid, &d.ID, &d.Title, &nodeType, &d.Summary, &d.WhyContext,
			&op, &d.TargetNodeID, &d.TargetVersion, &d.ActivePayingCustomers, &edgeBytes,
		); err != nil {
			return nil, fmt.Errorf("postgres scan plan_node_draft: %w", err)
		}
		d.NodeType = decision.NodeType(nodeType)
		d.Operation = plan.DraftOperation(op)
		if len(edgeBytes) > 0 {
			if err := json.Unmarshal(edgeBytes, &d.ImpactEdges); err != nil {
				return nil, fmt.Errorf("postgres unmarshal draft impact_edges: %w", err)
			}
		}
		if d.ImpactEdges == nil {
			d.ImpactEdges = []plan.DraftEdge{}
		}
		res[pid] = append(res[pid], d)
	}
	return res, rows.Err()
}

func nonNilSlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return slices.Clone(in)
}

var (
	_ planstore.Repository             = (*PlanRepository)(nil)
	_ planstore.DecisionSnapshotReader = (*PlanRepository)(nil)
)
