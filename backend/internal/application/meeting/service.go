package meeting

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	appcollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/collab"
	appdiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/discussion"
	domaincollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	domaindiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainmeeting "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/meeting"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/meetingstore"
)

const (
	defaultChatHistoryLimit = 50
	presenceTTL             = 15 * time.Second
)

// CollabAsker abstracts the collaborative AI gateway Ask operation.
type CollabAsker interface {
	Ask(ctx context.Context, cmd appcollab.AskCommand) (domaincollab.Answer, error)
}

// PostChatResult combines the persisted shared meeting message with the underlying AI citations/ACL scope.
type PostChatResult struct {
	Message      domainmeeting.ChatMessage
	CollabAnswer domaincollab.Answer
}

// Service implements meeting co-view use cases (shared BU Quick Chat and real-time node presence).
type Service struct {
	store     meetingstore.Store
	collabSvc CollabAsker
	nodes     appdiscussion.NodeReader
	idGen     idgen.Generator
	now       func() time.Time
}

// NewService constructs a meeting co-view Service.
func NewService(store meetingstore.Store, collabSvc CollabAsker, nodes appdiscussion.NodeReader, idGen idgen.Generator) *Service {
	if idGen == nil {
		idGen = idgen.UUIDv4()
	}
	return &Service{
		store:     store,
		collabSvc: collabSvc,
		nodes:     nodes,
		idGen:     idGen,
		now:       func() time.Time { return time.Now().UTC() },
	}
}

// ListChatMessages returns shared BU meeting chat history visible to principal's groups (up to 50 latest).
func (s *Service) ListChatMessages(ctx context.Context, principal identity.Principal, buID string) ([]domainmeeting.ChatMessage, error) {
	if err := checkReadPrincipal(principal); err != nil {
		return nil, err
	}
	if err := decision.ValidateBUID(buID); err != nil {
		return nil, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !principal.CanAccessBU(buID) {
		return nil, errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
	}
	groups := normalizeGroups(principal.Groups)
	if len(groups) == 0 {
		return nil, errorsx.New(errorsx.CodeForbidden, "principal has no visibility groups")
	}
	if s.nodes != nil {
		if _, err := s.nodes.GetBusinessUnit(ctx, buID); err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return nil, errorsx.New(errorsx.CodeNotFound, "business unit not found")
			}
			return nil, err
		}
	}
	msgs, err := s.store.ListChatMessages(ctx, buID, groups, defaultChatHistoryLimit)
	if err != nil {
		return nil, err
	}
	if msgs == nil {
		return []domainmeeting.ChatMessage{}, nil
	}
	return msgs, nil
}

// PostChatMessage invokes Collab AI within BU ACL scope and persists the Q&A into shared BU meeting chat.
func (s *Service) PostChatMessage(ctx context.Context, principal identity.Principal, buID, question string) (PostChatResult, error) {
	authorRole, err := resolveWriteRole(principal)
	if err != nil {
		return PostChatResult{}, err
	}
	if err := decision.ValidateBUID(buID); err != nil {
		return PostChatResult{}, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !principal.CanAccessBU(buID) {
		return PostChatResult{}, errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
	}
	if s.nodes == nil {
		return PostChatResult{}, errorsx.New(errorsx.CodeInternal, "meeting node reader is not configured")
	}
	bu, err := s.nodes.GetBusinessUnit(ctx, buID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return PostChatResult{}, errorsx.New(errorsx.CodeNotFound, "business unit not found")
		}
		return PostChatResult{}, err
	}
	visGroup := strings.TrimSpace(bu.VisibilityGroup)
	if visGroup == "" || !slices.Contains(principal.Groups, visGroup) {
		return PostChatResult{}, errorsx.New(errorsx.CodeForbidden, "business unit visibility_group is outside caller groups")
	}
	if s.collabSvc == nil {
		return PostChatResult{}, errorsx.New(errorsx.CodeInternal, "collab service is not configured")
	}

	// Strictly scope shared meeting AI retrieval to the target BU and its shared visibility group
	// so restricted caller groups (e.g. grp-exec) are never leaked into shared BU chat history.
	scopedPrincipal := principal
	scopedPrincipal.BUIDs = []string{buID}
	scopedPrincipal.Groups = []string{visGroup}

	ans, err := s.collabSvc.Ask(ctx, appcollab.AskCommand{
		Principal:      scopedPrincipal,
		Question:       question,
		RequestedBUIDs: []string{buID},
	})
	if err != nil {
		return PostChatResult{}, err
	}

	msg, err := domainmeeting.NewChatMessage(domainmeeting.NewChatMessageParams{
		MessageID:         s.idGen.New(),
		BUID:              buID,
		VisibilityGroup:   visGroup,
		AuthorUserID:      principal.UserID,
		AuthorDisplayName: principal.DisplayName,
		AuthorRole:        authorRole,
		Question:          question,
		Answer:            ans.Answer,
		Provider:          ans.Provider,
		CreatedAt:         s.now(),
	})
	if err != nil {
		return PostChatResult{}, err
	}
	if err := s.store.CreateChatMessage(ctx, msg); err != nil {
		return PostChatResult{}, err
	}
	return PostChatResult{Message: msg, CollabAnswer: ans}, nil
}

