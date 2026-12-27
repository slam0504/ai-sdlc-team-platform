package discussion

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	domaindiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/discussionstore"
)

// NodeReader resolves DecisionNode and BusinessUnit visibility metadata for ACL enforcement.
type NodeReader interface {
	GetNode(ctx context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error)
	GetBusinessUnit(ctx context.Context, buID string) (auditstore.BusinessUnitView, error)
}

// Service implements DecisionNode discussion use cases with strict BU and Group ACL enforcement.
type Service struct {
	store discussionstore.Store
	nodes NodeReader
	idGen idgen.Generator
	now   func() time.Time
}

// NewService constructs a discussion Service.
func NewService(store discussionstore.Store, nodes NodeReader, idGen idgen.Generator) *Service {
	return &Service{
		store: store,
		nodes: nodes,
		idGen: idGen,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// CheckNodeAccess verifies BU membership, node existence, and Group ACL for the target node.
func (s *Service) CheckNodeAccess(ctx context.Context, principal identity.Principal, buID, rawNodeID string) error {
	if err := checkReadPrincipal(principal); err != nil {
		return err
	}
	_, _, err := s.resolveAuthorizedNodeVisibility(ctx, principal, buID, rawNodeID)
	return err
}

// ListNodeComments returns discussion comments for a DecisionNode in chronological order.
func (s *Service) ListNodeComments(ctx context.Context, principal identity.Principal, buID, rawNodeID string) ([]domaindiscussion.Comment, error) {
	if err := checkReadPrincipal(principal); err != nil {
		return nil, err
	}
	nodeID, _, err := s.resolveAuthorizedNodeVisibility(ctx, principal, buID, rawNodeID)
	if err != nil {
		return nil, err
	}
	comments, err := s.store.ListByNode(ctx, buID, nodeID, normalizeGroups(principal.Groups))
	if err != nil {
		return nil, err
	}
	if comments == nil {
		return []domaindiscussion.Comment{}, nil
	}
	return comments, nil
}

// PostNodeComment validates node existence, Group ACL, and domain invariants, then persists a new Comment.
func (s *Service) PostNodeComment(ctx context.Context, principal identity.Principal, buID, rawNodeID, body string) (domaindiscussion.Comment, error) {
	authorRole, err := resolveWriteRole(principal)
	if err != nil {
		return domaindiscussion.Comment{}, err
	}
	nodeID, effVis, err := s.resolveAuthorizedNodeVisibility(ctx, principal, buID, rawNodeID)
	if err != nil {
		return domaindiscussion.Comment{}, err
	}
	if s.idGen == nil {
		return domaindiscussion.Comment{}, errorsx.New(errorsx.CodeInternal, "discussion id generator is not configured")
	}

	comment, err := domaindiscussion.NewComment(domaindiscussion.NewCommentParams{
		CommentID:       s.idGen.New(),
		BUID:            buID,
		NodeID:          nodeID,
		VisibilityGroup: effVis,
		AuthorUserID:    principal.UserID,
		AuthorRole:      authorRole,
		Body:            body,
		CreatedAt:       s.now().UTC(),
	})
	if err != nil {
		return domaindiscussion.Comment{}, err
	}
	if err := s.store.Create(ctx, comment); err != nil {
		return domaindiscussion.Comment{}, err
	}
	return comment, nil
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
		return "", "", errorsx.New(errorsx.CodeInternal, "discussion node reader is not configured")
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
		return errorsx.New(errorsx.CodeForbidden, "agent principals cannot access node discussions")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin cannot access business node discussions")
	}
	if p.HasRole(identity.RoleSeller) ||
		p.HasRole(identity.RoleBuilder) ||
		p.HasRole(identity.RoleOperations) ||
		p.HasRole(identity.RoleBUOwner) ||
		p.HasRole(identity.RoleAuditor) {
		return nil
	}
	return errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read node discussions")
}

func resolveWriteRole(p identity.Principal) (identity.Role, error) {
	if p.IsAgent {
		return "", errorsx.New(errorsx.CodeForbidden, "agent principals cannot post node discussions")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return "", errorsx.New(errorsx.CodeForbidden, "platform_admin cannot post node discussions")
	}
	if p.HasRole(identity.RoleAuditor) || p.OwnerHasRole(identity.RoleAuditor) {
		return "", errorsx.New(errorsx.CodeForbidden, "auditor is read-only and cannot post node discussions")
	}
	for _, r := range p.Roles {
		if domaindiscussion.IsBusinessWriteRole(r) {
			return r, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "principal is not authorized to post node discussions")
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
