package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
)

const activeOwnerUniqueIndexName = "uq_plan_delegations_active_owner"

// PlanDelegationRepository implements plandelegation.Repository, SnapshotStore, and GateStatusReader backed by PostgreSQL 16.
type PlanDelegationRepository struct {
	pool *pgxpool.Pool
}

// NewPlanDelegationRepository constructs a PostgreSQL PlanDelegationRepository.
func NewPlanDelegationRepository(pool *pgxpool.Pool) *PlanDelegationRepository {
	return &PlanDelegationRepository{pool: pool}
}

func (r *PlanDelegationRepository) Create(ctx context.Context, d *plan.PlanDelegation) error {
	if d == nil {
		return errors.New("postgres create plan delegation: delegation must not be nil")
	}
	exec := pgxdb.Executor(ctx, r.pool)
	_, err := exec.Exec(
		ctx,
		`INSERT INTO plan_delegations (
			delegation_id, plan_id, bu_id, owner_user_id, status,
			snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
			version, sync_error, delegated_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		d.ID,
		d.PlanID,
		d.BUID,
		d.OwnerUserID,
		string(d.Status),
		d.SnapshotVersion,
		nonNilSlice(d.AppliedNodeIDs),
		nonNilSlice(d.StartedNodeIDs),
		nonNilSlice(d.CompletedNodeIDs),
		d.Version,
		d.SyncError,
		d.DelegatedAt.UTC(),
		d.UpdatedAt.UTC(),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == activeOwnerUniqueIndexName {
			return plandelegation.ErrDuplicateActiveDelegation
		}
		return fmt.Errorf("postgres insert plan_delegation: %w", err)
	}
	return nil
}

func (r *PlanDelegationRepository) GetByID(ctx context.Context, buID, delegationID string) (*plan.PlanDelegation, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT delegation_id, plan_id, bu_id, owner_user_id, status,
			snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
			version, sync_error, delegated_at, updated_at
		FROM plan_delegations
		WHERE bu_id = $1 AND delegation_id = $2`,
		buID, delegationID,
	)
	d, err := scanPlanDelegationRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, plandelegation.ErrNotFound
		}
		return nil, fmt.Errorf("postgres get plan_delegation: %w", err)
	}
	return d, nil
}

