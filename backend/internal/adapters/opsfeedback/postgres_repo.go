package opsfeedback

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	ddd "github.com/slam0504/go-ddd-core/domain"

	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	ports "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/opsfeedback"
)

// PostgresRepository implements ports/opsfeedback.Repository backed by PostgreSQL 16.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository constructs a PostgreSQL-backed operational feedback Repository.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	if pool == nil {
		panic("adapters/opsfeedback: pool must not be nil")
	}
	return &PostgresRepository{pool: pool}
}

// ListWeeklyReports loads all weekly reports and their items scoped strictly to buID under a RepeatableRead snapshot.
func (r *PostgresRepository) ListWeeklyReports(ctx context.Context, buID string) ([]domain.WeeklyReport, error) {
	buID = strings.TrimSpace(buID)
	if buID == "" {
		return []domain.WeeklyReport{}, nil
	}

	var reports []domain.WeeklyReport
	err := r.withReadTx(ctx, func(exec pgxdb.PgxExecutor) error {
		rows, err := exec.Query(
			ctx,
			`SELECT report_id, bu_id, week_start, title, summary, metrics, created_at
			FROM ops_feedback_reports
			WHERE bu_id = $1
			ORDER BY week_start DESC, report_id ASC`,
			buID,
		)
		if err != nil {
			return fmt.Errorf("postgres list ops_feedback_reports: %w", err)
		}
		defer rows.Close()

		reports = make([]domain.WeeklyReport, 0)
		reportIDs := make([]string, 0)
		for rows.Next() {
			rep, err := scanWeeklyReportRow(rows)
			if err != nil {
				return fmt.Errorf("postgres scan ops_feedback_report: %w", err)
			}
			reports = append(reports, rep)
			reportIDs = append(reportIDs, rep.ID)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("postgres iterate ops_feedback_reports: %w", err)
		}
		if len(reports) == 0 {
			return nil
		}

		itemsByReport, err := loadFeedbackItemsByReports(ctx, exec, buID, reportIDs)
		if err != nil {
			return err
		}
		for i := range reports {
			items := itemsByReport[reports[i].ID]
			if items == nil {
				items = []domain.FeedbackItem{}
			}
			reports[i].Items = items
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return reports, nil
}

// GetFeedbackItem fetches a single FeedbackItem strictly scoped by (buID, itemID).
func (r *PostgresRepository) GetFeedbackItem(ctx context.Context, buID, itemID string) (domain.FeedbackItem, error) {
	buID = strings.TrimSpace(buID)
	itemID = strings.TrimSpace(itemID)
	if buID == "" || itemID == "" {
		return domain.FeedbackItem{}, ports.ErrNotFound
	}

	var item domain.FeedbackItem
	err := r.withReadTx(ctx, func(exec pgxdb.PgxExecutor) error {
		row := exec.QueryRow(
			ctx,
			`SELECT feedback_id, bu_id, week_start, source, category, severity,
				title, summary, metric_delta, suggested_goal, status, created_at
			FROM ops_feedback
			WHERE bu_id = $1 AND feedback_id = $2`,
			buID, itemID,
		)
		scanned, err := scanFeedbackItemRow(row)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ports.ErrNotFound
			}
			return fmt.Errorf("postgres get ops_feedback: %w", err)
		}
		item = scanned
		return nil
	})
	if err != nil {
		return domain.FeedbackItem{}, err
	}
	return item, nil
}

// UpsertWeeklyReport atomically persists a WeeklyReport and all its FeedbackItems in one transaction,
// preserving existing feedback item status and linked_plan_id on conflict.
func (r *PostgresRepository) UpsertWeeklyReport(ctx context.Context, report domain.WeeklyReport) error {
	validated, err := domain.NewWeeklyReport(domain.NewWeeklyReportParams{
		ID:        report.ID,
		BUID:      report.BUID,
		WeekStart: report.WeekStart,
		Title:     report.Title,
		Summary:   report.Summary,
		Metrics:   report.Metrics,
		Items:     report.Items,
		CreatedAt: report.CreatedAt,
	})
	if err != nil {
		return err
	}

	metricsJSON, err := marshalMetricsJSON(validated.Metrics)
	if err != nil {
		return fmt.Errorf("postgres marshal report metrics: %w", err)
	}

	return r.withTx(ctx, func(exec pgxdb.PgxExecutor) error {
		tag, err := exec.Exec(
			ctx,
			`INSERT INTO ops_feedback_reports (
				report_id, bu_id, week_start, title, summary, metrics, created_at, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, NOW())
			ON CONFLICT (report_id) DO UPDATE SET
				week_start = EXCLUDED.week_start,
				title = EXCLUDED.title,
				summary = EXCLUDED.summary,
				metrics = EXCLUDED.metrics,
				updated_at = NOW()
			WHERE ops_feedback_reports.bu_id = EXCLUDED.bu_id`,
			validated.ID,
			validated.BUID,
			validated.WeekStart.UTC(),
			validated.Title,
			validated.Summary,
			metricsJSON,
			validated.CreatedAt.UTC(),
		)
		if err != nil {
			return fmt.Errorf("postgres upsert ops_feedback_report: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ddd.NewRuleViolation("CROSS_BU_REPORT_CONFLICT", "report_id belongs to a different business unit")
		}

		for _, item := range validated.Items {
			itemTag, err := exec.Exec(
				ctx,
				`INSERT INTO ops_feedback (
					feedback_id, report_id, bu_id, week_start, source, category, severity,
					title, summary, metric_delta, suggested_goal, status, created_at, updated_at
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NOW())
				ON CONFLICT (feedback_id) DO UPDATE SET
					week_start = EXCLUDED.week_start,
					source = EXCLUDED.source,
					category = EXCLUDED.category,
					severity = EXCLUDED.severity,
					title = EXCLUDED.title,
					summary = EXCLUDED.summary,
					metric_delta = EXCLUDED.metric_delta,
					suggested_goal = EXCLUDED.suggested_goal,
					status = ops_feedback.status,
					linked_plan_id = ops_feedback.linked_plan_id,
					updated_at = NOW()
				WHERE ops_feedback.bu_id = EXCLUDED.bu_id
				  AND ops_feedback.report_id = EXCLUDED.report_id`,
				item.ID,
				validated.ID,
				validated.BUID,
				item.WeekStart.UTC(),
				item.Source,
				item.Category,
				string(item.Severity),
				item.Title,
				item.Summary,
				item.MetricDelta,
				item.SuggestedGoal,
				string(item.Status),
				item.CreatedAt.UTC(),
			)
			if err != nil {
				return fmt.Errorf("postgres upsert ops_feedback %s: %w", item.ID, err)
			}
			if itemTag.RowsAffected() == 0 {
				return ddd.NewRuleViolation("CROSS_BU_FEEDBACK_CONFLICT", "feedback_id belongs to a different business unit or report")
			}
		}
		return nil
	})
}

// MarkFeedbackLinkedToPlan transitions a BU-scoped feedback item to planned and records linked_plan_id.
func (r *PostgresRepository) MarkFeedbackLinkedToPlan(ctx context.Context, buID, itemID, planID string) error {
	buID = strings.TrimSpace(buID)
	itemID = strings.TrimSpace(itemID)
	planID = strings.TrimSpace(planID)
	if buID == "" || itemID == "" {
		return ports.ErrNotFound
	}
	if planID == "" {
		return ddd.NewRuleViolation("PLAN_ID_REQUIRED", "linked plan_id is required")
	}

	return r.withTx(ctx, func(exec pgxdb.PgxExecutor) error {
		var statusRaw string
		err := exec.QueryRow(
			ctx,
			`SELECT status FROM ops_feedback WHERE bu_id = $1 AND feedback_id = $2 FOR UPDATE`,
			buID, itemID,
		).Scan(&statusRaw)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ports.ErrNotFound
			}
			return fmt.Errorf("postgres lock ops_feedback: %w", err)
		}

		status, err := domain.ParseStatus(statusRaw)
		if err != nil {
			return err
		}
		if status == domain.StatusDismissed || status == domain.StatusResolved {
			return ddd.NewRuleViolation(
				"FEEDBACK_CLOSED",
				fmt.Sprintf("cannot link closed feedback in %s status", status),
			)
		}

		tag, err := exec.Exec(
			ctx,
			`UPDATE ops_feedback
			SET status = $3, linked_plan_id = $4, updated_at = NOW()
			WHERE bu_id = $1 AND feedback_id = $2`,
			buID, itemID, string(domain.StatusPlanned), planID,
		)
		if err != nil {
			return fmt.Errorf("postgres mark ops_feedback linked: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ports.ErrNotFound
		}
		return nil
	})
}

func (r *PostgresRepository) withTx(ctx context.Context, fn func(pgxdb.PgxExecutor) error) error {
	return r.withTxOpts(ctx, pgx.TxOptions{}, fn)
}

func (r *PostgresRepository) withReadTx(ctx context.Context, fn func(pgxdb.PgxExecutor) error) error {
	return r.withTxOpts(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	}, fn)
}

