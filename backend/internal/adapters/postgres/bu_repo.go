package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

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