func (r *PlanDelegationRepository) GetActiveByPlanAndOwner(ctx context.Context, buID, planID, ownerUserID string) (*plan.PlanDelegation, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT delegation_id, plan_id, bu_id, owner_user_id, status,
			snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
			version, sync_error, delegated_at, updated_at
		FROM plan_delegations
		WHERE bu_id = $1
		  AND plan_id = $2
		  AND owner_user_id = $3
		  AND status NOT IN ('delivered', 'revoked')`,
		buID, planID, ownerUserID,
	)
	d, err := scanPlanDelegationRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, plandelegation.ErrNotFound
		}
		return nil, fmt.Errorf("postgres get active plan_delegation: %w", err)
	}
	return d, nil
}

func (r *PlanDelegationRepository) ListByPlan(ctx context.Context, buID, planID string) ([]*plan.PlanDelegation, error) {
	return r.queryDelegations(
		ctx,
		`SELECT delegation_id, plan_id, bu_id, owner_user_id, status,
			snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
			version, sync_error, delegated_at, updated_at
		FROM plan_delegations
		WHERE bu_id = $1 AND plan_id = $2
		ORDER BY delegated_at DESC, delegation_id ASC`,
		buID, planID,
	)
}

func (r *PlanDelegationRepository) ListByPlanAndOwner(ctx context.Context, buID, planID, ownerUserID string) ([]*plan.PlanDelegation, error) {
	return r.queryDelegations(
		ctx,
		`SELECT delegation_id, plan_id, bu_id, owner_user_id, status,
			snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
			version, sync_error, delegated_at, updated_at
		FROM plan_delegations
		WHERE bu_id = $1 AND plan_id = $2 AND owner_user_id = $3
		ORDER BY delegated_at DESC, delegation_id ASC`,
		buID, planID, ownerUserID,
	)
}

func (r *PlanDelegationRepository) ListByBUAndOwner(ctx context.Context, buID, ownerUserID string) ([]*plan.PlanDelegation, error) {
	return r.queryDelegations(
		ctx,
		`SELECT delegation_id, plan_id, bu_id, owner_user_id, status,
			snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
			version, sync_error, delegated_at, updated_at
		FROM plan_delegations
		WHERE bu_id = $1 AND owner_user_id = $2
		ORDER BY updated_at DESC, delegation_id ASC`,
		buID, ownerUserID,
	)
}

func (r *PlanDelegationRepository) ListNonTerminalByPlan(ctx context.Context, buID, planID string) ([]*plan.PlanDelegation, error) {
	return r.queryDelegations(
		ctx,
		`SELECT delegation_id, plan_id, bu_id, owner_user_id, status,
			snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
			version, sync_error, delegated_at, updated_at
		FROM plan_delegations
		WHERE bu_id = $1
		  AND plan_id = $2
		  AND status NOT IN ('delivered', 'revoked')
		ORDER BY delegated_at ASC, delegation_id ASC`,
		buID, planID,
	)
}

func (r *PlanDelegationRepository) ListNonTerminalByAppliedNode(ctx context.Context, buID, nodeID, ownerUserID string) ([]*plan.PlanDelegation, error) {
	trimmedOwner := strings.TrimSpace(ownerUserID)
	if trimmedOwner == "" {
		return r.queryDelegations(
			ctx,
			`SELECT delegation_id, plan_id, bu_id, owner_user_id, status,
				snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
				version, sync_error, delegated_at, updated_at
			FROM plan_delegations
			WHERE bu_id = $1
			  AND status NOT IN ('delivered', 'revoked')
			  AND applied_node_ids @> ARRAY[$2]::text[]
			ORDER BY delegated_at ASC, delegation_id ASC`,
			buID, nodeID,
		)
	}
	return r.queryDelegations(
		ctx,
		`SELECT delegation_id, plan_id, bu_id, owner_user_id, status,
			snapshot_version, applied_node_ids, started_node_ids, completed_node_ids,
			version, sync_error, delegated_at, updated_at
		FROM plan_delegations
		WHERE bu_id = $1
		  AND owner_user_id = $2
		  AND status NOT IN ('delivered', 'revoked')
		  AND applied_node_ids @> ARRAY[$3]::text[]
		ORDER BY delegated_at ASC, delegation_id ASC`,
		buID, trimmedOwner, nodeID,
	)
}

func (r *PlanDelegationRepository) UpdateWithVersion(ctx context.Context, d *plan.PlanDelegation, expectedVersion int64) error {
	if d == nil {
		return errors.New("postgres update plan delegation: delegation must not be nil")
	}
	if expectedVersion < 1 {
		return errors.New("postgres update plan delegation: expectedVersion must be >= 1")
	}

	nextVersion := d.Version
	if nextVersion <= expectedVersion {
		nextVersion = expectedVersion + 1
	}

	exec := pgxdb.Executor(ctx, r.pool)
	tag, err := exec.Exec(
		ctx,
		`UPDATE plan_delegations
		SET status = $4,
			snapshot_version = $5,
			applied_node_ids = $6,
			started_node_ids = $7,
			completed_node_ids = $8,
			version = $9,
			sync_error = $10,
			updated_at = $11
		WHERE delegation_id = $1 AND bu_id = $2 AND version = $3`,
		d.ID,
		d.BUID,
		expectedVersion,
		string(d.Status),
		d.SnapshotVersion,
		nonNilSlice(d.AppliedNodeIDs),
		nonNilSlice(d.StartedNodeIDs),
		nonNilSlice(d.CompletedNodeIDs),
		nextVersion,
		d.SyncError,
		d.UpdatedAt.UTC(),
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == activeOwnerUniqueIndexName {
			return plandelegation.ErrDuplicateActiveDelegation
		}
		return fmt.Errorf("postgres update plan_delegation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var currentVersion int64
		qErr := exec.QueryRow(
			ctx,
			`SELECT version FROM plan_delegations WHERE delegation_id = $1 AND bu_id = $2`,
			d.ID,
			d.BUID,
		).Scan(&currentVersion)
		if qErr != nil {
			if errors.Is(qErr, pgx.ErrNoRows) {
				return plandelegation.ErrNotFound
			}
			return fmt.Errorf("postgres check plan_delegation version: %w", qErr)
		}
		return &plandelegation.VersionConflictError{
			DelegationID:    d.ID,
			ExpectedVersion: expectedVersion,
			CurrentVersion:  currentVersion,
		}
	}

	d.Version = nextVersion
	return nil
}

func (r *PlanDelegationRepository) SaveSnapshot(ctx context.Context, snap plandelegation.SpecSnapshot) error {
	nodes := snap.Nodes
	if nodes == nil {
		nodes = []plandelegation.SpecNodeSnapshot{}
	}
	nodesJSON, err := json.Marshal(nodes)
	if err != nil {
		return fmt.Errorf("postgres marshal spec snapshot nodes: %w", err)
	}
	createdAt := snap.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	exec := pgxdb.Executor(ctx, r.pool)
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO plan_spec_snapshots (
			plan_id, delegation_id, snapshot_version, bu_id, title, goal,
			applied_node_ids, nodes_json, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)`,
		snap.PlanID,
		snap.DelegationID,
		snap.SnapshotVersion,
		snap.BUID,
		snap.Title,
		snap.Goal,
		nonNilSlice(snap.AppliedNodeIDs),
		string(nodesJSON),
		createdAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres insert plan_spec_snapshot: %w", err)
	}
	return nil
}

