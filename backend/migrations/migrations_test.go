package migrations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultTestDatabaseURL        = "postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable"
	expectedStage1MigrationSHA256 = "3f01718f2ee4f51cfb8f04fda16ae19947a85514edc56246e5cee5125b74afdb"
)

func TestListUpMigrations_ScansAndSortsLexicographically(t *testing.T) {
	t.Parallel()

	mockFS := fstest.MapFS{
		"010_later.up.sql":                    {Data: []byte("SELECT 1;")},
		"002_stage2_allwill_workspace.up.sql": {Data: []byte("SELECT 2;")},
		"001_stage1_mvp.up.sql":               {Data: []byte("SELECT 3;")},
		"001_stage1_mvp.down.sql":             {Data: []byte("DROP TABLE x;")},
		"notes.txt":                           {Data: []byte("ignored")},
	}

	got, err := ListUpMigrations(mockFS)
	if err != nil {
		t.Fatalf("ListUpMigrations(mockFS) unexpected error: %v", err)
	}
	want := []string{
		"001_stage1_mvp.up.sql",
		"002_stage2_allwill_workspace.up.sql",
		"010_later.up.sql",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ListUpMigrations(mockFS) = %v, want %v", got, want)
	}
}

func TestEmbeddedStage1MigrationReadableAndListed(t *testing.T) {
	t.Parallel()

	names, err := ListUpMigrations(FS)
	if err != nil {
		t.Fatalf("ListUpMigrations(FS) unexpected error: %v", err)
	}
	if !slices.Contains(names, "001_stage1_mvp.up.sql") {
		t.Fatalf("embedded up migrations %v missing 001_stage1_mvp.up.sql", names)
	}
	if names[0] != "001_stage1_mvp.up.sql" {
		t.Fatalf("first embedded migration = %q, want 001_stage1_mvp.up.sql", names[0])
	}

	embeddedBytes, err := FS.ReadFile("001_stage1_mvp.up.sql")
	if err != nil {
		t.Fatalf("FS.ReadFile(001_stage1_mvp.up.sql) unexpected error: %v", err)
	}
	diskBytes, err := os.ReadFile("001_stage1_mvp.up.sql")
	if err != nil {
		t.Fatalf("os.ReadFile(001_stage1_mvp.up.sql) unexpected error: %v", err)
	}
	embeddedSum := sha256.Sum256(embeddedBytes)
	embeddedSHA := hex.EncodeToString(embeddedSum[:])
	if embeddedSHA != expectedStage1MigrationSHA256 {
		t.Fatalf("embedded 001_stage1_mvp.up.sql sha256 = %s, want %s", embeddedSHA, expectedStage1MigrationSHA256)
	}
	diskSum := sha256.Sum256(diskBytes)
	diskSHA := hex.EncodeToString(diskSum[:])
	if diskSHA != expectedStage1MigrationSHA256 {
		t.Fatalf("disk 001_stage1_mvp.up.sql sha256 = %s, want %s", diskSHA, expectedStage1MigrationSHA256)
	}
	if !slices.Equal(embeddedBytes, diskBytes) {
		t.Fatalf("embedded 001_stage1_mvp.up.sql differs from file on disk")
	}
	content := string(embeddedBytes)
	if !strings.Contains(content, "audit_chain_head") || !strings.Contains(content, "decision_nodes_projection") {
		t.Fatalf("001_stage1_mvp.up.sql content missing expected Stage 1 tables")
	}
}

func TestEmbeddedPlanQuestionSkippedMigrationListedAndReadable(t *testing.T) {
	t.Parallel()

	names, err := ListUpMigrations(FS)
	if err != nil {
		t.Fatalf("ListUpMigrations(FS) unexpected error: %v", err)
	}
	idx002 := slices.Index(names, "002_stage2_allwill_workspace.up.sql")
	idx006 := slices.Index(names, "006_plan_question_skipped.up.sql")
	if idx002 < 0 || idx006 < 0 {
		t.Fatalf("embedded up migrations %v missing 002 or 006 migration", names)
	}
	if idx006 <= idx002 {
		t.Fatalf("expected 006_plan_question_skipped.up.sql after 002_stage2_allwill_workspace.up.sql in %v", names)
	}

	sqlBytes, err := FS.ReadFile("006_plan_question_skipped.up.sql")
	if err != nil {
		t.Fatalf("FS.ReadFile(006_plan_question_skipped.up.sql) unexpected error: %v", err)
	}
	content := string(sqlBytes)
	if !strings.Contains(content, "chk_plan_questions_status") || !strings.Contains(content, "'skipped'") {
		t.Fatalf("006_plan_question_skipped.up.sql missing expected constraint update: %s", content)
	}
}

