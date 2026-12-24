package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
)

// AuthStoreOption configures AuthStore behavior.
type AuthStoreOption func(*AuthStore)

// WithEmailAliases configures alias->canonical email mappings for directory lookups.
func WithEmailAliases(aliases map[string]string) AuthStoreOption {
	return func(s *AuthStore) {
		for k, v := range aliases {
			s.emailAliases[strings.ToLower(strings.TrimSpace(k))] = strings.ToLower(strings.TrimSpace(v))
		}
	}
}

// AuthStore implements directory.Store and agentbridge.TokenStore over PostgreSQL 16.
type AuthStore struct {
	pool         *pgxpool.Pool
	emailAliases map[string]string
}

// NewAuthStore constructs a PostgreSQL AuthStore.
func NewAuthStore(pool *pgxpool.Pool, opts ...AuthStoreOption) *AuthStore {
	s := &AuthStore{pool: pool, emailAliases: map[string]string{}}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *AuthStore) LookupByEmail(ctx context.Context, email string) (identity.DirectoryUser, error) {
	normalized := strings.ToLower(strings.TrimSpace(email))
	if target, ok := s.emailAliases[normalized]; ok && target != "" {
		normalized = target
	}
	exec := pgxdb.Executor(ctx, s.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT user_id, email, display_name, roles, bu_ids, groups, disabled, revocation_epoch
		FROM directory_users
		WHERE lower(email) = $1`,
		normalized,
	)
	u, err := scanDirectoryUser(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.DirectoryUser{}, directory.ErrUserNotFound
		}
		return identity.DirectoryUser{}, fmt.Errorf("postgres lookup user by email: %w", err)
	}
	return u, nil
}

func (s *AuthStore) LookupByUserID(ctx context.Context, userID string) (identity.DirectoryUser, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	query := `SELECT user_id, email, display_name, roles, bu_ids, groups, disabled, revocation_epoch
		FROM directory_users
		WHERE user_id = $1`
	if _, inTx := pgxdb.TxFromContext(ctx); inTx {
		query += ` FOR UPDATE`
	}
	row := exec.QueryRow(
		ctx,
		query,
		strings.TrimSpace(userID),
	)
	u, err := scanDirectoryUser(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.DirectoryUser{}, directory.ErrUserNotFound
		}
		return identity.DirectoryUser{}, fmt.Errorf("postgres lookup user by id: %w", err)
	}
	return u, nil
}

func (s *AuthStore) ListUsers(ctx context.Context) ([]identity.DirectoryUser, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT user_id, email, display_name, roles, bu_ids, groups, disabled, revocation_epoch
		FROM directory_users
		ORDER BY user_id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list directory users: %w", err)
	}
	defer rows.Close()

	var out []identity.DirectoryUser
	for rows.Next() {
		u, err := scanDirectoryUser(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres scan directory user: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *AuthStore) UpsertUser(ctx context.Context, user identity.DirectoryUser) error {
	exec := pgxdb.Executor(ctx, s.pool)
	roleStrs := make([]string, 0, len(user.Roles))
	for _, r := range user.Roles {
		roleStrs = append(roleStrs, string(r))
	}
	rolesJSON, err := marshalJSONOrEmptyArray(roleStrs)
	if err != nil {
		return err
	}
	buJSON, err := marshalJSONOrEmptyArray(user.BUIDs)
	if err != nil {
		return err
	}
	grpJSON, err := marshalJSONOrEmptyArray(user.Groups)
	if err != nil {
		return err
	}
	epoch := user.RevocationEpoch
	if epoch <= 0 {
		epoch = 1
	}

	if _, err := exec.Exec(
		ctx,
		`INSERT INTO directory_users (
			user_id, email, display_name, roles, bu_ids, groups, disabled, revocation_epoch, updated_at
		) VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6::jsonb, $7, $8, NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			email = EXCLUDED.email,
			display_name = EXCLUDED.display_name,
			roles = EXCLUDED.roles,
			bu_ids = EXCLUDED.bu_ids,
			groups = EXCLUDED.groups,
			disabled = directory_users.disabled OR EXCLUDED.disabled,
			revocation_epoch = CASE
				WHEN directory_users.roles IS DISTINCT FROM EXCLUDED.roles
				  OR directory_users.bu_ids IS DISTINCT FROM EXCLUDED.bu_ids
				  OR directory_users.groups IS DISTINCT FROM EXCLUDED.groups
				  OR (NOT directory_users.disabled AND EXCLUDED.disabled)
				THEN directory_users.revocation_epoch + 1
				ELSE directory_users.revocation_epoch
			END,
			updated_at = NOW()`,
		user.UserID,
		strings.ToLower(strings.TrimSpace(user.Email)),
		user.DisplayName,
		rolesJSON,
		buJSON,
		grpJSON,
		user.Disabled,
		epoch,
	); err != nil {
		return fmt.Errorf("postgres upsert directory user: %w", err)
	}
	return nil
}

func (s *AuthStore) SetDisabled(ctx context.Context, userID string, disabled bool) (int64, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	var newEpoch int64
	err := exec.QueryRow(
		ctx,
		`UPDATE directory_users
		SET disabled = $2,
		    revocation_epoch = revocation_epoch + 1,
		    updated_at = NOW()
		WHERE user_id = $1
		RETURNING revocation_epoch`,
		strings.TrimSpace(userID),
		disabled,
	).Scan(&newEpoch)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, directory.ErrUserNotFound
		}
		return 0, fmt.Errorf("postgres set user disabled: %w", err)
	}
	return newEpoch, nil
}

func (s *AuthStore) IsRevoked(ctx context.Context, userID string, tokenEpoch int64) (bool, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	var disabled bool
	var currentEpoch int64
	err := exec.QueryRow(
		ctx,
		`SELECT disabled, revocation_epoch
		FROM directory_users
		WHERE user_id = $1`,
		strings.TrimSpace(userID),
	).Scan(&disabled, &currentEpoch)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return true, nil
		}
		return true, fmt.Errorf("postgres check user revocation: %w", err)
	}
	if disabled || tokenEpoch != currentEpoch {
		return true, nil
	}
	return false, nil
}

func scanDirectoryUser(row rowScanner) (identity.DirectoryUser, error) {
	var (
		u          identity.DirectoryUser
		rolesBytes []byte
		buBytes    []byte
		grpBytes   []byte
	)
	if err := row.Scan(
		&u.UserID,
		&u.Email,
		&u.DisplayName,
		&rolesBytes,
		&buBytes,
		&grpBytes,
		&u.Disabled,
		&u.RevocationEpoch,
	); err != nil {
		return identity.DirectoryUser{}, err
	}
	var roleStrs []string
	if len(rolesBytes) > 0 {
		if err := json.Unmarshal(rolesBytes, &roleStrs); err != nil {
			return identity.DirectoryUser{}, fmt.Errorf("unmarshal user roles: %w", err)
		}
	}
	for _, rs := range roleStrs {
		u.Roles = append(u.Roles, identity.Role(rs))
	}
	if len(buBytes) > 0 {
		if err := json.Unmarshal(buBytes, &u.BUIDs); err != nil {
			return identity.DirectoryUser{}, fmt.Errorf("unmarshal user bu_ids: %w", err)
		}
	}
	if len(grpBytes) > 0 {
		if err := json.Unmarshal(grpBytes, &u.Groups); err != nil {
			return identity.DirectoryUser{}, fmt.Errorf("unmarshal user groups: %w", err)
		}
	}
	return u, nil
}

var _ directory.Store = (*AuthStore)(nil)
