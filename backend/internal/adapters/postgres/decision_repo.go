package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// DecisionRepository implements auditstore.DecisionRepository backed by PostgreSQL 16.
type DecisionRepository struct {
	pool *pgxpool.Pool
}

// NewDecisionRepository constructs a PostgreSQL DecisionRepository.
func NewDecisionRepository(pool *pgxpool.Pool) *DecisionRepository {
	return &DecisionRepository{pool: pool}
}

func (r *DecisionRepository) UpsertBusinessUnit(ctx context.Context, bu auditstore.BusinessUnitView) error {
	exec := pgxdb.Executor(ctx, r.pool)
	createdAt := bu.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO business_units_projection (bu_id, name, description, visibility_group, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (bu_id) DO UPDATE SET
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			visibility_group = EXCLUDED.visibility_group,
			updated_at = NOW()`,
		bu.BUID, bu.Name, bu.Description, bu.VisibilityGroup, createdAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres upsert business unit: %w", err)
	}
	return nil
}

func (r *DecisionRepository) ListBusinessUnits(ctx context.Context, permittedBUIDs []string) ([]auditstore.BusinessUnitView, error) {
	if len(permittedBUIDs) == 0 {
		return []auditstore.BusinessUnitView{}, nil
	}
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT bu_id, name, description, visibility_group, created_at
		FROM business_units_projection
		WHERE bu_id = ANY($1)
		ORDER BY bu_id ASC`,
		permittedBUIDs,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list business units: %w", err)
	}
	defer rows.Close()

	var out []auditstore.BusinessUnitView
	for rows.Next() {
		var bu auditstore.BusinessUnitView
		if err := rows.Scan(&bu.BUID, &bu.Name, &bu.Description, &bu.VisibilityGroup, &bu.CreatedAt); err != nil {
			return nil, fmt.Errorf("postgres scan business unit: %w", err)
		}
		bu.CreatedAt = bu.CreatedAt.UTC()
		out = append(out, bu)
	}
	return out, rows.Err()
}

func (r *DecisionRepository) GetBusinessUnit(ctx context.Context, buID string) (auditstore.BusinessUnitView, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	var bu auditstore.BusinessUnitView
	err := exec.QueryRow(
		ctx,
		`SELECT bu_id, name, description, visibility_group, created_at
		FROM business_units_projection
		WHERE bu_id = $1`,
		buID,
	).Scan(&bu.BUID, &bu.Name, &bu.Description, &bu.VisibilityGroup, &bu.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auditstore.BusinessUnitView{}, auditstore.ErrNotFound
		}
		return auditstore.BusinessUnitView{}, fmt.Errorf("postgres get business unit: %w", err)
	}
	bu.CreatedAt = bu.CreatedAt.UTC()
	return bu, nil
}

func (r *DecisionRepository) UpsertNode(ctx context.Context, node auditstore.DecisionNodeView) error {
	exec := pgxdb.Executor(ctx, r.pool)
	whyJSON, err := marshalJSONOrEmptyArray(node.WhyRefs)
	if err != nil {
		return fmt.Errorf("postgres marshal why_refs: %w", err)
	}
	rulesJSON, err := marshalJSONOrEmptyArray(node.Rules)
	if err != nil {
		return fmt.Errorf("postgres marshal rules: %w", err)
	}
	cornerJSON, err := marshalJSONOrEmptyArray(node.CornerCases)
	if err != nil {
		return fmt.Errorf("postgres marshal corner_cases: %w", err)
	}

	if _, err := exec.Exec(
		ctx,
		`INSERT INTO decision_nodes_projection (
			node_id, bu_id, node_type, lifecycle_state, risk_tier, aggregate_version,
			title, summary, owner_user_id, owner_role, active_paying_customers,
			visibility_group, spec_digest, code_commit_sha, taskrun_id,
			why_refs, rules, corner_cases, stale_reason, last_event_seq, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11,
			$12, $13, $14, $15,
			$16::jsonb, $17::jsonb, $18::jsonb, $19, $20, $21, $22
		)
		ON CONFLICT (node_id) DO UPDATE SET
			bu_id = EXCLUDED.bu_id,
			node_type = EXCLUDED.node_type,
			lifecycle_state = EXCLUDED.lifecycle_state,
			risk_tier = EXCLUDED.risk_tier,
			aggregate_version = EXCLUDED.aggregate_version,
			title = EXCLUDED.title,
			summary = EXCLUDED.summary,
			owner_user_id = EXCLUDED.owner_user_id,
			owner_role = EXCLUDED.owner_role,
			active_paying_customers = EXCLUDED.active_paying_customers,
			visibility_group = EXCLUDED.visibility_group,
			spec_digest = EXCLUDED.spec_digest,
			code_commit_sha = EXCLUDED.code_commit_sha,
			taskrun_id = EXCLUDED.taskrun_id,
			why_refs = EXCLUDED.why_refs,
			rules = EXCLUDED.rules,
			corner_cases = EXCLUDED.corner_cases,
			stale_reason = EXCLUDED.stale_reason,
			last_event_seq = EXCLUDED.last_event_seq,
			updated_at = EXCLUDED.updated_at`,
		string(node.NodeID),
		node.BUID,
		string(node.NodeType),
		string(node.LifecycleState),
		string(node.RiskTier),
		node.AggregateVersion,
		node.Title,
		node.Summary,
		node.OwnerUserID,
		string(node.OwnerRole),
		node.ActivePayingCustomers,
		node.VisibilityGroup,
		nullIfEmpty(node.SpecDigest),
		nullIfEmpty(node.CodeCommitSHA),
		nullIfEmpty(node.TaskRunID),
		whyJSON,
		rulesJSON,
		cornerJSON,
		nullIfEmpty(node.StaleReason),
		node.LastEventSeq,
		node.CreatedAt.UTC(),
		node.UpdatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres upsert node: %w", err)
	}
	return nil
}

