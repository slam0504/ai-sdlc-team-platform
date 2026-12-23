package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

const (
	defaultKnowledgeLimit = 20
	maxKnowledgeLimit     = 50
)

// KnowledgeIndex implements auditstore.KnowledgeIndex over PostgreSQL 16
// using strict SQL-level Pre-Prompt BU and Visibility Group ACL filtering.
type KnowledgeIndex struct {
	pool *pgxpool.Pool
}

// NewKnowledgeIndex constructs a PostgreSQL KnowledgeIndex.
func NewKnowledgeIndex(pool *pgxpool.Pool) *KnowledgeIndex {
	return &KnowledgeIndex{pool: pool}
}

func (r *KnowledgeIndex) SearchPermitted(ctx context.Context, scope collab.ACLScope, query string, limit int) ([]collab.KnowledgeChunk, error) {
	permittedBUs := filterExactIdentifiers(scope.PermittedBUIDs)
	permittedGroups := filterExactIdentifiers(scope.PermittedGroups)
	if len(permittedBUs) == 0 || len(permittedGroups) == 0 {
		return []collab.KnowledgeChunk{}, nil
	}

	buIDs := permittedBUs
	if len(scope.RequestedBUIDs) > 0 {
		requestedBUs := filterExactIdentifiers(scope.RequestedBUIDs)
		buIDs = intersectStrings(permittedBUs, requestedBUs)
	}
	if len(buIDs) == 0 {
		return []collab.KnowledgeChunk{}, nil
	}

	if limit <= 0 {
		limit = defaultKnowledgeLimit
	}
	if limit > maxKnowledgeLimit {
		limit = maxKnowledgeLimit
	}

	escapedQuery := escapeLikePattern(strings.TrimSpace(query))

	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT n.node_id,
		        n.bu_id,
		        COALESCE(NULLIF(BTRIM(n.visibility_group), ''), NULLIF(BTRIM(b.visibility_group), '')) AS effective_group,
		        n.node_type,
		        n.lifecycle_state,
		        n.title,
		        n.summary,
		        n.rules,
		        n.corner_cases
		FROM decision_nodes_projection n
		LEFT JOIN business_units_projection b ON b.bu_id = n.bu_id
		WHERE n.bu_id = ANY($1)
		  AND COALESCE(NULLIF(BTRIM(n.visibility_group), ''), NULLIF(BTRIM(b.visibility_group), '')) = ANY($2)
		ORDER BY
		  CASE WHEN $3 <> '' AND (
		    n.title ILIKE '%' || $3 || '%' ESCAPE '\'
		    OR n.summary ILIKE '%' || $3 || '%' ESCAPE '\'
		    OR n.node_type ILIKE '%' || $3 || '%' ESCAPE '\'
		  ) THEN 0 ELSE 1 END ASC,
		  CASE n.lifecycle_state
		    WHEN 'Active' THEN 0
		    WHEN 'Proposed' THEN 1
		    WHEN 'Stale' THEN 2
		    ELSE 3
		  END ASC,
		  n.updated_at DESC,
		  n.node_id ASC
		LIMIT $4`,
		buIDs,
		permittedGroups,
		escapedQuery,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres search permitted knowledge: %w", err)
	}
	defer rows.Close()

	chunks := make([]collab.KnowledgeChunk, 0)
	for rows.Next() {
		var (
			ch         collab.KnowledgeChunk
			effGroup   sql.NullString
			rulesBytes []byte
			cornBytes  []byte
		)
		if err := rows.Scan(
			&ch.NodeID,
			&ch.BUID,
			&effGroup,
			&ch.NodeType,
			&ch.LifecycleState,
			&ch.Title,
			&ch.Summary,
			&rulesBytes,
			&cornBytes,
		); err != nil {
			return nil, fmt.Errorf("postgres scan knowledge chunk: %w", err)
		}
		ch.VisibilityGroup = effGroup.String
		if len(rulesBytes) > 0 {
			if err := json.Unmarshal(rulesBytes, &ch.Rules); err != nil {
				return nil, fmt.Errorf("postgres unmarshal chunk rules: %w", err)
			}
		}
		if len(cornBytes) > 0 {
			if err := json.Unmarshal(cornBytes, &ch.CornerCases); err != nil {
				return nil, fmt.Errorf("postgres unmarshal chunk corner_cases: %w", err)
			}
		}
		chunks = append(chunks, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres iterate knowledge chunks: %w", err)
	}
	return chunks, nil
}

func escapeLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func filterExactIdentifiers(items []string) []string {
	out := make([]string, 0, len(items))
	for _, v := range items {
		if v == "" || strings.TrimSpace(v) != v {
			continue
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func intersectStrings(a, b []string) []string {
	out := make([]string, 0, len(b))
	for _, v := range a {
		if slices.Contains(b, v) && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

var _ auditstore.KnowledgeIndex = (*KnowledgeIndex)(nil)
