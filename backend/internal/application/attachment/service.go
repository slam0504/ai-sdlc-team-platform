package attachment

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	domainatt "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/attachment"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/attachmentstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// NodeReader resolves DecisionNode and BusinessUnit visibility metadata for ACL enforcement.
type NodeReader interface {
	GetNode(ctx context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error)
	GetBusinessUnit(ctx context.Context, buID string) (auditstore.BusinessUnitView, error)
}

// RegisterCommand defines inputs to register an attachment digest on a DecisionNode.
type RegisterCommand struct {
	FileName     string
	DocRevision  string
	SHA256Digest string
	MimeType     string
	SizeBytes    int64
}

// Service implements DecisionNode attachment registry use cases with strict BU, RBAC, and Group ACL enforcement.
type Service struct {
	store attachmentstore.Store
	nodes NodeReader
	idGen idgen.Generator
	now   func() time.Time
}

// NewService constructs an attachment Service.
func NewService(store attachmentstore.Store, nodes NodeReader, idGen idgen.Generator) *Service {
	return &Service{
		store: store,
		nodes: nodes,
		idGen: idGen,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// ListNodeAttachments returns attachment registrations for an authorized DecisionNode in newest-first order.
func (s *Service) ListNodeAttachments(ctx context.Context, principal identity.Principal, buID, rawNodeID string) ([]domainatt.Attachment, error) {
	if err := checkReadPrincipal(principal); err != nil {
		return nil, err
	}
	nodeID, _, err := s.resolveAuthorizedNodeVisibility(ctx, principal, buID, rawNodeID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.ListByNode(ctx, buID, nodeID, normalizeGroups(principal.Groups))
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []domainatt.Attachment{}, nil
	}
	return items, nil
}

// RegisterAttachment validates permissions, node Group ACL, and attachment invariants, then persists the registration.
func (s *Service) RegisterAttachment(ctx context.Context, principal identity.Principal, buID, rawNodeID string, cmd RegisterCommand) (domainatt.Attachment, error) {
	uploaderRole, err := resolveWriteRole(principal)
	if err != nil {
		return domainatt.Attachment{}, err
	}
	nodeID, effVis, err := s.resolveAuthorizedNodeVisibility(ctx, principal, buID, rawNodeID)
	if err != nil {
		return domainatt.Attachment{}, err
	}
	if s.idGen == nil {
		return domainatt.Attachment{}, errorsx.New(errorsx.CodeInternal, "attachment id generator is not configured")
	}

	att, err := domainatt.NewAttachment(domainatt.NewAttachmentParams{
		AttachmentID:    s.idGen.New(),
		BUID:            buID,
		NodeID:          nodeID,
		VisibilityGroup: effVis,
		FileName:        cmd.FileName,
		DocRevision:     cmd.DocRevision,
		SHA256Digest:    cmd.SHA256Digest,
		MimeType:        cmd.MimeType,
		SizeBytes:       cmd.SizeBytes,
		UploadedBy:      principal.UserID,
		UploaderRole:    uploaderRole,
		CreatedAt:       s.now().UTC(),
	})
	if err != nil {
		return domainatt.Attachment{}, err
	}
	if err := s.store.Create(ctx, att); err != nil {
		return domainatt.Attachment{}, err
	}
	return att, nil
}

func (s *Service) resolveAuthorizedNodeVisibility(ctx context.Context, principal identity.Principal, buID, rawNodeID string) (decision.NodeID, string, error) {
	if err := decision.ValidateBUID(buID); err != nil {
		return "", "", errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	nodeID, err := decision.ParseNodeID(strings.TrimSpace(rawNodeID))
	if err != nil {
		return "", "", errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !principal.CanAccessBU(buID) {
		return "", "", errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
	}
	if s.nodes == nil {
		return "", "", errorsx.New(errorsx.CodeInternal, "attachment node reader is not configured")
	}

	node, err := s.nodes.GetNode(ctx, buID, nodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return "", "", errorsx.New(errorsx.CodeNotFound, "decision node not found")
		}
		return "", "", err
	}

	effVis := strings.TrimSpace(node.VisibilityGroup)
	if effVis == "" {
		bu, err := s.nodes.GetBusinessUnit(ctx, buID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return "", "", errorsx.New(errorsx.CodeNotFound, "business unit not found")
			}
			return "", "", err
		}
		effVis = strings.TrimSpace(bu.VisibilityGroup)
	}
	if effVis == "" || !slices.Contains(principal.Groups, effVis) {
		return "", "", errorsx.New(errorsx.CodeForbidden, "node visibility_group is outside caller groups")
	}
	return nodeID, effVis, nil
}

func checkReadPrincipal(p identity.Principal) error {
	if p.IsAgent {
		return errorsx.New(errorsx.CodeForbidden, "agent principals cannot access node attachments")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin cannot access business node attachments")
	}
	if p.HasRole(identity.RoleSeller) ||
		p.HasRole(identity.RoleBuilder) ||
		p.HasRole(identity.RoleOperations) ||
		p.HasRole(identity.RoleBUOwner) ||
		p.HasRole(identity.RoleAuditor) {
		return nil
	}
	return errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read node attachments")
}

func resolveWriteRole(p identity.Principal) (identity.Role, error) {
	if p.IsAgent {
		return "", errorsx.New(errorsx.CodeForbidden, "agent principals cannot register node attachments")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return "", errorsx.New(errorsx.CodeForbidden, "platform_admin cannot register node attachments")
	}
	if p.HasRole(identity.RoleAuditor) || p.OwnerHasRole(identity.RoleAuditor) {
		return "", errorsx.New(errorsx.CodeForbidden, "auditor is read-only and cannot register node attachments")
	}
	for _, r := range p.Roles {
		if domainatt.IsBusinessWriteRole(r) {
			return r, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "principal is not authorized to register node attachments")
}

func normalizeGroups(groups []string) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		if g != "" && strings.TrimSpace(g) == g && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}
