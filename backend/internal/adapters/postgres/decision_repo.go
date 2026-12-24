package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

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
