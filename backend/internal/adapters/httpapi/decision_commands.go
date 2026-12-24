package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func (h *DecisionHandler) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	serveIdempotentWrite(w, r, principal, buID, "create_decision_node", h.idem, h.svc.ExecuteIdempotent, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req createNodeRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if req.BUID != "" && req.BUID != buID {
			return nil, "", errorsx.New(errorsx.CodeInvalidArgument, "body bu_id does not match path bu_id")
		}
		if req.InitialState != "" && req.InitialState != string(decision.StateProposed) {
			return nil, "", ddd.NewRuleViolation("INVALID_INITIAL_STATE", "initial_state must be Proposed")
		}
		actor, err := actorFromPrincipal(principal, "")
		if err != nil {
			return nil, "", err
		}
		ownerUserID := strings.TrimSpace(req.OwnerUserID)
		if ownerUserID == "" {
			ownerUserID = principal.EffectiveOwnerID()
		}
		ownerRole := strings.TrimSpace(req.OwnerRole)
		if ownerRole == "" {
			ownerRole = string(actor.Role)
		}
		cmd := appdecision.CreateNodeCommand{
			BUID:                  buID,
			ExpectedVersion:       expectedVer,
			NodeType:              req.NodeType,
			Title:                 req.Title,
			Summary:               req.Summary,
			OwnerUserID:           ownerUserID,
			OwnerRole:             ownerRole,
			ActivePayingCustomers: req.ActivePayingCustomers,
			VisibilityGroup:       req.VisibilityGroup,
			SpecDigest:            req.SpecDigest,
			CodeCommitSHA:         req.CodeCommitSHA,
			TaskRunID:             req.TaskRunID,
			WhyRefs:               toDomainWhyRefs(req.WhyRefs),
			Rules:                 req.Rules,
			CornerCases:           req.CornerCases,
			Actor:                 actor,
			CorrelationID:         r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.CreateNodeTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusCreated, toNodeResponse(view), string(view.NodeID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleReviseNode(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}

	serveIdempotentWrite(w, r, principal, buID, "revise_decision_node:"+string(nodeID), h.idem, h.svc.ExecuteIdempotent, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req reviseNodeRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		actor, err := actorFromPrincipal(principal, "")
		if err != nil {
			return nil, "", err
		}
		if principal.IsAgent || actor.Role == identity.RoleAgent {
			current, err := h.svc.GetNode(r.Context(), buID, nodeID)
			if err == nil && current.LifecycleState != decision.StateProposed {
				return nil, "", errorsx.New(errorsx.CodeForbidden, "agent can only revise Proposed decision nodes")
			}
			if err != nil && errorsx.CodeOf(err) != errorsx.CodeNotFound {
				return nil, "", err
			}
		}
		var whyRefs []decision.WhyReference
		if req.WhyRefs != nil {
			whyRefs = toDomainWhyRefs(req.WhyRefs)
		}
		cmd := appdecision.ReviseNodeCommand{
			BUID:                  buID,
			NodeID:                nodeID,
			ExpectedVersion:       expectedVer,
			Title:                 req.Title,
			Summary:               req.Summary,
			ActivePayingCustomers: req.ActivePayingCustomers,
			SpecDigest:            req.SpecDigest,
			CodeCommitSHA:         req.CodeCommitSHA,
			TaskRunID:             req.TaskRunID,
			WhyRefs:               whyRefs,
			Rules:                 req.Rules,
			CornerCases:           req.CornerCases,
			Actor:                 actor,
			CorrelationID:         r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.ReviseNodeTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusOK, toNodeResponse(view), string(view.NodeID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleConfirmLowRisk(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	if principal.IsAgent || !principal.HasRole(identity.RoleSeller) {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "only seller role can confirm low-risk nodes"))
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}

	serveIdempotentWrite(w, r, principal, buID, "confirm_low_risk:"+string(nodeID), h.idem, h.svc.ExecuteIdempotent, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req confirmLowRiskRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if req.RiskTier != "" && req.RiskTier != string(decision.RiskLow) {
			return nil, "", ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "confirm endpoint only allows risk_tier=low")
		}
		if req.TargetLifecycleState != "" && req.TargetLifecycleState != string(decision.StateActive) {
			return nil, "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "confirm endpoint only allows target_lifecycle_state=Active")
		}
		actor, err := actorFromPrincipal(principal, req.ConfirmedByRole)
		if err != nil {
			return nil, "", err
		}
		if actor.Role != identity.RoleSeller {
			return nil, "", errorsx.New(errorsx.CodeForbidden, "only seller role can confirm low-risk nodes")
		}
		cmd := appdecision.ConfirmLowRiskCommand{
			BUID:             buID,
			NodeID:           nodeID,
			ExpectedVersion:  expectedVer,
			ConfirmationNote: req.ConfirmationNote,
			WhyRefs:          toDomainWhyRefs(req.WhyRefs),
			Actor:            actor,
			CorrelationID:    r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.ConfirmLowRiskTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusOK, toNodeResponse(view), string(view.NodeID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleTransitionLowRisk(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}

	serveIdempotentWrite(w, r, principal, buID, "low_risk_transition:"+string(nodeID), h.idem, h.svc.ExecuteIdempotent, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req transitionLowRiskRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		actor, fromState, targetState, err := authorizeLowRiskTransition(principal, req)
		if err != nil {
			return nil, "", err
		}
		note := strings.TrimSpace(req.ConfirmationNote)
		if note == "" {
			note = strings.TrimSpace(req.Reason)
		}
		if note == "" {
			note = strings.TrimSpace(req.Note)
		}
		cmd := appdecision.TransitionLowRiskCommand{
			BUID:            buID,
			NodeID:          nodeID,
			ExpectedVersion: expectedVer,
			FromState:       fromState,
			TargetState:     targetState,
			Note:            note,
			Actor:           actor,
			CorrelationID:   r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.TransitionLowRiskTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusOK, toNodeResponse(view), string(view.NodeID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleCreateImpactEdge(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	serveIdempotentWrite(w, r, principal, buID, "create_impact_edge", h.idem, h.svc.ExecuteIdempotent, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req createImpactEdgeRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if req.BUID != "" && req.BUID != buID {
			return nil, "", errorsx.New(errorsx.CodeInvalidArgument, "body bu_id does not match path bu_id")
		}
		srcID, err := decision.ParseNodeID(req.SourceNodeID)
		if err != nil {
			return nil, "", err
		}
		dstID, err := decision.ParseNodeID(req.TargetNodeID)
		if err != nil {
			return nil, "", err
		}
		actor, err := actorFromPrincipal(principal, "")
		if err != nil {
			return nil, "", err
		}
		cmd := appdecision.CreateImpactEdgeCommand{
			BUID:            buID,
			ExpectedVersion: expectedVer,
			SourceNodeID:    srcID,
			TargetNodeID:    dstID,
			EdgeType:        req.EdgeType,
			Actor:           actor,
			CorrelationID:   r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			edge, err := h.svc.CreateImpactEdgeTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusCreated, toEdgeResponse(edge), string(edge.ID), edge.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func authorizeLowRiskTransition(principal identity.Principal, req transitionLowRiskRequest) (identity.Actor, decision.LifecycleState, decision.LifecycleState, error) {
	if req.RiskTier != "" && req.RiskTier != string(decision.RiskLow) {
		return identity.Actor{}, "", "", ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "low-risk-transitions only allows risk_tier=low")
	}
	if principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor) {
		return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}

	action := strings.TrimSpace(req.DecisionAction)
	fromState := decision.LifecycleState(strings.TrimSpace(req.FromLifecycleState))
	target := decision.LifecycleState(strings.TrimSpace(req.TargetLifecycleState))

	if action == "" {
		if resolved, ok := decision.DefaultActionForLowRiskTarget(target); ok {
			action = resolved
		}
	}
	if action == "" {
		if principal.IsAgent {
			return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "agent cannot execute unspecified transition")
		}
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "decision_action or target_lifecycle_state is required")
	}

	expectedTarget, ok := decision.DefaultTargetForLowRiskAction(action)
	if !ok {
		if principal.IsAgent {
			return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "agent cannot execute unsupported transition")
		}
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "unsupported decision_action: "+action)
	}
	if target == "" {
		target = expectedTarget
	} else if target != expectedTarget {
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", fmt.Sprintf("%s requires target_lifecycle_state=%s", action, expectedTarget))
	}

	if principal.IsAgent && !lowRiskActionAllowsAgent(action) {
		return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, fmt.Sprintf("agent cannot execute %s transition", action))
	}
	if fromState == "" {
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_TRANSITION_STATE", "from_lifecycle_state is required")
	}
	rule, ok := decision.LookupLowRiskActionRule(action, fromState)
	if !fromState.IsValid() || fromState.IsTerminal() || !ok {
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_TRANSITION_STATE", fmt.Sprintf("invalid from_lifecycle_state %q for action %s", fromState, action))
	}

	actor, err := actorForAllowedRoles(principal, req.ActorRole, rule.AllowedRoles, rule.AllowAgent)
	if err != nil {
		return identity.Actor{}, "", "", err
	}
	return actor, fromState, target, nil
}

func lowRiskActionAllowsAgent(action string) bool {
	for _, st := range decision.AllowedFromStatesForLowRiskAction(action) {
		if rule, ok := decision.LookupLowRiskActionRule(action, st); ok && rule.AllowAgent {
			return true
		}
	}
	return false
}