func (r *DecisionRepository) GetNode(ctx context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT node_id, bu_id, node_type, lifecycle_state, risk_tier, aggregate_version,
			title, summary, owner_user_id, owner_role, active_paying_customers,
			visibility_group, spec_digest, code_commit_sha, taskrun_id,
			why_refs, rules, corner_cases, stale_reason, last_event_seq, created_at, updated_at
		FROM decision_nodes_projection
		WHERE bu_id = $1 AND node_id = $2`,
		buID, string(nodeID),
	)
	node, err := scanNodeRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auditstore.DecisionNodeView{}, auditstore.ErrNotFound
		}
		return auditstore.DecisionNodeView{}, fmt.Errorf("postgres get node: %w", err)
	}
	return node, nil
}

func (r *DecisionRepository) ListNodes(ctx context.Context, buID string) ([]auditstore.DecisionNodeView, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT node_id, bu_id, node_type, lifecycle_state, risk_tier, aggregate_version,
			title, summary, owner_user_id, owner_role, active_paying_customers,
			visibility_group, spec_digest, code_commit_sha, taskrun_id,
			why_refs, rules, corner_cases, stale_reason, last_event_seq, created_at, updated_at
		FROM decision_nodes_projection
		WHERE bu_id = $1
		ORDER BY created_at ASC, node_id ASC`,
		buID,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list nodes: %w", err)
	}
	defer rows.Close()

	var out []auditstore.DecisionNodeView
	for rows.Next() {
		node, err := scanNodeRow(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres scan node: %w", err)
		}
		out = append(out, node)
	}
	return out, rows.Err()
}

