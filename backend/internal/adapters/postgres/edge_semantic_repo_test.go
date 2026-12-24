package postgres_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestDecisionRepository_ListDownstreamEdges_EdgeSemanticEquivalence(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	es := postgres.NewEventStore(pool)
	repo := postgres.NewDecisionRepository(pool)

	env, err := es.Append(ctx, auditstore.AppendInput{
		BUID:            "bu-alpha",
		AggregateType:   "impact_edge",
		AggregateID:     "edge-seed",
		ExpectedVersion: 0,
		EventType:       "ImpactEdgeSeeded",
		SchemaVersion:   1,
		OccurredAt:      time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC),
		Actor: identity.Actor{
			UserID: "usr-builder-1",
			Role:   identity.RoleBuilder,
			Via:    identity.ViaWeb,
		},
		Payload: json.RawMessage(`{"seed":true}`),
	})
	if err != nil {
		t.Fatalf("append seed event: %v", err)
	}

	const upstream = decision.NodeID("node-upstream")
	baseTime := time.Date(2026, 12, 24, 12, 1, 0, 0, time.UTC)

	// Insert both directions (upstream as source AND upstream as target) for all 5 EdgeTypes,
	// plus inactive and cross-BU edges to confirm filtering equivalence.
	seedEdges := []struct {
		edge           decision.ImpactEdge
		wantDownstream bool
		wantTargetNode decision.NodeID
	}{
		// 1. supports: PropagatesStale=true, DownstreamIsSource=false (upstream=source -> downstream=target)
		{
			edge: decision.ImpactEdge{
				ID:               "edge-supports-fwd",
				BUID:             "bu-alpha",
				SourceNodeID:     upstream,
				TargetNodeID:     "node-supports-target",
				EdgeType:         decision.EdgeSupports,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(1 * time.Second),
			},
			wantDownstream: true,
			wantTargetNode: "node-supports-target",
		},
		{
			edge: decision.ImpactEdge{
				ID:               "edge-supports-rev",
				BUID:             "bu-alpha",
				SourceNodeID:     "node-supports-src",
				TargetNodeID:     upstream,
				EdgeType:         decision.EdgeSupports,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(2 * time.Second),
			},
			wantDownstream: false,
		},
		// 2. implements: PropagatesStale=true, DownstreamIsSource=true (upstream=target -> downstream=source)
		{
			edge: decision.ImpactEdge{
				ID:               "edge-implements-fwd",
				BUID:             "bu-alpha",
				SourceNodeID:     "node-implements-src",
				TargetNodeID:     upstream,
				EdgeType:         decision.EdgeImplements,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(3 * time.Second),
			},
			wantDownstream: true,
			wantTargetNode: "node-implements-src",
		},
		{
			edge: decision.ImpactEdge{
				ID:               "edge-implements-rev",
				BUID:             "bu-alpha",
				SourceNodeID:     upstream,
				TargetNodeID:     "node-implements-target",
				EdgeType:         decision.EdgeImplements,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(4 * time.Second),
			},
			wantDownstream: false,
		},
		// 3. depends_on: PropagatesStale=true, DownstreamIsSource=true (upstream=target -> downstream=source)
		{
			edge: decision.ImpactEdge{
				ID:               "edge-depends-fwd",
				BUID:             "bu-alpha",
				SourceNodeID:     "node-depends-src",
				TargetNodeID:     upstream,
				EdgeType:         decision.EdgeDependsOn,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(5 * time.Second),
			},
			wantDownstream: true,
			wantTargetNode: "node-depends-src",
		},
		{
			edge: decision.ImpactEdge{
				ID:               "edge-depends-rev",
				BUID:             "bu-alpha",
				SourceNodeID:     upstream,
				TargetNodeID:     "node-depends-target",
				EdgeType:         decision.EdgeDependsOn,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(6 * time.Second),
			},
			wantDownstream: false,
		},
		// 4. validated_by: PropagatesStale=false (never downstream in either direction)
		{
			edge: decision.ImpactEdge{
				ID:               "edge-validated-fwd",
				BUID:             "bu-alpha",
				SourceNodeID:     upstream,
				TargetNodeID:     "node-validated-target",
				EdgeType:         decision.EdgeValidatedBy,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(7 * time.Second),
			},
			wantDownstream: false,
		},
		{
			edge: decision.ImpactEdge{
				ID:               "edge-validated-rev",
				BUID:             "bu-alpha",
				SourceNodeID:     "node-validated-src",
				TargetNodeID:     upstream,
				EdgeType:         decision.EdgeValidatedBy,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(8 * time.Second),
			},
			wantDownstream: false,
		},
		// 5. contradicts: PropagatesStale=false (never downstream in either direction)
		{
			edge: decision.ImpactEdge{
				ID:               "edge-contradicts-fwd",
				BUID:             "bu-alpha",
				SourceNodeID:     upstream,
				TargetNodeID:     "node-contradicts-target",
				EdgeType:         decision.EdgeContradicts,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(9 * time.Second),
			},
			wantDownstream: false,
		},
		{
			edge: decision.ImpactEdge{
				ID:               "edge-contradicts-rev",
				BUID:             "bu-alpha",
				SourceNodeID:     "node-contradicts-src",
				TargetNodeID:     upstream,
				EdgeType:         decision.EdgeContradicts,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(10 * time.Second),
			},
			wantDownstream: false,
		},
		// Inactive and cross-BU edges must be excluded even for propagating edge types.
		{
			edge: decision.ImpactEdge{
				ID:               "edge-inactive-depends",
				BUID:             "bu-alpha",
				SourceNodeID:     "node-inactive-src",
				TargetNodeID:     upstream,
				EdgeType:         decision.EdgeDependsOn,
				AggregateVersion: 1,
				IsActive:         false,
				UpdatedAt:        baseTime.Add(11 * time.Second),
			},
			wantDownstream: false,
		},
		{
			edge: decision.ImpactEdge{
				ID:               "edge-other-bu-supports",
				BUID:             "bu-beta",
				SourceNodeID:     upstream,
				TargetNodeID:     "node-beta-target",
				EdgeType:         decision.EdgeSupports,
				AggregateVersion: 1,
				IsActive:         true,
				UpdatedAt:        baseTime.Add(12 * time.Second),
			},
			wantDownstream: false,
		},
	}

	var wantIDs []string
	for _, item := range seedEdges {
		if err := repo.UpsertEdge(ctx, item.edge, env.EventSeq); err != nil {
			t.Fatalf("upsert edge %s: %v", item.edge.ID, err)
		}
		sem, ok := item.edge.EdgeType.Semantic()
		if !ok {
			t.Fatalf("missing EdgeSemantic for %s", item.edge.EdgeType)
		}
		if item.edge.BUID == "bu-alpha" && item.edge.IsActive {
			down, propagates := sem.DownstreamNode(item.edge, upstream)
			if propagates != item.wantDownstream {
				t.Fatalf("EdgeSemantic mismatch for %s: propagates=%v want=%v", item.edge.ID, propagates, item.wantDownstream)
			}
			if propagates && down != item.wantTargetNode {
				t.Fatalf("EdgeSemantic downstream node for %s: got=%s want=%s", item.edge.ID, down, item.wantTargetNode)
			}
		}
		if item.wantDownstream {
			wantIDs = append(wantIDs, string(item.edge.ID))
		}
	}

	gotEdges, err := repo.ListDownstreamEdges(ctx, "bu-alpha", upstream)
	if err != nil {
		t.Fatalf("ListDownstreamEdges: %v", err)
	}
	gotIDs := make([]string, 0, len(gotEdges))
	for _, e := range gotEdges {
		gotIDs = append(gotIDs, string(e.ID))
	}

	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("ListDownstreamEdges IDs = %v, want %v", gotIDs, wantIDs)
	}
}
