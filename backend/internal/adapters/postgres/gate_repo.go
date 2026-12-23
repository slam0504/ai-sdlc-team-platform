package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// GateRepository implements auditstore.GateRepository backed by PostgreSQL 16.
type GateRepository struct {
	pool *pgxpool.Pool
}

// NewGateRepository constructs a PostgreSQL GateRepository.
func NewGateRepository(pool *pgxpool.Pool) *GateRepository {
	return &GateRepository{pool: pool}
}

// LockTargetForDecision acquires a transaction-scoped lock following the strict DAG order
// (directory_users < audit_chain_head < projections) to serialize target re-validation and mutation.
func (r *GateRepository) LockTargetForDecision(ctx context.Context, targetAggregateType, targetAggregateID string) error {
	exec := pgxdb.Executor(ctx, r.pool)
	switch strings.TrimSpace(targetAggregateType) {
	case decision.AggregateTypeDecisionNode:
		var lastSeq int64
		if err := exec.QueryRow(
			ctx,
			`SELECT /* gate-target-lock */ last_event_seq FROM audit_chain_head WHERE stream_id = 'global' FOR UPDATE`,
		).Scan(&lastSeq); err != nil {
			return fmt.Errorf("postgres lock decision_node target: %w", err)
		}
		return nil
	case "role_grant":
		var uid string
		err := exec.QueryRow(
			ctx,
			`SELECT /* gate-target-lock */ user_id FROM directory_users WHERE user_id = $1 FOR UPDATE`,
			strings.TrimSpace(targetAggregateID),
		).Scan(&uid)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("postgres lock role_grant target: %w", err)
		}
		// Maintain strict directory_users < audit_chain_head order so LockTargetForDecision
		// acquires all blocking locks before DecideGateTx re-samples decision time.
		var lastSeq int64
		if err := exec.QueryRow(
			ctx,
			`SELECT /* gate-target-lock */ last_event_seq FROM audit_chain_head WHERE stream_id = 'global' FOR UPDATE`,
		).Scan(&lastSeq); err != nil {
			return fmt.Errorf("postgres lock role_grant audit chain head: %w", err)
		}
		return nil
	default:
		return nil
	}
}

func (r *GateRepository) UpsertGate(ctx context.Context, gd auditstore.GateDecisionView) error {
	exec := pgxdb.Executor(ctx, r.pool)
	reqJSON, err := marshalRolesJSON(gd.RequiredRoles)
	if err != nil {
		return err
	}
	mandJSON, err := marshalRolesJSON(gd.MandatoryRoles)
	if err != nil {
		return err
	}
	appJSON, err := marshalJSONOrEmptyArray(gd.Approvals)
	if err != nil {
		return err
	}
	bindJSON := "{}"
	if len(gd.Bindings) > 0 {
		b, err := json.Marshal(gd.Bindings)
		if err != nil {
			return err
		}
		bindJSON = string(b)
	}

	if _, err := exec.Exec(
		ctx,
		`INSERT INTO gate_decisions_projection (
			gate_decision_id, bu_id, gate_id, state,
			target_aggregate_type, target_aggregate_id, target_aggregate_version,
			author_user_id, forbid_author_approval, min_approvers,
			required_roles, mandatory_roles, approvals, bindings,
			expires_at, aggregate_version, last_event_seq, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4,
			$5, $6, $7,
			$8, $9, $10,
			$11::jsonb, $12::jsonb, $13::jsonb, $14::jsonb,
			$15, $16, $17, $18, $19
		)
		ON CONFLICT (gate_decision_id) DO UPDATE SET
			state = EXCLUDED.state,
			approvals = EXCLUDED.approvals,
			bindings = EXCLUDED.bindings,
			expires_at = EXCLUDED.expires_at,
			aggregate_version = EXCLUDED.aggregate_version,
			last_event_seq = EXCLUDED.last_event_seq,
			updated_at = EXCLUDED.updated_at`,
		string(gd.GateDecisionID),
		gd.BUID,
		string(gd.GateID),
		string(gd.State),
		gd.TargetAggregateType,
		gd.TargetAggregateID,
		gd.TargetAggregateVersion,
		gd.AuthorUserID,
		gd.ForbidAuthorApproval,
		gd.MinApprovers,
		reqJSON,
		mandJSON,
		appJSON,
		bindJSON,
		gd.ExpiresAt.UTC(),
		gd.AggregateVersion,
		gd.LastEventSeq,
		gd.CreatedAt.UTC(),
		gd.UpdatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres upsert gate decision: %w", err)
	}
	return nil
}

func (r *GateRepository) GetGate(ctx context.Context, buID string, gateDecisionID gate.GateDecisionID) (auditstore.GateDecisionView, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT gate_decision_id, bu_id, gate_id, state,
			target_aggregate_type, target_aggregate_id, target_aggregate_version,
			author_user_id, forbid_author_approval, min_approvers,
			required_roles, mandatory_roles, approvals, bindings,
			expires_at, aggregate_version, last_event_seq, created_at, updated_at
		FROM gate_decisions_projection
		WHERE bu_id = $1 AND gate_decision_id = $2`,
		buID, string(gateDecisionID),
	)
	gd, err := scanGateRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auditstore.GateDecisionView{}, auditstore.ErrNotFound
		}
		return auditstore.GateDecisionView{}, fmt.Errorf("postgres get gate: %w", err)
	}
	return gd, nil
}

func (r *GateRepository) ListGates(ctx context.Context, buID string) ([]auditstore.GateDecisionView, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT gate_decision_id, bu_id, gate_id, state,
			target_aggregate_type, target_aggregate_id, target_aggregate_version,
			author_user_id, forbid_author_approval, min_approvers,
			required_roles, mandatory_roles, approvals, bindings,
			expires_at, aggregate_version, last_event_seq, created_at, updated_at
		FROM gate_decisions_projection
		WHERE bu_id = $1
		ORDER BY created_at ASC, gate_decision_id ASC`,
		buID,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list gates: %w", err)
	}
	defer rows.Close()
	return scanGateRows(rows)
}

