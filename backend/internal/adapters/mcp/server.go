package mcp

import (
	"context"

	mcpSDK "github.com/modelcontextprotocol/go-sdk/mcp"

	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

type promiseReadInput struct {
	BUID      string `json:"bu_id" jsonschema:"Business unit ID"`
	PromiseID string `json:"promise_id,omitempty" jsonschema:"Optional specific promise node ID"`
}

type goalGetSnapshotInput struct {
	BUID     string `json:"bu_id" jsonschema:"Business unit ID"`
	PlanLink string `json:"plan_link" jsonschema:"Node ID or bu://<bu_id>/nodes/<node_id> link"`
}

type specProposeInput struct {
	BUID            string                 `json:"bu_id" jsonschema:"Business unit ID"`
	TargetPromiseID string                 `json:"target_promise_id" jsonschema:"Target active promise node ID"`
	NodeType        string                 `json:"node_type,omitempty" jsonschema:"Node type (defaults to spec)"`
	InitialState    string                 `json:"initial_state" jsonschema:"Must be Proposed"`
	Title           string                 `json:"title" jsonschema:"Proposal title"`
	Summary         string                 `json:"summary" jsonschema:"Proposal summary"`
	Rules           []string               `json:"rules" jsonschema:"Explicit specification rules"`
	CornerCases     []string               `json:"corner_cases" jsonschema:"Explicit corner cases"`
	WhyRefs         []appagent.WhyRefInput `json:"why_refs" jsonschema:"Supporting Why references"`
	SpecDigest      string                 `json:"spec_digest,omitempty" jsonschema:"Optional spec digest"`
	BaseCommit      string                 `json:"base_commit,omitempty" jsonschema:"Optional base commit SHA"`
	OwnerUserID     string                 `json:"owner_user_id" jsonschema:"Owner user ID matching PAT owner"`
	IfMatch         string                 `json:"if_match" jsonschema:"Must be \"0\" for new proposal"`
	IdempotencyKey  string                 `json:"idempotency_key" jsonschema:"UUID v4 idempotency key"`
}

type goalStartInput struct {
	BUID           string `json:"bu_id" jsonschema:"Business unit ID"`
	PlanLink       string `json:"plan_link" jsonschema:"Node ID or bu://<bu_id>/nodes/<node_id> link"`
	OwnerUserID    string `json:"owner_user_id" jsonschema:"Owner user ID matching PAT owner"`
	IfMatch        string `json:"if_match" jsonschema:"Expected node version ETag"`
	IdempotencyKey string `json:"idempotency_key" jsonschema:"UUID v4 idempotency key"`
	LeaseSeconds   int    `json:"lease_seconds,omitempty" jsonschema:"Optional lease duration in seconds"`
}

type submitEvidenceInput struct {
	BUID                         string `json:"bu_id" jsonschema:"Business unit ID"`
	TaskRunID                    string `json:"taskrun_id" jsonschema:"Task run ID"`
	TargetNodeID                 string `json:"target_node_id,omitempty" jsonschema:"Optional target node ID verification"`
	OwnerUserID                  string `json:"owner_user_id" jsonschema:"Owner user ID matching PAT owner"`
	IfMatch                      string `json:"if_match" jsonschema:"Expected task run version ETag"`
	IdempotencyKey               string `json:"idempotency_key" jsonschema:"UUID v4 idempotency key"`
	CommitSHA                    string `json:"commit_sha" jsonschema:"40-char lowercase git commit SHA"`
	PRRef                        string `json:"pr_ref" jsonschema:"Pull request reference"`
	OracleSurfaceDigest          string `json:"oracle_surface_digest" jsonschema:"sha256:... digest of oracle surface"`
	ImplementationEvidenceDigest string `json:"implementation_evidence_digest,omitempty" jsonschema:"Optional evidence digest"`
	Summary                      string `json:"summary,omitempty" jsonschema:"Optional summary"`
}

type gateRequestApprovalInput struct {
	BUID                   string            `json:"bu_id" jsonschema:"Business unit ID"`
	TargetGate             string            `json:"target_gate" jsonschema:"Must be Gate3"`
	TargetAggregateType    string            `json:"target_aggregate_type" jsonschema:"decision_node or task_run"`
	TargetAggregateID      string            `json:"target_aggregate_id" jsonschema:"Target node or task run ID"`
	TargetAggregateVersion int64             `json:"target_aggregate_version" jsonschema:"Expected target aggregate version"`
	OwnerUserID            string            `json:"owner_user_id" jsonschema:"Owner user ID matching PAT owner"`
	IfMatch                string            `json:"if_match" jsonschema:"Must be \"0\""`
	IdempotencyKey         string            `json:"idempotency_key" jsonschema:"UUID v4 idempotency key"`
	Bindings               map[string]string `json:"bindings" jsonschema:"Required Gate3 bindings"`
}

type planReadSpecInput struct {
	BUID   string `json:"bu_id" jsonschema:"Business unit ID"`
	PlanID string `json:"plan_id" jsonschema:"Target Plan ID"`
}

type planReadChangesInput struct {
	BUID                string `json:"bu_id" jsonschema:"Business unit ID"`
	PlanID              string `json:"plan_id" jsonschema:"Target Plan ID"`
	BaseSnapshotVersion *int   `json:"base_snapshot_version,omitempty" jsonschema:"Optional base snapshot version to diff from"`
}

type planStartBuildInput struct {
	BUID           string `json:"bu_id" jsonschema:"Business unit ID"`
	PlanID         string `json:"plan_id" jsonschema:"Target Plan ID"`
	NodeID         string `json:"node_id,omitempty" jsonschema:"Optional node_id within delegation applied_node_ids"`
	OwnerUserID    string `json:"owner_user_id" jsonschema:"Owner user ID matching PAT owner"`
	IdempotencyKey string `json:"idempotency_key" jsonschema:"UUID v4 idempotency key"`
}

type planSubmitEvidenceInput struct {
	BUID           string `json:"bu_id" jsonschema:"Business unit ID"`
	PlanID         string `json:"plan_id" jsonschema:"Target Plan ID"`
	NodeID         string `json:"node_id" jsonschema:"Completed node_id within delegation applied_node_ids"`
	OwnerUserID    string `json:"owner_user_id" jsonschema:"Owner user ID matching PAT owner"`
	IdempotencyKey string `json:"idempotency_key" jsonschema:"UUID v4 idempotency key"`
	CommitSHA      string `json:"commit_sha" jsonschema:"40-char lowercase git commit SHA"`
	PRRef          string `json:"pr_ref" jsonschema:"Pull request reference"`
	Summary        string `json:"summary,omitempty" jsonschema:"Optional implementation summary"`
}

// NewServer creates the MCP server with the authorized personal agent tools (6 node-level + 4 plan-level).
func NewServer(agentSvc *appagent.Service) *mcpSDK.Server {
	srv := mcpSDK.NewServer(&mcpSDK.Implementation{Name: "ai-sdlc-intranet-mcp-gateway", Version: "1.0.0"}, nil)

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolPromiseRead,
		Description: "Read authorized business unit promise nodes.",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in promiseReadInput) (*mcpSDK.CallToolResult, appagent.PromiseReadResult, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.PromiseRead(ctx, p, appagent.PromiseReadCommand{
			BUID:      in.BUID,
			PromiseID: in.PromiseID,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolGoalGetSnapshot,
		Description: "Get a decision node snapshot, edges, and gate statuses.",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in goalGetSnapshotInput) (*mcpSDK.CallToolResult, appagent.NodeSnapshot, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.GoalGetSnapshot(ctx, p, appagent.GoalGetSnapshotCommand{
			BUID:     in.BUID,
			PlanLink: in.PlanLink,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolSpecPropose,
		Description: "Propose a new specification node and open a pending Gate1 review.",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in specProposeInput) (*mcpSDK.CallToolResult, appagent.SpecProposeResult, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.SpecPropose(ctx, p, appagent.SpecProposeCommand{
			BUID:            in.BUID,
			TargetPromiseID: in.TargetPromiseID,
			NodeType:        in.NodeType,
			InitialState:    in.InitialState,
			Title:           in.Title,
			Summary:         in.Summary,
			Rules:           in.Rules,
			CornerCases:     in.CornerCases,
			WhyRefs:         in.WhyRefs,
			SpecDigest:      in.SpecDigest,
			BaseCommit:      in.BaseCommit,
			OwnerUserID:     in.OwnerUserID,
			IfMatch:         in.IfMatch,
			IdempotencyKey:  in.IdempotencyKey,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolGoalStart,
		Description: "Start a task run for an active node with valid Gate2 approval.",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in goalStartInput) (*mcpSDK.CallToolResult, appagent.TaskRunPayloadV1, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.GoalStart(ctx, p, appagent.GoalStartCommand{
			BUID:           in.BUID,
			PlanLink:       in.PlanLink,
			OwnerUserID:    in.OwnerUserID,
			IfMatch:        in.IfMatch,
			IdempotencyKey: in.IdempotencyKey,
			LeaseSeconds:   in.LeaseSeconds,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolTaskRunSubmitEvidence,
		Description: "Submit implementation evidence for an active task run with active TCA.",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in submitEvidenceInput) (*mcpSDK.CallToolResult, appagent.SubmitEvidenceResult, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.TaskRunSubmitEvidence(ctx, p, appagent.SubmitEvidenceCommand{
			BUID:                         in.BUID,
			TaskRunID:                    in.TaskRunID,
			TargetNodeID:                 in.TargetNodeID,
			OwnerUserID:                  in.OwnerUserID,
			IfMatch:                      in.IfMatch,
			IdempotencyKey:               in.IdempotencyKey,
			CommitSHA:                    in.CommitSHA,
			PRRef:                        in.PRRef,
			OracleSurfaceDigest:          in.OracleSurfaceDigest,
			ImplementationEvidenceDigest: in.ImplementationEvidenceDigest,
			Summary:                      in.Summary,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolGateRequestApproval,
		Description: "Open a pending Gate3 approval request (never approves gates).",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in gateRequestApprovalInput) (*mcpSDK.CallToolResult, appagent.GateSnapshot, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.GateRequestApproval(ctx, p, appagent.GateRequestApprovalCommand{
			BUID:                   in.BUID,
			TargetGate:             in.TargetGate,
			TargetAggregateType:    in.TargetAggregateType,
			TargetAggregateID:      in.TargetAggregateID,
			TargetAggregateVersion: in.TargetAggregateVersion,
			OwnerUserID:            in.OwnerUserID,
			IfMatch:                in.IfMatch,
			IdempotencyKey:         in.IdempotencyKey,
			Bindings:               in.Bindings,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolPlanReadSpec,
		Description: "Read frozen Plan specification snapshot and decision nodes for an authorized delegation.",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in planReadSpecInput) (*mcpSDK.CallToolResult, appagent.PlanReadSpecResult, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.PlanReadSpec(ctx, p, appagent.PlanReadSpecCommand{
			BUID:   in.BUID,
			PlanID: in.PlanID,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolPlanReadChanges,
		Description: "Diff current frozen Plan specification snapshot against a base snapshot version.",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in planReadChangesInput) (*mcpSDK.CallToolResult, appagent.PlanReadChangesResult, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.PlanReadChanges(ctx, p, appagent.PlanReadChangesCommand{
			BUID:                in.BUID,
			PlanID:              in.PlanID,
			BaseSnapshotVersion: in.BaseSnapshotVersion,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolPlanStartBuild,
		Description: "Start build on an authorized Plan delegation (delegated -> building, idempotent).",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in planStartBuildInput) (*mcpSDK.CallToolResult, appagent.PlanStartBuildResult, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.PlanStartBuild(ctx, p, appagent.PlanStartBuildCommand{
			BUID:           in.BUID,
			PlanID:         in.PlanID,
			NodeID:         in.NodeID,
			OwnerUserID:    in.OwnerUserID,
			IdempotencyKey: in.IdempotencyKey,
		})
		return nil, out, err
	})

	mcpSDK.AddTool(srv, &mcpSDK.Tool{
		Name:        agent.ToolPlanSubmitEvidence,
		Description: "Submit implementation evidence for an applied node in an authorized Plan delegation.",
	}, func(ctx context.Context, _ *mcpSDK.CallToolRequest, in planSubmitEvidenceInput) (*mcpSDK.CallToolResult, appagent.PlanSubmitEvidenceResult, error) {
		p, _ := PrincipalFromContext(ctx)
		out, err := agentSvc.PlanSubmitEvidence(ctx, p, appagent.PlanSubmitEvidenceCommand{
			BUID:           in.BUID,
			PlanID:         in.PlanID,
			NodeID:         in.NodeID,
			OwnerUserID:    in.OwnerUserID,
			IdempotencyKey: in.IdempotencyKey,
			CommitSHA:      in.CommitSHA,
			PRRef:          in.PRRef,
			Summary:        in.Summary,
		})
		return nil, out, err
	})

	return srv
}

type ctxKey int

const principalCtxKey ctxKey = iota

// WithPrincipal stores an authenticated MCP agent Principal in ctx.
func WithPrincipal(ctx context.Context, p identity.Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey, p)
}

// PrincipalFromContext retrieves the authenticated MCP agent Principal from ctx.
func PrincipalFromContext(ctx context.Context) (identity.Principal, bool) {
	p, ok := ctx.Value(principalCtxKey).(identity.Principal)
	return p, ok
}
