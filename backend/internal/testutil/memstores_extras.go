package testutil

import (
	"context"
	"slices"
	"sync"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
)

// MemDirectoryStore is a thread-safe in-memory directory.Store.
type MemDirectoryStore struct {
	mu    sync.Mutex
	users map[string]identity.DirectoryUser
}

var _ directory.Store = (*MemDirectoryStore)(nil)

// NewMemDirectoryStore constructs a thread-safe in-memory directory.Store.
func NewMemDirectoryStore(users ...identity.DirectoryUser) *MemDirectoryStore {
	m := &MemDirectoryStore{users: make(map[string]identity.DirectoryUser, len(users))}
	for _, u := range users {
		m.users[u.UserID] = cloneDirectoryUser(u)
	}
	return m
}

func (s *MemDirectoryStore) Snapshot() func() {
	s.mu.Lock()
	orig := make(map[string]identity.DirectoryUser, len(s.users))
	for k, v := range s.users {
		orig[k] = cloneDirectoryUser(v)
	}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.users = make(map[string]identity.DirectoryUser, len(orig))
		for k, v := range orig {
			s.users[k] = cloneDirectoryUser(v)
		}
		s.mu.Unlock()
	}
}

func (s *MemDirectoryStore) LookupByEmail(_ context.Context, email string) (identity.DirectoryUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if u.Email == email {
			return cloneDirectoryUser(u), nil
		}
	}
	return identity.DirectoryUser{}, directory.ErrUserNotFound
}

func (s *MemDirectoryStore) LookupByUserID(_ context.Context, userID string) (identity.DirectoryUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[userID]
	if !ok {
		return identity.DirectoryUser{}, directory.ErrUserNotFound
	}
	return cloneDirectoryUser(u), nil
}

func (s *MemDirectoryStore) ListUsers(context.Context) ([]identity.DirectoryUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]identity.DirectoryUser, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, cloneDirectoryUser(u))
	}
	return out, nil
}

func (s *MemDirectoryStore) UpsertUser(_ context.Context, user identity.DirectoryUser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users[user.UserID] = cloneDirectoryUser(user)
	return nil
}

func (s *MemDirectoryStore) SetDisabled(_ context.Context, userID string, disabled bool) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[userID]
	if !ok {
		return 0, directory.ErrUserNotFound
	}
	u.Disabled = disabled
	u.RevocationEpoch++
	s.users[userID] = u
	return u.RevocationEpoch, nil
}

func (s *MemDirectoryStore) IsRevoked(_ context.Context, userID string, tokenEpoch int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[userID]
	if !ok {
		return true, nil
	}
	return u.Disabled || tokenEpoch < u.RevocationEpoch, nil
}

func cloneDirectoryUser(u identity.DirectoryUser) identity.DirectoryUser {
	u.Roles = slices.Clone(u.Roles)
	u.BUIDs = slices.Clone(u.BUIDs)
	u.Groups = slices.Clone(u.Groups)
	return u
}

// MemProfileStore is a thread-safe in-memory ports/agentbridge.ProfileStore.
type MemProfileStore struct {
	mu       sync.Mutex
	profiles map[string]agent.Profile
}

var _ portsagent.ProfileStore = (*MemProfileStore)(nil)

// NewMemProfileStore constructs a thread-safe in-memory ProfileStore.
func NewMemProfileStore() *MemProfileStore {
	return &MemProfileStore{profiles: make(map[string]agent.Profile)}
}

func (s *MemProfileStore) Get(_ context.Context, userID string) (agent.Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.profiles[userID]
	if !ok {
		return agent.Profile{}, portsagent.ErrNotFound
	}
	return p, nil
}

func (s *MemProfileStore) Upsert(_ context.Context, p agent.Profile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profiles[p.UserID] = p
	return nil
}

// NoopKnowledgeIndex is a no-op auditstore.KnowledgeIndex for tests.
type NoopKnowledgeIndex struct{}

var _ auditstore.KnowledgeIndex = NoopKnowledgeIndex{}

func (NoopKnowledgeIndex) SearchPermitted(context.Context, collab.ACLScope, string, int) ([]collab.KnowledgeChunk, error) {
	return nil, nil
}