func TestApplyAll_IdempotentAndOrderedOnPostgres(t *testing.T) {
	pool := newIsolatedMigrationPool(t)
	ctx := context.Background()

	if err := ApplyAll(ctx, pool); err != nil {
		t.Fatalf("first ApplyAll failed: %v", err)
	}
	if err := ApplyAll(ctx, pool); err != nil {
		t.Fatalf("second ApplyAll (idempotency) failed: %v", err)
	}

	var exists bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.tables
			WHERE table_schema = current_schema()
			  AND table_name = 'decision_nodes_projection'
		)
	`).Scan(&exists); err != nil {
		t.Fatalf("verify Stage 1 table existence: %v", err)
	}
	if !exists {
		t.Fatalf("expected decision_nodes_projection table after ApplyAll")
	}

	// Verify multi-file lexicographical execution order using a dependent second .up.sql.
	orderedFS := fstest.MapFS{
		"002_child.up.sql": {
			Data: []byte(`CREATE TABLE IF NOT EXISTS mig_order_child (
				id INT PRIMARY KEY,
				parent_id INT NOT NULL REFERENCES mig_order_parent(id)
			);`),
		},
		"001_parent.up.sql": {
			Data: []byte(`CREATE TABLE IF NOT EXISTS mig_order_parent (id INT PRIMARY KEY);`),
		},
	}
	if err := applyFromFS(ctx, pool, orderedFS); err != nil {
		t.Fatalf("applyFromFS ordered multi-migration failed: %v", err)
	}
	if err := applyFromFS(ctx, pool, orderedFS); err != nil {
		t.Fatalf("applyFromFS second run failed: %v", err)
	}
	for _, tableName := range []string{"mig_order_parent", "mig_order_child"} {
		var orderTableExists bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				FROM information_schema.tables
				WHERE table_schema = current_schema()
				  AND table_name = $1
			)
		`, tableName).Scan(&orderTableExists); err != nil {
			t.Fatalf("verify ordered migration table %s existence: %v", tableName, err)
		}
		if !orderTableExists {
			t.Fatalf("expected ordered migration table %s to exist after applyFromFS", tableName)
		}
	}
}

func TestApplyAll_PlanQuestionsStatusSupportsSkippedAndRejectsInvalid(t *testing.T) {
	pool := newIsolatedMigrationPool(t)
	ctx := context.Background()

	if err := ApplyAll(ctx, pool); err != nil {
		t.Fatalf("first ApplyAll failed: %v", err)
	}
	if err := ApplyAll(ctx, pool); err != nil {
		t.Fatalf("second ApplyAll (idempotency) failed: %v", err)
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO business_units_projection (bu_id, name, visibility_group)
		VALUES ('bu-mig-1', 'Migration Test BU', 'grp-mig-core')
	`); err != nil {
		t.Fatalf("insert business_unit: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO plans (plan_id, bu_id, title, status, layer, visibility_group, created_by, updated_by)
		VALUES ('plan-mig-1', 'bu-mig-1', 'Migration Plan', 'clarifying', 'business', 'grp-mig-core', 'usr-1', 'usr-1')
	`); err != nil {
		t.Fatalf("insert plan: %v", err)
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO plan_questions (question_id, plan_id, layer, prompt, required, status, sort_order)
		VALUES ('q-mig-skipped', 'plan-mig-1', 'business', 'Optional skipped question', FALSE, 'skipped', 0)
	`); err != nil {
		t.Fatalf("insert plan_question with status='skipped' failed: %v", err)
	}

	var storedStatus string
	if err := pool.QueryRow(ctx, `
		SELECT status FROM plan_questions WHERE question_id = 'q-mig-skipped'
	`).Scan(&storedStatus); err != nil {
		t.Fatalf("query skipped question status: %v", err)
	}
	if storedStatus != "skipped" {
		t.Fatalf("stored status = %q, want 'skipped'", storedStatus)
	}

	// Re-running ApplyAll with existing 'skipped' rows must remain idempotent.
	if err := ApplyAll(ctx, pool); err != nil {
		t.Fatalf("third ApplyAll with skipped row failed: %v", err)
	}

	// Invalid status must be rejected by chk_plan_questions_status.
	_, err := pool.Exec(ctx, `
		INSERT INTO plan_questions (question_id, plan_id, layer, prompt, required, status, sort_order)
		VALUES ('q-mig-invalid', 'plan-mig-1', 'business', 'Invalid status question', FALSE, 'invalid_status', 1)
	`)
	if err == nil {
		t.Fatalf("expected CHECK constraint violation for invalid question status, got nil")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "chk_plan_questions_status" {
		t.Fatalf("expected pg check_violation on chk_plan_questions_status, got: %v", err)
	}
}

func TestApplyAll_RejectsNilPool(t *testing.T) {
	t.Parallel()
	if err := ApplyAll(context.Background(), nil); err == nil {
		t.Fatalf("expected error for nil pgxpool, got nil")
	}
}

func newIsolatedMigrationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	baseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	}
	if baseURL == "" {
		baseURL = defaultTestDatabaseURL
	}

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, baseURL)
	if err != nil {
		t.Fatalf("connect admin pool (%s): %v", baseURL, err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatalf("ping postgres (%s): %v", baseURL, err)
	}

	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		adminPool.Close()
		t.Fatalf("rand: %v", err)
	}
	schema := "test_mig_" + hex.EncodeToString(rnd[:])

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		adminPool.Close()
		t.Fatalf("create schema %s: %v", schema, err)
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		_, _ = adminPool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
		t.Fatalf("parse DATABASE_URL: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		_, _ = adminPool.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
		t.Fatalf("connect schema pool: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		_, _ = adminPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
		adminPool.Close()
	})
	return pool
}
