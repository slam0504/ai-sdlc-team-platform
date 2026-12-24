package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type gateDriftProblemDetails struct {
	ProblemDetails
	GateState string `json:"gate_state,omitempty"`
}

type openGateRequest struct {
	GateID                 string          `json:"gate_id"`
	TargetAggregateType    string          `json:"target_aggregate_type"`
	TargetAggregateID      string          `json:"target_aggregate_id"`
	TargetAggregateVersion int64           `json:"target_aggregate_version"`
	Bindings               json.RawMessage `json:"bindings"`
}

func decodeBindingEntries(raw json.RawMessage) ([]gate.BindingEntry, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, errorsx.Wrap(errorsx.CodeInvalidArgument, "bindings must be a JSON object", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errorsx.New(errorsx.CodeInvalidArgument, "bindings must contain a single JSON object")
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	entries := make([]gate.BindingEntry, 0, len(keys))
	for _, k := range keys {
		if strings.TrimSpace(k) != k {
			return nil, ddd.NewRuleViolation("INVALID_BINDING_KEY", fmt.Sprintf("binding key %q must not have leading or trailing whitespace", k))
		}
		switch v := obj[k].(type) {
		case string:
			entries = append(entries, gate.BindingEntry{
				Key:         k,
				Kind:        gate.BindingKindString,
				StringValue: v,
			})
		case json.Number:
			n, err := v.Int64()
			if err != nil {
				return nil, errorsx.New(errorsx.CodeInvalidArgument, fmt.Sprintf("binding %q numeric value must be an integer", k))
			}
			entries = append(entries, gate.BindingEntry{
				Key:      k,
				Kind:     gate.BindingKindInt,
				IntValue: int(n),
			})
		default:
			return nil, errorsx.New(errorsx.CodeInvalidArgument, fmt.Sprintf("binding %q must be a string or integer", k))
		}
	}
	return entries, nil
}

type decideGateRequest struct {
	Decision     string `json:"decision"`
	ApproverRole string `json:"approver_role"`
	MFAVerified  bool   `json:"mfa_verified"`
	Note         string `json:"note"`
}

type approvalRecordDTO struct {
	ApproverUserID string    `json:"approver_user_id"`
	ApproverRole   string    `json:"approver_role"`
	Decision       string    `json:"decision"`
	MFAVerified    bool      `json:"mfa_verified"`
	Note           string    `json:"note,omitempty"`
	DecidedAt      time.Time `json:"decided_at"`
}

type gateDecisionResponse struct {
	GateDecisionID         string              `json:"gate_decision_id"`
	BUID                   string              `json:"bu_id"`
	GateID                 string              `json:"gate_id"`
	State                  string              `json:"state"`
	TargetAggregateType    string              `json:"target_aggregate_type"`
	TargetAggregateID      string              `json:"target_aggregate_id"`
	TargetAggregateVersion int64               `json:"target_aggregate_version"`
	AuthorUserID           string              `json:"author_user_id"`
	ForbidAuthorApproval   bool                `json:"forbid_author_approval"`
	MinApprovers           int                 `json:"min_approvers"`
	RequiredRoles          []string            `json:"required_roles"`
	MandatoryRoles         []string            `json:"mandatory_roles,omitempty"`
	Approvals              []approvalRecordDTO `json:"approvals"`
	Bindings               map[string]any      `json:"bindings,omitempty"`
	ExpiresAt              time.Time           `json:"expires_at"`
	AggregateVersion       int64               `json:"aggregate_version"`
	CreatedAt              time.Time           `json:"created_at"`
	UpdatedAt              time.Time           `json:"updated_at"`
}

func toGateResponse(v auditstore.GateDecisionView) gateDecisionResponse {
	reqRoles := make([]string, 0, len(v.RequiredRoles))
	for _, r := range v.RequiredRoles {
		reqRoles = append(reqRoles, string(r))
	}
	mandRoles := make([]string, 0, len(v.MandatoryRoles))
	for _, r := range v.MandatoryRoles {
		mandRoles = append(mandRoles, string(r))
	}
	approvals := make([]approvalRecordDTO, 0, len(v.Approvals))
	for _, a := range v.Approvals {
		approvals = append(approvals, approvalRecordDTO{
			ApproverUserID: a.ApproverUserID,
			ApproverRole:   string(a.ApproverRole),
			Decision:       string(a.Decision),
			MFAVerified:    a.MFAVerified,
			Note:           a.Note,
			DecidedAt:      a.DecidedAt,
		})
	}
	return gateDecisionResponse{
		GateDecisionID:         string(v.GateDecisionID),
		BUID:                   v.BUID,
		GateID:                 string(v.GateID),
		State:                  string(v.State),
		TargetAggregateType:    v.TargetAggregateType,
		TargetAggregateID:      v.TargetAggregateID,
		TargetAggregateVersion: v.TargetAggregateVersion,
		AuthorUserID:           v.AuthorUserID,
		ForbidAuthorApproval:   v.ForbidAuthorApproval,
		MinApprovers:           v.MinApprovers,
		RequiredRoles:          reqRoles,
		MandatoryRoles:         mandRoles,
		Approvals:              approvals,
		Bindings:               v.Bindings,
		ExpiresAt:              v.ExpiresAt,
		AggregateVersion:       v.AggregateVersion,
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
	}
}
