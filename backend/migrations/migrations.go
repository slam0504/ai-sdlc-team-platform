package migrations

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// FS holds embedded SQL migration files.
//
//go:embed *.sql
var FS embed.FS

// ApplyAll applies the embedded Stage 1 MVP schema migrations idempotently.
func ApplyAll(ctx context.Context, pool *pgxpool.Pool) error {
	sqlBytes, err := FS.ReadFile("001_stage1_mvp.up.sql")
	if err != nil {
		return fmt.Errorf("migrations: read 001_stage1_mvp.up.sql: %w", err)
	}
	if _, err := pool.Exec(ctx, string(sqlBytes)); err != nil {
		return fmt.Errorf("migrations: exec 001_stage1_mvp.up.sql: %w", err)
	}
	return nil
}
