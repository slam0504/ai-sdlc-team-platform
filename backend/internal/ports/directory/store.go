package directory

import (
	"context"
	"errors"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// ErrUserNotFound indicates an email or user_id is not registered in the directory.
var ErrUserNotFound = errors.New("directory: user not found")

// Store is the swappable employee directory and group/BU ACL port.
// Stage 1 implements this with seed/mock_directory.yaml + PostgreSQL;
// enterprise AD/LDAP/Google Workspace Groups can swap in without touching use cases.
type Store interface {
	LookupByEmail(ctx context.Context, email string) (identity.DirectoryUser, error)
	LookupByUserID(ctx context.Context, userID string) (identity.DirectoryUser, error)
	ListUsers(ctx context.Context) ([]identity.DirectoryUser, error)
	UpsertUser(ctx context.Context, user identity.DirectoryUser) error
	SetDisabled(ctx context.Context, userID string, disabled bool) (int64, error)
	IsRevoked(ctx context.Context, userID string, tokenEpoch int64) (bool, error)
}