func (r *PostgresRepository) withTxOpts(ctx context.Context, opts pgx.TxOptions, fn func(pgxdb.PgxExecutor) error) error {
	if _, hasTx := pgxdb.TxFromContext(ctx); hasTx {
		return fn(pgxdb.Executor(ctx, r.pool))
	}
	tx, err := r.pool.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("postgres opsfeedback begin tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres opsfeedback commit tx: %w", err)
	}
	committed = true
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanWeeklyReportRow(row rowScanner) (domain.WeeklyReport, error) {
	var (
		rep          domain.WeeklyReport
		metricsBytes []byte
		weekStart    time.Time
		createdAt    time.Time
	)
	if err := row.Scan(
		&rep.ID, &rep.BUID, &weekStart, &rep.Title, &rep.Summary, &metricsBytes, &createdAt,
	); err != nil {
		return domain.WeeklyReport{}, err
	}
	rep.WeekStart = weekStart.UTC()
	rep.CreatedAt = createdAt.UTC()
	if len(metricsBytes) > 0 {
		if err := json.Unmarshal(metricsBytes, &rep.Metrics); err != nil {
			return domain.WeeklyReport{}, fmt.Errorf("unmarshal metrics: %w", err)
		}
	}
	if rep.Metrics == nil {
		rep.Metrics = []domain.MetricSnapshot{}
	}
	rep.Items = []domain.FeedbackItem{}
	return rep, nil
}

