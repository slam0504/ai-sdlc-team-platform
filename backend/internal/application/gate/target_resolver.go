package gate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
	portsgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/gate"
)

type defaultTargetResolver struct {
	events         auditstore.EventStore
	decisionRepo   auditstore.DecisionRepository
	directoryStore directory.Store
}

// NewDefaultTargetResolver constructs the Stage-1 default portsgate.TargetResolver
// supporting decision_node and role_grant targets.
func NewDefaultTargetResolver(
	events auditstore.EventStore,
	decisionRepo auditstore.DecisionRepository,
	directoryStore directory.Store,
) portsgate.TargetResolver {
	return &defaultTargetResolver{
		events:         events,
		decisionRepo:   decisionRepo,
		directoryStore: directoryStore,
	}
}

func (r *defaultTargetResolver) SupportsTargetType(targetType string) bool {
	switch strings.TrimSpace(targetType) {
	case decision.AggregateTypeDecisionNode, "role_grant":
		return true
	default:
		return false
	}
}

func (r *defaultTargetResolver) ValidateAndResolveOpen(ctx context.Context, in portsgate.OpenTargetInput) (portsgate.TargetResolution, error) {
	targetType := strings.TrimSpace(in.TargetAggregateType)
	targetID := strings.TrimSpace(in.TargetAggregateID)

	switch targetType {
	case decision.AggregateTypeDecisionNode:
		if r.decisionRepo == nil {
			return portsgate.TargetResolution{}, errorsx.New(errorsx.CodeInternal, "decision repository not configured")
		}
		nodeID, err := decision.ParseNodeID(targetID)
		if err != nil {
			return portsgate.TargetResolution{}, err
		}
		node, err := r.decisionRepo.GetNode(ctx, in.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return portsgate.TargetResolution{}, errorsx.Wrap(errorsx.CodeNotFound, "target decision node not found", err)
			}
			return portsgate.TargetResolution{}, err
		}
		if in.TargetAggregateVersion != node.AggregateVersion {
			return portsgate.TargetResolution{}, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
				AggregateID:     targetID,
				ExpectedVersion: in.TargetAggregateVersion,
				CurrentVersion:  node.AggregateVersion,
			})
		}
		if in.GateID == gate.GateDropCustomer {
			if node.ActivePayingCustomers <= 0 {
				return portsgate.TargetResolution{}, ddd.NewRuleViolation("NO_PAYING_CUSTOMERS_AFFECTED", "drop_paying_customer gate requires target node with active_paying_customers > 0")
			}
			if affectedCount, ok := findIntBinding(in.Bindings, "affected_paying_customer_count"); ok && (affectedCount <= 0 || affectedCount != node.ActivePayingCustomers) {
				return portsgate.TargetResolution{}, ddd.NewRuleViolation(
					"INVALID_GATE_BINDING",
					fmt.Sprintf("affected_paying_customer_count must equal target node active_paying_customers (%d)", node.ActivePayingCustomers),
				)
			}
		}
		resolvedAuthor, err := r.resolveDecisionNodeAuthor(ctx, targetID, node)
		if err != nil {
			return portsgate.TargetResolution{}, err
		}
		return portsgate.TargetResolution{AuthorUserID: resolvedAuthor}, nil

	case "role_grant":
		if r.directoryStore == nil {
			return portsgate.TargetResolution{}, errorsx.New(errorsx.CodeInternal, "directory store not configured")
		}
		targetUser, err := r.directoryStore.LookupByUserID(ctx, targetID)
		if err != nil {
			if errors.Is(err, directory.ErrUserNotFound) {
				return portsgate.TargetResolution{}, errorsx.Wrap(errorsx.CodeNotFound, "target user not found", err)
			}
			return portsgate.TargetResolution{}, err
		}
		if in.TargetAggregateVersion != targetUser.RevocationEpoch {
			return portsgate.TargetResolution{}, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
				AggregateID:     targetID,
				ExpectedVersion: in.TargetAggregateVersion,
				CurrentVersion:  targetUser.RevocationEpoch,
			})
		}
		if targetPrincipalID, ok := gate.FindStringBinding(in.Bindings, "target_principal_id"); ok && targetPrincipalID != targetID {
			return portsgate.TargetResolution{}, ddd.NewRuleViolation(
				"INVALID_GATE_BINDING",
				fmt.Sprintf("target_principal_id must equal target_aggregate_id (%s)", targetID),
			)
		}
		if err := CheckRoleGrantOpenScope(in.BUID, in.Principal, in.Bindings); err != nil {
			return portsgate.TargetResolution{}, err
		}
		authorUserID := effectiveActorUserID(in.Actor)
		if authorUserID == "" {
			authorUserID = strings.TrimSpace(in.FallbackAuthorUserID)
		}
		return portsgate.TargetResolution{AuthorUserID: authorUserID}, nil

	case "task_run", "erasure_request":
		return portsgate.TargetResolution{}, ddd.NewRuleViolation(
			"UNSUPPORTED_TARGET_AGGREGATE_TYPE",
			fmt.Sprintf("target_aggregate_type %q is not supported in stage 1", targetType),
		)

	default:
		return portsgate.TargetResolution{}, ddd.NewRuleViolation(
			"UNSUPPORTED_TARGET_AGGREGATE_TYPE",
			fmt.Sprintf("target_aggregate_type %q is not supported", targetType),
		)
	}
}

