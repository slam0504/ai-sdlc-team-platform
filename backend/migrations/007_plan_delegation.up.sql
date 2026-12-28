-- Stage 2 Plan-level Coding Agent Delegation & Spec Snapshots (PostgreSQL 16+)
-- Pure idempotent DDL only; never modifies 001..006 migrations.

-- 1. Plan Delegations Aggregate Table (per-owner pull-based Coding Agent delegation)
CREATE TABLE IF NOT EXISTS plan_delegations (
    delegation_id      TEXT PRIMARY KEY,
    plan_id            TEXT NOT NULL REFERENCES plans (plan_id) ON DELETE CASCADE,
    bu_id              TEXT NOT NULL,
    owner_user_id      TEXT NOT NULL,
    status             TEXT NOT NULL,
    snapshot_version   INTEGER NOT NULL,
    applied_node_ids   TEXT[] NOT NULL,
    started_node_ids   TEXT[] NOT NULL DEFAULT '{}',
    completed_node_ids TEXT[] NOT NULL DEFAULT '{}',
    version            INTEGER NOT NULL,
    sync_error         TEXT NOT NULL DEFAULT '',
    delegated_at       TIMESTAMPTZ NOT NULL,
    updated_at         TIMESTAMPTZ NOT NULL,
    CONSTRAINT chk_plan_delegations_status CHECK (
        status IN ('delegated', 'building', 'delivered', 'stale', 'revoked')
    ),
    CONSTRAINT chk_plan_delegations_snapshot_ver CHECK (snapshot_version >= 1),
    CONSTRAINT chk_plan_delegations_ver CHECK (version >= 1),
    CONSTRAINT chk_plan_delegations_applied_nonempty CHECK (cardinality(applied_node_ids) >= 1)
);

-- At most one non-terminal delegation per (plan_id, owner_user_id), allowing multiple owners per Plan.
CREATE UNIQUE INDEX IF NOT EXISTS uq_plan_delegations_active_owner
    ON plan_delegations (plan_id, owner_user_id)
    WHERE status NOT IN ('delivered', 'revoked');

CREATE INDEX IF NOT EXISTS idx_plan_delegations_bu_plan_owner
    ON plan_delegations (bu_id, plan_id, owner_user_id);

CREATE INDEX IF NOT EXISTS idx_plan_delegations_bu_status
    ON plan_delegations (bu_id, status);

CREATE INDEX IF NOT EXISTS idx_plan_delegations_applied_nodes_gin
    ON plan_delegations USING GIN (applied_node_ids);

-- 2. Frozen Plan Spec Snapshots (versioned per delegation for plan.read_spec & plan.read_changes)
CREATE TABLE IF NOT EXISTS plan_spec_snapshots (
    plan_id          TEXT NOT NULL REFERENCES plans (plan_id) ON DELETE CASCADE,
    delegation_id    TEXT NOT NULL REFERENCES plan_delegations (delegation_id) ON DELETE CASCADE,
    snapshot_version INTEGER NOT NULL,
    bu_id            TEXT NOT NULL,
    title            TEXT NOT NULL,
    goal             TEXT NOT NULL DEFAULT '',
    applied_node_ids TEXT[] NOT NULL,
    nodes_json       JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at       TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (delegation_id, snapshot_version),
    CONSTRAINT chk_plan_spec_snapshots_ver CHECK (snapshot_version >= 1)
);

CREATE INDEX IF NOT EXISTS idx_plan_spec_snapshots_plan_ver
    ON plan_spec_snapshots (bu_id, plan_id, snapshot_version DESC);