func scanFeedbackItemRow(row rowScanner) (domain.FeedbackItem, error) {
	var (
		it        domain.FeedbackItem
		severity  string
		status    string
		weekStart time.Time
		createdAt time.Time
	)
	if err := row.Scan(
		&it.ID, &it.BUID, &weekStart, &it.Source, &it.Category, &severity,
		&it.Title, &it.Summary, &it.MetricDelta, &it.SuggestedGoal, &status, &createdAt,
	); err != nil {
		return domain.FeedbackItem{}, err
	}
	it.WeekStart = weekStart.UTC()
	it.CreatedAt = createdAt.UTC()
	it.Severity = domain.Severity(severity)
	it.Status = domain.Status(status)
	return it, nil
}

func loadFeedbackItemsByReports(ctx context.Context, exec pgxdb.PgxExecutor, buID string, reportIDs []string) (map[string][]domain.FeedbackItem, error) {
	rows, err := exec.Query(
		ctx,
		`SELECT report_id, feedback_id, bu_id, week_start, source, category, severity,
			title, summary, metric_delta, suggested_goal, status, created_at
		FROM ops_feedback
		WHERE bu_id = $1 AND report_id = ANY($2)
		ORDER BY created_at ASC, feedback_id ASC`,
		buID, slices.Clone(reportIDs),
	)
	if err != nil {
		return nil, fmt.Errorf("postgres load ops_feedback items: %w", err)
	}
	defer rows.Close()

	grouped := make(map[string][]domain.FeedbackItem, len(reportIDs))
	for rows.Next() {
		var (
			reportID  string
			it        domain.FeedbackItem
			severity  string
			status    string
			weekStart time.Time
			createdAt time.Time
		)
		if err := rows.Scan(
			&reportID, &it.ID, &it.BUID, &weekStart, &it.Source, &it.Category, &severity,
			&it.Title, &it.Summary, &it.MetricDelta, &it.SuggestedGoal, &status, &createdAt,
		); err != nil {
			return nil, fmt.Errorf("postgres scan ops_feedback item: %w", err)
		}
		it.WeekStart = weekStart.UTC()
		it.CreatedAt = createdAt.UTC()
		it.Severity = domain.Severity(severity)
		it.Status = domain.Status(status)
		grouped[reportID] = append(grouped[reportID], it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres iterate ops_feedback items: %w", err)
	}
	return grouped, nil
}

func marshalMetricsJSON(metrics []domain.MetricSnapshot) (string, error) {
	if len(metrics) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(metrics)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

var _ ports.Repository = (*PostgresRepository)(nil)