func (r *defaultTargetResolver) ResolveExcludedAuthors(
	ctx context.Context,
	buID string,
	targetType string,
	targetID string,
	targetVersion int64,
	storedAuthorID string,
) ([]string, error) {
	var excluded []string
	addAuthor := func(raw string) {
		uid := strings.TrimSpace(raw)
		if uid == "" || slices.Contains(excluded, uid) {
			return
		}
		excluded = append(excluded, uid)
	}

	addAuthor(storedAuthorID)

	switch strings.TrimSpace(targetType) {
	case decision.AggregateTypeDecisionNode:
		if r.events != nil {
			evts, err := r.events.ListAggregateEvents(ctx, decision.AggregateTypeDecisionNode, targetID)
			if err != nil {
				return nil, err
			}
			for _, ev := range evts {
				if ev.AggregateVersion > targetVersion {
					continue
				}
				if ev.EventType == "DecisionNodeProposed" {
					if uid := effectiveActorUserID(ev.Actor); uid != "" {
						addAuthor(uid)
						break
					}
				}
			}
			foundModifier := false
			for i := len(evts) - 1; i >= 0; i-- {
				ev := evts[i]
				if ev.AggregateVersion > targetVersion {
					continue
				}
				if ev.EventType == "DecisionNodeRevised" || ev.EventType == "DecisionNodeProposed" {
					if uid := effectiveActorUserID(ev.Actor); uid != "" {
						addAuthor(uid)
						foundModifier = true
						break
					}
				}
			}
			if !foundModifier {
				for i := len(evts) - 1; i >= 0; i-- {
					ev := evts[i]
					if ev.AggregateVersion > targetVersion {
						continue
					}
					if uid := effectiveActorUserID(ev.Actor); uid != "" {
						addAuthor(uid)
						break
					}
				}
			}
		}
		if r.decisionRepo != nil {
			nodeID, err := decision.ParseNodeID(targetID)
			if err == nil {
				node, err := r.decisionRepo.GetNode(ctx, buID, nodeID)
				if err != nil && !errors.Is(err, auditstore.ErrNotFound) {
					return nil, err
				}
				if err == nil {
					addAuthor(node.OwnerUserID)
				}
			}
		}
	case "role_grant":
		addAuthor(targetID)
	}

	return excluded, nil
}

