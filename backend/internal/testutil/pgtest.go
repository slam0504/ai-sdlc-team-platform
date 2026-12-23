package testutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/slam0504/ai-sdlc-team-platform/backend/migrations"
)

const DefaultTestDatabaseURL = "postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable"

// NewTestDB creates an isolated PostgreSQL schema for a single test, applies all
// Stage 1 MVP migrations into that schema, and drops the schema on t.Cleanup.
func NewTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()

	baseURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if baseURL == "" {
		baseURL = DefaultTestDatabaseURL
	}

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, baseURL)
	if err != nil {
		t.Fatalf("testutil.NewTestDB: connect admin pool (%s): %v", baseURL, err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatalf("testutil.NewTestDB: ping postgres (%s): %v (start test postgres container first)", baseURL, err)
	}

	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		adminPool.Close()
		t.Fatalf("testutil.NewTestDB: rand: %v", err)
	}
	schema := "test_" + hex.EncodeToString(rnd[:])

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		adminPool.Close()
		t.Fatalf("testutil.NewTestDB: create schema %s: %v", schema, err)
	}

	schemaURL, err := withSearchPath(baseURL, schema)
	if err != nil {
		_, _ = adminPool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
		t.Fatalf("testutil.NewTestDB: build search_path url: %v", err)
	}

	pool, err := pgxpool.New(ctx, schemaURL)
	if err != nil {
		_, _ = adminPool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
		t.Fatalf("testutil.NewTestDB: connect schema pool: %v", err)
	}

	if err := migrations.ApplyAll(ctx, pool); err != nil {
		pool.Close()
		_, _ = adminPool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
		t.Fatalf("testutil.NewTestDB: apply migrations: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		_, _ = adminPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
	})
	return pool
}

func withSearchPath(rawURL, schema string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}
