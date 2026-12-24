package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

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
	downstreamAtSource, downstreamAtTarget := downstreamEdgeTypesByDirection()
	if len(downstreamAtSource) == 0 && len(downstreamAtTarget) == 0 {
		return nil, nil
	}
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT edge_id, bu_id, source_node_id, target_node_id, edge_type, aggregate_version, is_active, updated_at
		FROM impact_edges_projection
		WHERE bu_id = $1 AND is_active = TRUE
		  AND (
			(target_node_id = $2 AND edge_type = ANY($3))
			OR
			(source_node_id = $2 AND edge_type = ANY($4))
		  )
		ORDER BY updated_at ASC, edge_id ASC`,
		buID, string(upstreamNodeID), downstreamAtSource, downstreamAtTarget,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list downstream edges: %w", err)
	}
	defer rows.Close()
	return scanEdgeRows(rows)
}

func downstreamEdgeTypesByDirection() (downstreamAtSource, downstreamAtTarget []string) {
	downstreamAtSource = make([]string, 0)
	downstreamAtTarget = make([]string, 0)
	for _, sem := range decision.StalePropagatingEdges() {
		if sem.DownstreamIsSource {
			downstreamAtSource = append(downstreamAtSource, string(sem.EdgeType))
		} else {
			downstreamAtTarget = append(downstreamAtTarget, string(sem.EdgeType))
		}
	}
	return downstreamAtSource, downstreamAtTarget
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
