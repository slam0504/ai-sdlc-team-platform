package decision

import "slices"

// EdgeSemantic declares stale-propagation behavior and directionality for an EdgeType.
type EdgeSemantic struct {
	EdgeType           EdgeType
	PropagatesStale    bool
	DownstreamIsSource bool
}

// DownstreamNode returns the downstream node ID when upstreamID changes along edge,
// or ("", false) when this semantic does not propagate stale from upstreamID.
func (s EdgeSemantic) DownstreamNode(edge ImpactEdge, upstreamID NodeID) (NodeID, bool) {
	if !s.PropagatesStale {
		return "", false
	}
	if s.DownstreamIsSource {
		if edge.TargetNodeID == upstreamID {
			return edge.SourceNodeID, true
		}
		return "", false
	}
	if edge.SourceNodeID == upstreamID {
		return edge.TargetNodeID, true
	}
	return "", false
}

var defaultEdgeSemantics = []EdgeSemantic{
	{EdgeType: EdgeSupports, PropagatesStale: true, DownstreamIsSource: false},
	{EdgeType: EdgeImplements, PropagatesStale: true, DownstreamIsSource: true},
	{EdgeType: EdgeDependsOn, PropagatesStale: true, DownstreamIsSource: true},
	{EdgeType: EdgeValidatedBy, PropagatesStale: false, DownstreamIsSource: false},
	{EdgeType: EdgeContradicts, PropagatesStale: false, DownstreamIsSource: false},
}

var edgeSemanticByType = func() map[EdgeType]EdgeSemantic {
	m := make(map[EdgeType]EdgeSemantic, len(defaultEdgeSemantics))
	for _, s := range defaultEdgeSemantics {
		m[s.EdgeType] = s
	}
	return m
}()

// Semantic returns the declarative EdgeSemantic for e, if e is a canonical EdgeType.
func (e EdgeType) Semantic() (EdgeSemantic, bool) {
	s, ok := edgeSemanticByType[e]
	return s, ok
}

// AllEdgeSemantics returns all canonical EdgeSemantic entries in declaration order.
func AllEdgeSemantics() []EdgeSemantic {
	return slices.Clone(defaultEdgeSemantics)
}

// StalePropagatingEdges returns the EdgeSemantic entries that propagate Stale status.
func StalePropagatingEdges() []EdgeSemantic {
	out := make([]EdgeSemantic, 0, len(defaultEdgeSemantics))
	for _, s := range defaultEdgeSemantics {
		if s.PropagatesStale {
			out = append(out, s)
		}
	}
	return out
}
