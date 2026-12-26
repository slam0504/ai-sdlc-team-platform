package postgres

import (
	"context"
	"fmt"
	"strings"

	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

// LookupUniqueDropPlanIDByTargetNode returns the unique applied Plan ID that proposed dropping targetNodeID,
// or an empty string if no matching applied drop draft exists or multiple applied plans conflict.
func (r *PlanRepository) LookupUniqueDropPlanIDByTargetNode(ctx context.Context, buID, targetNodeID string) (string, error) {
	buID = strings.TrimSpace(buID)
	targetNodeID = strings.TrimSpace(targetNodeID)
	if buID == "" || targetNodeID == "" {
		return "", nil
	}
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT DISTINCT d.plan_id
		FROM plan_node_drafts d
		JOIN plans p ON p.plan_id = d.plan_id
		WHERE p.bu_id = $1
		  AND p.status = 'applied'
		  AND d.operation = 'drop'
		  AND d.target_node_id = $2
		LIMIT 2`,
		buID, targetNodeID,
	)
	if err != nil {
		return "", fmt.Errorf("postgres lookup unique drop plan by target node: %w", err)
	}
	defer rows.Close()

	var found string
	for rows.Next() {
		var planID string
		if err := rows.Scan(&planID); err != nil {
			return "", fmt.Errorf("postgres scan unique drop plan id: %w", err)
		}
		if found != "" {
			return "", nil
		}
		found = planID
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("postgres iterate unique drop plan ids: %w", err)
	}
	return found, nil
}

var _ planstore.DropPlanTargetLookup = (*PlanRepository)(nil)
