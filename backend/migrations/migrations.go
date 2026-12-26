package migrations

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// FS holds embedded SQL migration files.
//
//go:embed *.sql
var FS embed.FS

// ListUpMigrations returns all embedded *.up.sql migration filenames from fsys
// sorted in lexicographical order.
func ListUpMigrations(fsys fs.FS) ([]string, error) {
	if fsys == nil {
		return nil, errors.New("migrations: filesystem must not be nil")
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("migrations: read embedded dir: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".up.sql") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// ApplyAll scans embedded *.up.sql migrations and executes them in lexicographical order.
func ApplyAll(ctx context.Context, pool *pgxpool.Pool) error {
	return applyFromFS(ctx, pool, FS)
}

func applyFromFS(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error {
	if pool == nil {
		return errors.New("migrations: pgxpool must not be nil")
	}
	names, err := ListUpMigrations(fsys)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("migrations: no *.up.sql files found")
	}
	for _, name := range names {
		sqlBytes, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("migrations: read %s: %w", name, err)
		}
		if _, err := pool.Exec(ctx, string(sqlBytes)); err != nil {
			return fmt.Errorf("migrations: exec %s: %w", name, err)
		}
	}
	return nil
}