func (r *GateRepository) FindLatestActiveGate(ctx context.Context, buID string, targetAggregateID string, gateID gate.GateID) (auditstore.GateDecisionView, bool, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT gate_decision_id, bu_id, gate_id, state,
			target_aggregate_type, target_aggregate_id, target_aggregate_version,
			author_user_id, forbid_author_approval, min_approvers,
			required_roles, mandatory_roles, approvals, bindings,
			expires_at, aggregate_version, last_event_seq, created_at, updated_at
		FROM gate_decisions_projection
		WHERE bu_id = $1 AND target_aggregate_id = $2 AND gate_id = $3 AND state = 'active' AND expires_at > NOW()
		ORDER BY updated_at DESC, aggregate_version DESC
		LIMIT 1`,
		buID, targetAggregateID, string(gateID),
	)
	gd, err := scanGateRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auditstore.GateDecisionView{}, false, nil
		}
		return auditstore.GateDecisionView{}, false, fmt.Errorf("postgres find latest active gate: %w", err)
	}
	return gd, true, nil
}

func (r *GateRepository) ListGatesForTarget(ctx context.Context, buID string, targetAggregateID string) ([]auditstore.GateDecisionView, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT gate_decision_id, bu_id, gate_id, state,
			target_aggregate_type, target_aggregate_id, target_aggregate_version,
			author_user_id, forbid_author_approval, min_approvers,
			required_roles, mandatory_roles, approvals, bindings,
			expires_at, aggregate_version, last_event_seq, created_at, updated_at
		FROM gate_decisions_projection
		WHERE bu_id = $1 AND target_aggregate_id = $2
		ORDER BY created_at ASC, gate_decision_id ASC`,
		buID, targetAggregateID,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list gates for target: %w", err)
	}
	defer rows.Close()
	return scanGateRows(rows)
}

func scanGateRows(rows pgx.Rows) ([]auditstore.GateDecisionView, error) {
	var out []auditstore.GateDecisionView
	for rows.Next() {
		gd, err := scanGateRow(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres scan gate: %w", err)
		}
		out = append(out, gd)
	}
	return out, rows.Err()
}

func scanGateRow(row rowScanner) (auditstore.GateDecisionView, error) {
	var (
		gd        auditstore.GateDecisionView
		idStr     string
		gateIDStr string
		stateStr  string
		reqBytes  []byte
		mandBytes []byte
		appBytes  []byte
		bindBytes []byte
	)
	if err := row.Scan(
		&idStr,
		&gd.BUID,
		&gateIDStr,
		&stateStr,
		&gd.TargetAggregateType,
		&gd.TargetAggregateID,
		&gd.TargetAggregateVersion,
		&gd.AuthorUserID,
		&gd.ForbidAuthorApproval,
		&gd.MinApprovers,
		&reqBytes,
		&mandBytes,
		&appBytes,
		&bindBytes,
		&gd.ExpiresAt,
		&gd.AggregateVersion,
		&gd.LastEventSeq,
		&gd.CreatedAt,
		&gd.UpdatedAt,
	); err != nil {
		return auditstore.GateDecisionView{}, err
	}
	gd.GateDecisionID = gate.GateDecisionID(idStr)
	gd.GateID = gate.GateID(gateIDStr)
	gd.State = gate.State(stateStr)
	gd.ExpiresAt = gd.ExpiresAt.UTC()
	gd.CreatedAt = gd.CreatedAt.UTC()
	gd.UpdatedAt = gd.UpdatedAt.UTC()

	var reqStrs []string
	if len(reqBytes) > 0 {
		if err := json.Unmarshal(reqBytes, &reqStrs); err != nil {
			return auditstore.GateDecisionView{}, fmt.Errorf("unmarshal required_roles: %w", err)
		}
	}
	for _, s := range reqStrs {
		gd.RequiredRoles = append(gd.RequiredRoles, identity.Role(s))
	}

	var mandStrs []string
	if len(mandBytes) > 0 {
		if err := json.Unmarshal(mandBytes, &mandStrs); err != nil {
			return auditstore.GateDecisionView{}, fmt.Errorf("unmarshal mandatory_roles: %w", err)
		}
	}
	for _, s := range mandStrs {
		gd.MandatoryRoles = append(gd.MandatoryRoles, identity.Role(s))
	}

	if len(appBytes) > 0 {
		if err := json.Unmarshal(appBytes, &gd.Approvals); err != nil {
			return auditstore.GateDecisionView{}, fmt.Errorf("unmarshal approvals: %w", err)
		}
	}
	if len(bindBytes) > 0 {
		if err := json.Unmarshal(bindBytes, &gd.Bindings); err != nil {
			return auditstore.GateDecisionView{}, fmt.Errorf("unmarshal bindings: %w", err)
		}
	}
	return gd, nil
}

func marshalRolesJSON(roles []identity.Role) (string, error) {
	strs := make([]string, 0, len(roles))
	for _, r := range roles {
		strs = append(strs, string(r))
	}
	return marshalJSONOrEmptyArray(strs)
}

var _ auditstore.GateRepository = (*GateRepository)(nil)
