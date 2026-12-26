-- Stage 2 AllWill Workspace Schema (PostgreSQL 16+)
-- Pure idempotent DDL only; development seeds are loaded exclusively via application wire.go.

-- 1. Plans Aggregate Table (Three-Tier Interview + Strict Group ACL)
CREATE TABLE IF NOT EXISTS plans (
    plan_id            TEXT PRIMARY KEY,
    bu_id              TEXT NOT NULL REFERENCES business_units_projection (bu_id) ON DELETE RESTRICT,
    title              TEXT NOT NULL,
    goal               TEXT NOT NULL DEFAULT '',
    status             TEXT NOT NULL,
    layer              TEXT NOT NULL,
    visibility_group   TEXT NOT NULL,
    source_groups      TEXT[] NOT NULL DEFAULT '{}',
    version            INTEGER NOT NULL DEFAULT 1,
    created_by         TEXT NOT NULL,
    updated_by         TEXT NOT NULL,
    source_feedback_id TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT chk_plans_title_nonempty CHECK (length(btrim(title)) > 0),
    CONSTRAINT chk_plans_status CHECK (status IN ('clarifying', 'ready', 'applied', 'archived')),
    CONSTRAINT chk_plans_layer CHECK (layer IN ('business', 'product', 'technical')),
    CONSTRAINT chk_plans_visibility_group_nonempty CHECK (length(btrim(visibility_group)) > 0),
    CONSTRAINT chk_plans_version_pos CHECK (version >= 1)
);

