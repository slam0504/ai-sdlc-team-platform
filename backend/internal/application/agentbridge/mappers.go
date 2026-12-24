package agentbridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func validateGate3AuthoritativeBindings(targetType, targetID string, bindings map[string]string) error {
	if v, exists := bindings["requested_target_type"]; exists && v != targetType {
		return ddd.NewRuleViolation("BINDING_TARGET_MISMATCH", "bindings.requested_target_type does not match target_aggregate_type")
	}
	if v, exists := bindings["taskrun_id"]; exists {
		if targetType != aggregateTypeTaskRun || v != targetID {
			return ddd.NewRuleViolation("BINDING_TARGET_MISMATCH", "bindings.taskrun_id does not match target task_run")
		}
	}
	return nil
}

func findValidActiveGate(views []auditstore.GateDecisionView, gateID gate.GateID, targetVersion int64, now time.Time) (auditstore.GateDecisionView, bool) {
	for i := len(views) - 1; i >= 0; i-- {
		v := views[i]
		if v.GateID == gateID &&
			v.State == gate.StateActive &&
			v.TargetAggregateType == decision.AggregateTypeDecisionNode &&
			v.TargetAggregateVersion == targetVersion &&
			v.ExpiresAt.After(now) {
			return v, true
		}
	}
	return auditstore.GateDecisionView{}, false
}

func stringBinding(bindings map[string]any, key string) string {
	if len(bindings) == 0 {
		return ""
	}
	raw, ok := bindings[key]
	if !ok || raw == nil {
		return ""
	}
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func findMatchingActiveTCA(
	views []auditstore.GateDecisionView,
	targetType, targetID string,
	expectedVer int64,
	now time.Time,
	expectedOracleSurface, expectedGate2ID string,
) (auditstore.GateDecisionView, error) {
	expectedOracle := strings.TrimSpace(expectedOracleSurface)
	expectedGate2 := strings.TrimSpace(expectedGate2ID)

	activeTCAs := make([]auditstore.GateDecisionView, 0)
	for i := len(views) - 1; i >= 0; i-- {
		v := views[i]
		if v.GateID == gate.GateTCA &&
			v.State == gate.StateActive &&
			v.TargetAggregateType == targetType &&
			v.TargetAggregateID == targetID &&
			v.TargetAggregateVersion == expectedVer &&
			v.ExpiresAt.After(now) {
			activeTCAs = append(activeTCAs, v)
		}
	}
	if len(activeTCAs) == 0 {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"MISSING_ACTIVE_TCA",
			fmt.Sprintf("active unexpired TCA gate matching node version %d is required", expectedVer),
		)
	}

	if expectedOracle == "" {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"TCA_ORACLE_SURFACE_MISMATCH",
			"oracle_surface does not match active TCA binding",
		)
	}

	oracleMatched := false
	for _, g := range activeTCAs {
		tcaOracle := stringBinding(g.Bindings, "oracle_surface")
		tcaGate2 := stringBinding(g.Bindings, "gate2_approval")
		if tcaOracle != "" && tcaOracle == expectedOracle {
			oracleMatched = true
			if expectedGate2 == "" || tcaGate2 == expectedGate2 {
				return g, nil
			}
		}
	}

	if oracleMatched {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"TCA_GATE2_BINDING_MISMATCH",
			"active TCA gate2_approval does not match TaskRun Gate2 decision",
		)
	}
	return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
		"TCA_ORACLE_SURFACE_MISMATCH",
		"oracle_surface does not match active TCA binding",
	)
}

func computeSpecManifestDigest(title, summary string, rules, cornerCases []string) string {
	payload, _ := json.Marshal(map[string]any{
		"title":        strings.TrimSpace(title),
		"summary":      strings.TrimSpace(summary),
		"rules":        rules,
		"corner_cases": cornerCases,
	})
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func computeCommandFingerprint(cmd any) (string, error) {
	raw, err := json.Marshal(cmd)
	if err != nil {
		return "", errorsx.Wrap(errorsx.CodeInternal, "marshal command fingerprint", err)
	}
	canonical, err := txkit.CanonicalJSON(raw)
	if err != nil {
		return "", errorsx.Wrap(errorsx.CodeInternal, "canonicalize command fingerprint", err)
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func toPromiseSummary(n auditstore.DecisionNodeView) PromiseSummary {
	return PromiseSummary{
		NodeID:           string(n.NodeID),
		BUID:             n.BUID,
		NodeType:         string(n.NodeType),
		LifecycleState:   string(n.LifecycleState),
		AggregateVersion: n.AggregateVersion,
		Title:            n.Title,
		Summary:          n.Summary,
		WhyRefs:          txkit.FromDomainWhyRefs(n.WhyRefs),
		Rules:            slices.Clone(n.Rules),
		CornerCases:      slices.Clone(n.CornerCases),
	}
}

func toGateSnapshot(g auditstore.GateDecisionView) GateSnapshot {
	return GateSnapshot{
		GateDecisionID:         string(g.GateDecisionID),
		BUID:                   g.BUID,
		GateID:                 string(g.GateID),
		State:                  string(g.State),
		TargetAggregateType:    g.TargetAggregateType,
		TargetAggregateID:      g.TargetAggregateID,
		TargetAggregateVersion: g.TargetAggregateVersion,
		AuthorUserID:           g.AuthorUserID,
		ExpiresAt:              g.ExpiresAt,
	}
}

func toNodeSnapshot(n auditstore.DecisionNodeView, edges []EdgeSnapshot, gates []GateSnapshot) NodeSnapshot {
	return NodeSnapshot{
		NodeID:           string(n.NodeID),
		BUID:             n.BUID,
		NodeType:         string(n.NodeType),
		LifecycleState:   string(n.LifecycleState),
		RiskTier:         string(n.RiskTier),
		AggregateVersion: n.AggregateVersion,
		Title:            n.Title,
		Summary:          n.Summary,
		OwnerUserID:      n.OwnerUserID,
		WhyRefs:          txkit.FromDomainWhyRefs(n.WhyRefs),
		Rules:            slices.Clone(n.Rules),
		CornerCases:      slices.Clone(n.CornerCases),
		RelatedEdges:     edges,
		Gates:            gates,
	}
}