// ListNodePresence returns active presence entries (within 15s TTL) for an authorized DecisionNode.
func (s *Service) ListNodePresence(ctx context.Context, principal identity.Principal, buID, rawNodeID string) ([]domainmeeting.NodePresence, error) {
	if err := checkReadPrincipal(principal); err != nil {
		return nil, err
	}
	nodeID, err := s.resolveAuthorizedNode(ctx, principal, buID, rawNodeID)
	if err != nil {
		return nil, err
	}
	since := s.now().Add(-presenceTTL)
	items, err := s.store.ListActivePresence(ctx, buID, nodeID, since)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []domainmeeting.NodePresence{}, nil
	}
	return items, nil
}

// UpsertNodePresence updates caller's presence mode (viewing/editing) on an authorized DecisionNode.
func (s *Service) UpsertNodePresence(ctx context.Context, principal identity.Principal, buID, rawNodeID, rawMode string) ([]domainmeeting.NodePresence, error) {
	mode, err := domainmeeting.ParsePresenceMode(rawMode)
	if err != nil {
		return nil, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if isReadOnlyPrincipal(principal) {
		return nil, errorsx.New(errorsx.CodeForbidden, "read-only principal cannot update node presence")
	}
	role, err := resolveWriteRole(principal)
	if err != nil {
		return nil, err
	}
	nodeID, err := s.resolveAuthorizedNode(ctx, principal, buID, rawNodeID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	p, err := domainmeeting.NewNodePresence(domainmeeting.NewNodePresenceParams{
		BUID:        buID,
		NodeID:      nodeID,
		UserID:      principal.UserID,
		DisplayName: principal.DisplayName,
		Role:        role,
		Mode:        mode,
		UpdatedAt:   now,
	})
	if err != nil {
		return nil, err
	}
	if err := s.store.UpsertPresence(ctx, p); err != nil {
		return nil, err
	}
	items, err := s.store.ListActivePresence(ctx, buID, nodeID, now.Add(-presenceTTL))
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []domainmeeting.NodePresence{}, nil
	}
	return items, nil
}

// DeleteNodePresence removes caller's presence entry when closing the node drawer.
func (s *Service) DeleteNodePresence(ctx context.Context, principal identity.Principal, buID, rawNodeID string) error {
	if _, err := resolveWriteRole(principal); err != nil {
		return err
	}
	nodeID, err := s.resolveAuthorizedNode(ctx, principal, buID, rawNodeID)
	if err != nil {
		return err
	}
	return s.store.DeletePresence(ctx, buID, nodeID, principal.UserID)
}

func (s *Service) resolveAuthorizedNode(ctx context.Context, principal identity.Principal, buID, rawNodeID string) (decision.NodeID, error) {
	if err := decision.ValidateBUID(buID); err != nil {
		return "", errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	nodeID, err := decision.ParseNodeID(strings.TrimSpace(rawNodeID))
	if err != nil {
		return "", errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !principal.CanAccessBU(buID) {
		return "", errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
	}
	if s.nodes == nil {
		return "", errorsx.New(errorsx.CodeInternal, "meeting node reader is not configured")
	}
	node, err := s.nodes.GetNode(ctx, buID, nodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return "", errorsx.New(errorsx.CodeNotFound, "decision node not found")
		}
		return "", err
	}
	effVis := strings.TrimSpace(node.VisibilityGroup)
	if effVis == "" {
		bu, err := s.nodes.GetBusinessUnit(ctx, buID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return "", errorsx.New(errorsx.CodeNotFound, "business unit not found")
			}
			return "", err
		}
		effVis = strings.TrimSpace(bu.VisibilityGroup)
	}
	if effVis == "" || !slices.Contains(principal.Groups, effVis) {
		return "", errorsx.New(errorsx.CodeForbidden, "node visibility_group is outside caller groups")
	}
	return nodeID, nil
}

func isReadOnlyPrincipal(p identity.Principal) bool {
	return p.IsAgent ||
		p.HasRole(identity.RoleAuditor) ||
		p.OwnerHasRole(identity.RoleAuditor) ||
		p.HasRole(identity.RolePlatformAdmin) ||
		p.OwnerHasRole(identity.RolePlatformAdmin)
}

func checkReadPrincipal(p identity.Principal) error {
	if p.IsAgent {
		return errorsx.New(errorsx.CodeForbidden, "agent principals cannot access meeting collaboration")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin cannot access business meeting collaboration")
	}
	if p.HasRole(identity.RoleSeller) ||
		p.HasRole(identity.RoleBuilder) ||
		p.HasRole(identity.RoleOperations) ||
		p.HasRole(identity.RoleBUOwner) ||
		p.HasRole(identity.RoleAuditor) {
		return nil
	}
	return errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read meeting collaboration")
}

func resolveWriteRole(p identity.Principal) (identity.Role, error) {
	if p.IsAgent {
		return "", errorsx.New(errorsx.CodeForbidden, "agent principals cannot write meeting collaboration")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return "", errorsx.New(errorsx.CodeForbidden, "platform_admin cannot write meeting collaboration")
	}
	if p.HasRole(identity.RoleAuditor) || p.OwnerHasRole(identity.RoleAuditor) {
		return "", errorsx.New(errorsx.CodeForbidden, "auditor is read-only and cannot write meeting collaboration")
	}
	for _, r := range p.Roles {
		if domaindiscussion.IsBusinessWriteRole(r) {
			return r, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "principal is not authorized to write meeting collaboration")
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