func (r *PlanDelegationRepository) GetSnapshot(ctx context.Context, delegationID string, snapshotVersion int) (plandelegation.SpecSnapshot, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT plan_id, delegation_id, snapshot_version, bu_id, title, goal,
			applied_node_ids, nodes_json, created_at
		FROM plan_spec_snapshots
		WHERE delegation_id = $1 AND snapshot_version = $2`,
		delegationID, snapshotVersion,
	)
	snap, err := scanSpecSnapshotRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return plandelegation.SpecSnapshot{}, plandelegation.ErrNotFound
		}
		return plandelegation.SpecSnapshot{}, fmt.Errorf("postgres get plan_spec_snapshot: %w", err)
	}
	return snap, nil
}

func (r *PlanDelegationRepository) GetLatestSnapshot(ctx context.Context, delegationID string) (plandelegation.SpecSnapshot, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT plan_id, delegation_id, snapshot_version, bu_id, title, goal,
			applied_node_ids, nodes_json, created_at
		FROM plan_spec_snapshots
		WHERE delegation_id = $1
		ORDER BY snapshot_version DESC
		LIMIT 1`,
		delegationID,
	)
	snap, err := scanSpecSnapshotRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return plandelegation.SpecSnapshot{}, plandelegation.ErrNotFound
		}
		return plandelegation.SpecSnapshot{}, fmt.Errorf("postgres get latest plan_spec_snapshot: %w", err)
	}
	return snap, nil
}