func (r *defaultTargetResolver) CheckDrift(ctx context.Context, buID string, gd *gate.GateDecision) (portsgate.DriftCheckResult, error) {
	switch gd.TargetAggregateType() {
	case decision.AggregateTypeDecisionNode:
		if r.decisionRepo == nil {
			return portsgate.DriftCheckResult{}, errorsx.New(errorsx.CodeInternal, "decision repository not configured")
		}
		nodeID, err := decision.ParseNodeID(gd.TargetAggregateID())
		if err != nil {
			return portsgate.DriftCheckResult{}, err
		}
		node, err := r.decisionRepo.GetNode(ctx, buID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return portsgate.DriftCheckResult{Drifted: true, Reason: "target decision node no longer exists"}, nil
			}
			return portsgate.DriftCheckResult{}, err
		}
		if node.AggregateVersion != gd.TargetAggregateVersion() {
			return portsgate.DriftCheckResult{
				Drifted: true,
				Reason:  fmt.Sprintf("target aggregate version or binding drifted (expected version %d, current %d)", gd.TargetAggregateVersion(), node.AggregateVersion),
			}, nil
		}
		if gd.GateID() == gate.GateDropCustomer {
			affectedCount, ok := findIntBinding(gd.Bindings(), "affected_paying_customer_count")
			if node.ActivePayingCustomers <= 0 || !ok || affectedCount <= 0 || affectedCount != node.ActivePayingCustomers {
				return portsgate.DriftCheckResult{
					Drifted: true,
					Reason:  fmt.Sprintf("target aggregate version or binding drifted (affected_paying_customer_count=%d, active_paying_customers=%d)", affectedCount, node.ActivePayingCustomers),
				}, nil
			}
		}
		return portsgate.DriftCheckResult{}, nil

	case "role_grant":
		if r.directoryStore == nil {
			return portsgate.DriftCheckResult{}, errorsx.New(errorsx.CodeInternal, "directory store not configured")
		}
		targetUser, err := r.directoryStore.LookupByUserID(ctx, gd.TargetAggregateID())
		if err != nil {
			if errors.Is(err, directory.ErrUserNotFound) {
				return portsgate.DriftCheckResult{Drifted: true, Reason: "target directory user no longer exists"}, nil
			}
			return portsgate.DriftCheckResult{}, err
		}
		if targetUser.Disabled || targetUser.RevocationEpoch != gd.TargetAggregateVersion() {
			return portsgate.DriftCheckResult{
				Drifted: true,
				Reason:  fmt.Sprintf("target aggregate version or binding drifted (expected epoch %d, current %d)", gd.TargetAggregateVersion(), targetUser.RevocationEpoch),
			}, nil
		}
		return portsgate.DriftCheckResult{}, nil

	default:
		return portsgate.DriftCheckResult{
			Drifted: true,
			Reason:  fmt.Sprintf("unsupported target_aggregate_type %q", gd.TargetAggregateType()),
		}, nil
	}
}

func (r *defaultTargetResolver) resolveDecisionNodeAuthor(ctx context.Context, targetID string, node auditstore.DecisionNodeView) (string, error) {
	if r.events != nil {
		evts, err := r.events.ListAggregateEvents(ctx, decision.AggregateTypeDecisionNode, targetID)
		if err != nil {
			return "", err
		}
		for i := len(evts) - 1; i >= 0; i-- {
			ev := evts[i]
			if ev.AggregateVersion > node.AggregateVersion {
				continue
			}
			if ev.EventType == "DecisionNodeRevised" || ev.EventType == "DecisionNodeProposed" {
				if uid := effectiveActorUserID(ev.Actor); uid != "" {
					return uid, nil
				}
			}
		}
		for i := len(evts) - 1; i >= 0; i-- {
			ev := evts[i]
			if ev.AggregateVersion > node.AggregateVersion {
				continue
			}
			if uid := effectiveActorUserID(ev.Actor); uid != "" {
				return uid, nil
			}
		}
	}
	return strings.TrimSpace(node.OwnerUserID), nil
}

func effectiveActorUserID(actor identity.Actor) string {
	if actor.Role == identity.RoleAgent {
		return strings.TrimSpace(actor.OwnerUserID)
	}
	return strings.TrimSpace(actor.UserID)
}

func findIntBinding(bindings []gate.BindingEntry, key string) (int, bool) {
	for _, b := range bindings {
		if b.Key == key && b.Kind == gate.BindingKindInt {
			return b.IntValue, true
		}
	}
	return 0, false
}