CREATE INDEX IF NOT EXISTS idx_plans_bu_status
    ON plans (bu_id, status, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_plans_bu_visibility_group
    ON plans (bu_id, visibility_group);

CREATE INDEX IF NOT EXISTS idx_plans_source_groups_gin
    ON plans USING GIN (source_groups);

-- 1b. Normalized Plan Groups (Visibility & Context Source Group Associations)
CREATE TABLE IF NOT EXISTS plan_groups (
    plan_id    TEXT NOT NULL REFERENCES plans (plan_id) ON DELETE CASCADE,
    group_name TEXT NOT NULL,
    relation   TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (plan_id, group_name, relation),
    CONSTRAINT chk_plan_groups_name_nonempty CHECK (length(btrim(group_name)) > 0),
    CONSTRAINT chk_plan_groups_relation CHECK (relation IN ('visibility', 'source'))
);

CREATE INDEX IF NOT EXISTS idx_plan_groups_group_relation
    ON plan_groups (group_name, relation, plan_id);

-- 2. Plan Clarification Questions
CREATE TABLE IF NOT EXISTS plan_questions (
    question_id        TEXT PRIMARY KEY,
    plan_id            TEXT NOT NULL REFERENCES plans (plan_id) ON DELETE CASCADE,
    layer              TEXT NOT NULL,
    prompt             TEXT NOT NULL,
    options            JSONB NOT NULL DEFAULT '[]'::jsonb,
    allow_multi_select BOOLEAN NOT NULL DEFAULT FALSE,
    allow_other        BOOLEAN NOT NULL DEFAULT TRUE,
    target_role        TEXT NOT NULL DEFAULT '',
    required           BOOLEAN NOT NULL DEFAULT TRUE,
    status             TEXT NOT NULL DEFAULT 'pending',
    sort_order         INTEGER NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT uq_plan_questions_plan_question UNIQUE (plan_id, question_id),
    CONSTRAINT chk_plan_questions_layer CHECK (layer IN ('business', 'product', 'technical')),
    CONSTRAINT chk_plan_questions_prompt_nonempty CHECK (length(btrim(prompt)) > 0),
    CONSTRAINT chk_plan_questions_target_role CHECK (
        target_role = '' OR target_role IN ('seller', 'builder', 'operations', 'bu_owner')
    ),
    CONSTRAINT chk_plan_questions_status CHECK (status IN ('pending', 'answered'))
);

CREATE INDEX IF NOT EXISTS idx_plan_questions_plan_layer
    ON plan_questions (plan_id, layer, sort_order);

-- 3. Plan Clarification Answers (Multi-select, Other, Cross-Role Handoff)
CREATE TABLE IF NOT EXISTS plan_answers (
    answer_id        TEXT PRIMARY KEY,
    plan_id          TEXT NOT NULL,
    question_id      TEXT NOT NULL,
    selected_options JSONB NOT NULL DEFAULT '[]'::jsonb,
    other_text       TEXT NOT NULL DEFAULT '',
    answered_by      TEXT NOT NULL,
    answered_role    TEXT NOT NULL,
    answered_at      TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT uq_plan_answers_plan_question UNIQUE (plan_id, question_id),
    CONSTRAINT fk_plan_answers_plan_question
        FOREIGN KEY (plan_id, question_id) REFERENCES plan_questions (plan_id, question_id) ON DELETE CASCADE,
    CONSTRAINT chk_plan_answers_role CHECK (answered_role IN ('seller', 'builder', 'operations', 'bu_owner')),
    CONSTRAINT chk_plan_answers_nonempty CHECK (
        jsonb_array_length(selected_options) > 0 OR length(btrim(other_text)) > 0
    )
);

CREATE INDEX IF NOT EXISTS idx_plan_answers_plan
    ON plan_answers (plan_id, answered_at DESC);

-- 4. Plan Node Drafts (Structured Decision Node Proposals + Impact Edges)
CREATE TABLE IF NOT EXISTS plan_node_drafts (
    draft_id                TEXT PRIMARY KEY,
    plan_id                 TEXT NOT NULL REFERENCES plans (plan_id) ON DELETE CASCADE,
    title                   TEXT NOT NULL,
    node_type               TEXT NOT NULL,
    summary                 TEXT NOT NULL,
    why_context             TEXT NOT NULL DEFAULT '',
    operation               TEXT NOT NULL,
    target_node_id          TEXT NOT NULL DEFAULT '',
    target_version          INTEGER NOT NULL DEFAULT 0,
    active_paying_customers INTEGER NOT NULL DEFAULT 0,
    impact_edges            JSONB NOT NULL DEFAULT '[]'::jsonb,
    sort_order              INTEGER NOT NULL DEFAULT 0,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT chk_plan_node_drafts_title_nonempty CHECK (length(btrim(title)) > 0),
    CONSTRAINT chk_plan_node_drafts_summary_nonempty CHECK (length(btrim(summary)) > 0),
    CONSTRAINT chk_plan_node_drafts_type CHECK (
        node_type IN (
            'plan_input', 'strategy', 'business_model', 'goal', 'plan',
            'promise', 'segment', 'offer', 'channel', 'assumption',
            'mechanism', 'feature', 'spec', 'api', 'database',
            'integration', 'build'
        )
    ),
    CONSTRAINT chk_plan_node_drafts_operation CHECK (operation IN ('upsert', 'drop')),
    CONSTRAINT chk_plan_node_drafts_target_ver_nonneg CHECK (target_version >= 0),
    CONSTRAINT chk_plan_node_drafts_paying_nonneg CHECK (active_paying_customers >= 0),
    CONSTRAINT chk_plan_node_drafts_drop_target CHECK (
        operation <> 'drop' OR length(btrim(target_node_id)) > 0
    )
);

CREATE INDEX IF NOT EXISTS idx_plan_node_drafts_plan
    ON plan_node_drafts (plan_id, sort_order);

-- 5. Operations Feedback Weekly Reports & Feedback Items
CREATE TABLE IF NOT EXISTS ops_feedback_reports (
    report_id  TEXT PRIMARY KEY,
    bu_id      TEXT NOT NULL REFERENCES business_units_projection (bu_id) ON DELETE RESTRICT,
    week_start TIMESTAMPTZ NOT NULL,
    title      TEXT NOT NULL,
    summary    TEXT NOT NULL,
    metrics    JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT uq_ops_feedback_reports_bu_week UNIQUE (bu_id, week_start),
    CONSTRAINT uq_ops_feedback_reports_report_bu UNIQUE (report_id, bu_id),
    CONSTRAINT chk_ops_feedback_reports_title_nonempty CHECK (length(btrim(title)) > 0),
    CONSTRAINT chk_ops_feedback_reports_summary_nonempty CHECK (length(btrim(summary)) > 0)
);

CREATE INDEX IF NOT EXISTS idx_ops_feedback_reports_bu_week
    ON ops_feedback_reports (bu_id, week_start DESC);

CREATE TABLE IF NOT EXISTS ops_feedback (
    feedback_id    TEXT PRIMARY KEY,
    report_id      TEXT NOT NULL,
    bu_id          TEXT NOT NULL REFERENCES business_units_projection (bu_id) ON DELETE RESTRICT,
    week_start     TIMESTAMPTZ NOT NULL,
    source         TEXT NOT NULL,
    category       TEXT NOT NULL,
    severity       TEXT NOT NULL,
    title          TEXT NOT NULL,
    summary        TEXT NOT NULL,
    metric_delta   TEXT NOT NULL DEFAULT '',
    suggested_goal TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'open',
    linked_plan_id TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT fk_ops_feedback_report_bu
        FOREIGN KEY (report_id, bu_id) REFERENCES ops_feedback_reports (report_id, bu_id) ON DELETE CASCADE,
    CONSTRAINT chk_ops_feedback_source_nonempty CHECK (length(btrim(source)) > 0),
    CONSTRAINT chk_ops_feedback_category_nonempty CHECK (length(btrim(category)) > 0),
    CONSTRAINT chk_ops_feedback_severity CHECK (severity IN ('low', 'medium', 'high', 'critical')),
    CONSTRAINT chk_ops_feedback_title_nonempty CHECK (length(btrim(title)) > 0),
    CONSTRAINT chk_ops_feedback_summary_nonempty CHECK (length(btrim(summary)) > 0),
    CONSTRAINT chk_ops_feedback_status CHECK (status IN ('open', 'planned', 'resolved', 'dismissed'))
);

CREATE INDEX IF NOT EXISTS idx_ops_feedback_bu_status
    ON ops_feedback (bu_id, status, week_start DESC);

CREATE INDEX IF NOT EXISTS idx_ops_feedback_report
    ON ops_feedback (report_id);