func (r *DecisionRepository) UpsertEdge(ctx context.Context, edge decision.ImpactEdge, lastEventSeq int64) error {
	exec := pgxdb.Executor(ctx, r.pool)
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO impact_edges_projection (
			edge_id, bu_id, source_node_id, target_node_id, edge_type,
			aggregate_version, is_active, last_event_seq, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (edge_id) DO UPDATE SET
			bu_id = EXCLUDED.bu_id,
			source_node_id = EXCLUDED.source_node_id,
			target_node_id = EXCLUDED.target_node_id,
			edge_type = EXCLUDED.edge_type,
			aggregate_version = EXCLUDED.aggregate_version,
			is_active = EXCLUDED.is_active,
			last_event_seq = EXCLUDED.last_event_seq,
			updated_at = EXCLUDED.updated_at`,
		string(edge.ID),
		edge.BUID,
		string(edge.SourceNodeID),
		string(edge.TargetNodeID),
		string(edge.EdgeType),
		edge.AggregateVersion,
		edge.IsActive,
		lastEventSeq,
		edge.UpdatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres upsert edge: %w", err)
	}
	return nil
}

func (r *DecisionRepository) ListEdges(ctx context.Context, buID string) ([]decision.ImpactEdge, error) {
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
		return nil, fmt.Errorf("postgres list edges: %w", err)
	}
	defer rows.Close()
	return scanEdgeRows(rows)
}

func (r *DecisionRepository) ListDownstreamEdges(ctx context.Context, buID string, upstreamNodeID decision.NodeID) ([]decision.ImpactEdge, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT edge_id, bu_id, source_node_id, target_node_id, edge_type, aggregate_version, is_active, updated_at
		FROM impact_edges_projection
		WHERE bu_id = $1 AND is_active = TRUE
		  AND (
			(target_node_id = $2 AND edge_type IN ('depends_on', 'implements'))
			OR
			(source_node_id = $2 AND edge_type = 'supports')
		  )
		ORDER BY updated_at ASC, edge_id ASC`,
		buID, string(upstreamNodeID),
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list downstream edges: %w", err)
	}
	defer rows.Close()
	return scanEdgeRows(rows)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanNodeRow(row rowScanner) (auditstore.DecisionNodeView, error) {
	var (
		n          auditstore.DecisionNodeView
		idStr      string
		typeStr    string
		stateStr   string
		riskStr    string
		roleStr    string
		specDigest sql.NullString
		commitSHA  sql.NullString
		taskRunID  sql.NullString
		stale      sql.NullString
		whyBytes   []byte
		rulesBytes []byte
		cornBytes  []byte
	)
	if err := row.Scan(
		&idStr,
		&n.BUID,
		&typeStr,
		&stateStr,
		&riskStr,
		&n.AggregateVersion,
		&n.Title,
		&n.Summary,
		&n.OwnerUserID,
		&roleStr,
		&n.ActivePayingCustomers,
		&n.VisibilityGroup,
		&specDigest,
		&commitSHA,
		&taskRunID,
		&whyBytes,
		&rulesBytes,
		&cornBytes,
		&stale,
		&n.LastEventSeq,
		&n.CreatedAt,
		&n.UpdatedAt,
	); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	n.NodeID = decision.NodeID(idStr)
	n.NodeType = decision.NodeType(typeStr)
	n.LifecycleState = decision.LifecycleState(stateStr)
	n.RiskTier = decision.RiskTier(riskStr)
	n.OwnerRole = identity.Role(roleStr)
	n.SpecDigest = specDigest.String
	n.CodeCommitSHA = commitSHA.String
	n.TaskRunID = taskRunID.String
	n.StaleReason = stale.String
	n.CreatedAt = n.CreatedAt.UTC()
	n.UpdatedAt = n.UpdatedAt.UTC()

	if len(whyBytes) > 0 {
		if err := json.Unmarshal(whyBytes, &n.WhyRefs); err != nil {
			return auditstore.DecisionNodeView{}, fmt.Errorf("unmarshal why_refs: %w", err)
		}
	}
	if len(rulesBytes) > 0 {
		if err := json.Unmarshal(rulesBytes, &n.Rules); err != nil {
			return auditstore.DecisionNodeView{}, fmt.Errorf("unmarshal rules: %w", err)
		}
	}
	if len(cornBytes) > 0 {
		if err := json.Unmarshal(cornBytes, &n.CornerCases); err != nil {
			return auditstore.DecisionNodeView{}, fmt.Errorf("unmarshal corner_cases: %w", err)
		}
	}
	return n, nil
}

func scanEdgeRows(rows pgx.Rows) ([]decision.ImpactEdge, error) {
	var out []decision.ImpactEdge
	for rows.Next() {
		var (
			e         decision.ImpactEdge
			edgeID    string
			srcID     string
			dstID     string
			edgeType  string
			updatedAt time.Time
		)
		if err := rows.Scan(&edgeID, &e.BUID, &srcID, &dstID, &edgeType, &e.AggregateVersion, &e.IsActive, &updatedAt); err != nil {
			return nil, fmt.Errorf("postgres scan edge: %w", err)
		}
		e.ID = decision.EdgeID(edgeID)
		e.SourceNodeID = decision.NodeID(srcID)
		e.TargetNodeID = decision.NodeID(dstID)
		e.EdgeType = decision.EdgeType(edgeType)
		e.UpdatedAt = updatedAt.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

func marshalJSONOrEmptyArray[T any](items []T) (string, error) {
	if len(items) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

var _ auditstore.DecisionRepository = (*DecisionRepository)(nil)
