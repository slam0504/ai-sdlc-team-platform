package decision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// NodeRevision represents one snapshot revision of a DecisionNode reconstructed from EventStore history.
type NodeRevision struct {
	Version     int64
	EventType   string
	ActorUserID string
	ActorRole   string
	OccurredAt  time.Time
	Title       string
	Summary     string
	Rules       []string
	CornerCases []string
}

type revisionEventPayload struct {
	Title       string   `json:"Title"`
	Summary     string   `json:"Summary"`
	Rules       []string `json:"Rules"`
	CornerCases []string `json:"CornerCases"`
}

// ListNodeRevisions returns chronological content revisions (DecisionNodeProposed / DecisionNodeRevised)
// after enforcing BU membership and node visibility_group ACL.
func (s *Service) ListNodeRevisions(ctx context.Context, principal identity.Principal, buID string, nodeID domain.NodeID) ([]NodeRevision, error) {
	if err := domain.ValidateBUID(buID); err != nil {
		return nil, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	parsedID, err := domain.ParseNodeID(string(nodeID))
	if err != nil {
		return nil, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !principal.CanAccessBU(buID) {
		return nil, errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
	}

	bu, err := s.repo.GetBusinessUnit(ctx, buID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return nil, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return nil, err
	}
	node, err := s.repo.GetNode(ctx, buID, parsedID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return nil, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
		}
		return nil, err
	}

	effGroup := strings.TrimSpace(node.VisibilityGroup)
	if effGroup == "" {
		effGroup = strings.TrimSpace(bu.VisibilityGroup)
	}
	if effGroup == "" || !slices.Contains(principal.Groups, effGroup) {
		return nil, errorsx.New(errorsx.CodeForbidden, "access denied by visibility group ACL")
	}

	events, err := s.events.ListAggregateEvents(ctx, domain.AggregateTypeDecisionNode, string(parsedID))
	if err != nil {
		return nil, err
	}

	revisions := make([]NodeRevision, 0, len(events))
	for _, ev := range events {
		if ev.BUID != buID {
			continue
		}
		if ev.EventType != "DecisionNodeProposed" && ev.EventType != "DecisionNodeRevised" {
			continue
		}
		var payload revisionEventPayload
		if len(ev.Payload) > 0 {
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				return nil, fmt.Errorf("unmarshal revision payload seq=%d: %w", ev.EventSeq, err)
			}
		}
		rules := payload.Rules
		if rules == nil {
			rules = []string{}
		}
		cornerCases := payload.CornerCases
		if cornerCases == nil {
			cornerCases = []string{}
		}
		revisions = append(revisions, NodeRevision{
			Version:     ev.AggregateVersion,
			EventType:   ev.EventType,
			ActorUserID: ev.Actor.UserID,
			ActorRole:   string(ev.Actor.Role),
			OccurredAt:  ev.OccurredAt.UTC(),
			Title:       payload.Title,
			Summary:     payload.Summary,
			Rules:       rules,
			CornerCases: cornerCases,
		})
	}
	return revisions, nil
}