// ListAllGateStatesForPlan returns every Gate state associated with planID in buID
// across all lifecycle states (pending, active, rejected, expired, stale, superseded).
func (r *PlanDelegationRepository) ListAllGateStatesForPlan(ctx context.Context, buID, planID string) ([]gate.State, error) {
	buID = strings.TrimSpace(buID)
	planID = strings.TrimSpace(planID)
	if buID == "" || planID == "" {
		return []gate.State{}, nil
	}

	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT g.state
		FROM gate_decisions_projection g
		WHERE g.bu_id = $1
		  AND (
			g.bindings->>'plan_id' = $2
			OR (
				COALESCE(btrim(g.bindings->>'plan_id'), '') = ''
				AND g.target_aggregate_type = 'decision_node'
				AND EXISTS (
					SELECT 1
					FROM decision_nodes_projection n
					CROSS JOIN LATERAL jsonb_array_elements(n.why_refs) AS wr(elem)
					WHERE n.bu_id = g.bu_id
					  AND n.node_id = g.target_aggregate_id
					  AND (
						(lower(COALESCE(wr.elem->>'SourceType', wr.elem->>'source_type', '')) = 'plan'
							AND COALESCE(wr.elem->>'SourceID', wr.elem->>'source_id', '') IN ($2, 'plan:' || $2))
						OR COALESCE(wr.elem->>'SourceType', wr.elem->>'source_type', '') = 'plan:' || $2
						OR COALESCE(wr.elem->>'SourceID', wr.elem->>'source_id', '') = 'plan:' || $2
					  )
				)
			)
		  )
		ORDER BY g.created_at ASC, g.gate_decision_id ASC`,
		buID, planID,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list all gate states for plan: %w", err)
	}
	defer rows.Close()

	states := make([]gate.State, 0)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("postgres scan gate state for plan: %w", err)
		}
		states = append(states, gate.State(raw))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres iterate gate states for plan: %w", err)
	}
	return states, nil
}

func (r *PlanDelegationRepository) queryDelegations(ctx context.Context, query string, args ...any) ([]*plan.PlanDelegation, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("postgres query plan_delegations: %w", err)
	}
	defer rows.Close()

	out := make([]*plan.PlanDelegation, 0)
	for rows.Next() {
		d, err := scanPlanDelegationRow(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres scan plan_delegation: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres iterate plan_delegations: %w", err)
	}
	return out, nil
}

func scanPlanDelegationRow(row rowScanner) (*plan.PlanDelegation, error) {
	var (
		p      plan.RehydratePlanDelegationParams
		status string
	)
	if err := row.Scan(
		&p.ID,
		&p.PlanID,
		&p.BUID,
		&p.OwnerUserID,
		&status,
		&p.SnapshotVersion,
		&p.AppliedNodeIDs,
		&p.StartedNodeIDs,
		&p.CompletedNodeIDs,
		&p.Version,
		&p.SyncError,
		&p.DelegatedAt,
		&p.UpdatedAt,
	); err != nil {
		return nil, err
	}
	p.Status = plan.DelegationStatus(status)
	return plan.RehydratePlanDelegation(p), nil
}

func scanSpecSnapshotRow(row rowScanner) (plandelegation.SpecSnapshot, error) {
	var (
		snap       plandelegation.SpecSnapshot
		nodesBytes []byte
		createdAt  time.Time
	)
	if err := row.Scan(
		&snap.PlanID,
		&snap.DelegationID,
		&snap.SnapshotVersion,
		&snap.BUID,
		&snap.Title,
		&snap.Goal,
		&snap.AppliedNodeIDs,
		&nodesBytes,
		&createdAt,
	); err != nil {
		return plandelegation.SpecSnapshot{}, err
	}
	snap.AppliedNodeIDs = nonNilSlice(snap.AppliedNodeIDs)
	snap.CreatedAt = createdAt.UTC()
	if len(nodesBytes) > 0 {
		if err := json.Unmarshal(nodesBytes, &snap.Nodes); err != nil {
			return plandelegation.SpecSnapshot{}, fmt.Errorf("unmarshal nodes_json: %w", err)
		}
	}
	if snap.Nodes == nil {
		snap.Nodes = []plandelegation.SpecNodeSnapshot{}
	}
	return snap, nil
}

var (
	_ plandelegation.Repository       = (*PlanDelegationRepository)(nil)
	_ plandelegation.SnapshotStore    = (*PlanDelegationRepository)(nil)
	_ plandelegation.GateStatusReader = (*PlanDelegationRepository)(nil)
)
