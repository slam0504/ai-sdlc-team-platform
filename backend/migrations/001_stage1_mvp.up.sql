-- Stage 1 MVP Schema (PostgreSQL 16+)
-- Aligned with ai-sdlc-team-blueprint/db/ddl/event_store.sql

-- 1. Single-Row Transactional Gapless Hash-Chain Head
CREATE TABLE IF NOT EXISTS audit_chain_head (
    stream_id      TEXT PRIMARY KEY,
    last_event_seq BIGINT NOT NULL CHECK (last_event_seq >= 0),
    last_hash      TEXT NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT chk_audit_chain_head_consistency CHECK (
        (last_event_seq = 0 AND last_hash = 'sha256:genesis')
        OR (last_event_seq >= 1 AND last_hash ~ '^sha256:[0-9a-f]{64}$')
    )
);

CREATE OR REPLACE FUNCTION prevent_audit_chain_head_delete()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'audit_chain_head rows cannot be deleted or truncated (stream_id=%)',
        OLD.stream_id
        USING ERRCODE = 'insufficient_privilege';
END;
$$;

DROP TRIGGER IF EXISTS trg_audit_chain_head_prevent_delete ON audit_chain_head;
CREATE TRIGGER trg_audit_chain_head_prevent_delete
    BEFORE DELETE ON audit_chain_head
    FOR EACH ROW
    EXECUTE FUNCTION prevent_audit_chain_head_delete();

INSERT INTO audit_chain_head (stream_id, last_event_seq, last_hash, updated_at)
VALUES ('global', 0, 'sha256:genesis', NOW())
ON CONFLICT (stream_id) DO NOTHING;

-- 2. Append-Only Event Store (14-Field Envelope + Gapless Seq + Hash Chain)
CREATE TABLE IF NOT EXISTS events (
    event_seq           BIGINT PRIMARY KEY,
    event_id            CHAR(26) NOT NULL UNIQUE,
    bu_id               TEXT NOT NULL DEFAULT 'default',
    aggregate_type      TEXT NOT NULL,
    aggregate_id        TEXT NOT NULL,
    aggregate_version   BIGINT NOT NULL,
    event_type          TEXT NOT NULL,
    schema_version      INTEGER NOT NULL,
    occurred_at         TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    actor_user_id       TEXT NOT NULL,
    actor_role          TEXT NOT NULL,
    actor_via           TEXT NOT NULL,
    actor_owner_user_id TEXT,
    causation_id        TEXT NOT NULL,
    correlation_id      TEXT NOT NULL,
    pii_class           TEXT NOT NULL DEFAULT 'none',
    prev_hash           TEXT NOT NULL,
    hash                TEXT NOT NULL UNIQUE,
    payload             JSONB NOT NULL,
    CONSTRAINT uq_events_aggregate_version UNIQUE (aggregate_id, aggregate_version),
    CONSTRAINT chk_events_event_seq_pos CHECK (event_seq >= 1),
    CONSTRAINT chk_events_event_id_ulid CHECK (event_id ~ '^[0-9A-HJKMNP-TV-Z]{26}$'),
    CONSTRAINT chk_events_aggregate_version_pos CHECK (aggregate_version >= 1),
    CONSTRAINT chk_events_schema_version_pos CHECK (schema_version >= 1),
    CONSTRAINT chk_events_actor_role CHECK (
        actor_role IN ('seller', 'builder', 'operations', 'bu_owner', 'auditor', 'platform_admin', 'agent')
    ),
    CONSTRAINT chk_events_actor_via CHECK (actor_via IN ('web', 'mcp', 'meet_ingest')),
    CONSTRAINT chk_events_agent_owner_required CHECK (
        (actor_role = 'agent' AND actor_owner_user_id IS NOT NULL AND length(btrim(actor_owner_user_id)) > 0)
        OR (actor_role <> 'agent')
    ),
    CONSTRAINT chk_events_pii_class CHECK (
        pii_class IN ('none', 'internal', 'confidential', 'restricted_pii')
    ),
    CONSTRAINT chk_events_prev_hash_fmt CHECK (
        prev_hash = 'sha256:genesis' OR prev_hash ~ '^sha256:[0-9a-f]{64}$'
    ),
    CONSTRAINT chk_events_hash_fmt CHECK (hash ~ '^sha256:[0-9a-f]{64}$')
);

CREATE INDEX IF NOT EXISTS idx_events_aggregate_lookup
    ON events (aggregate_type, aggregate_id, aggregate_version);

CREATE INDEX IF NOT EXISTS idx_events_bu_occurred
    ON events (bu_id, occurred_at DESC);

CREATE OR REPLACE FUNCTION prevent_events_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'TRUNCATE' THEN
        RAISE EXCEPTION 'events table is append-only: TRUNCATE is forbidden'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RAISE EXCEPTION 'events table is append-only: % on event_seq=% (event_id=%) is forbidden',
        TG_OP, OLD.event_seq, OLD.event_id
        USING ERRCODE = 'insufficient_privilege';
END;
$$;

DROP TRIGGER IF EXISTS trg_events_prevent_mutation ON events;
CREATE TRIGGER trg_events_prevent_mutation
    BEFORE UPDATE OR DELETE ON events
    FOR EACH ROW
    EXECUTE FUNCTION prevent_events_mutation();

DROP TRIGGER IF EXISTS trg_events_prevent_truncate ON events;
CREATE TRIGGER trg_events_prevent_truncate
    BEFORE TRUNCATE ON events
    FOR EACH STATEMENT
    EXECUTE FUNCTION prevent_events_mutation();

-- 3. Scoped Idempotency Records (AuthZ MUST run BEFORE lookup)
CREATE TABLE IF NOT EXISTS idempotency_records (
    principal_user_id   TEXT NOT NULL,
    bu_id               TEXT NOT NULL,
    operation           TEXT NOT NULL,
    idempotency_key     TEXT NOT NULL,
    request_fingerprint TEXT NOT NULL,
    response_status     INTEGER NOT NULL,
    response_body       JSONB NOT NULL,
    aggregate_id        TEXT,
    resulting_version   BIGINT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    expires_at          TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_idempotency_records PRIMARY KEY (
        principal_user_id,
        bu_id,
        operation,
        idempotency_key
    ),
    CONSTRAINT chk_idempotency_status CHECK (response_status BETWEEN 100 AND 599),
    CONSTRAINT chk_idempotency_fingerprint CHECK (request_fingerprint ~ '^sha256:[0-9a-f]{64}$')
);

CREATE INDEX IF NOT EXISTS idx_idempotency_expires_at
    ON idempotency_records (expires_at);

-- 4. Business Units Projection
CREATE TABLE IF NOT EXISTS business_units_projection (
    bu_id            TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '',
    visibility_group TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- 5. Decision Nodes Projection (17 types, 6 states, CQRS read model)
CREATE TABLE IF NOT EXISTS decision_nodes_projection (
    node_id                 TEXT PRIMARY KEY,
    bu_id                   TEXT NOT NULL,
    node_type               TEXT NOT NULL,
    lifecycle_state         TEXT NOT NULL,
    risk_tier               TEXT NOT NULL DEFAULT 'low',
    aggregate_version       BIGINT NOT NULL,
    title                   TEXT NOT NULL,
    summary                 TEXT NOT NULL,
    owner_user_id           TEXT NOT NULL,
    owner_role              TEXT NOT NULL,
    active_paying_customers INTEGER NOT NULL DEFAULT 0,
    visibility_group        TEXT NOT NULL DEFAULT '',
    spec_digest             TEXT,
    code_commit_sha         TEXT,
    taskrun_id              TEXT,
    why_refs                JSONB NOT NULL DEFAULT '[]'::jsonb,
    rules                   JSONB NOT NULL DEFAULT '[]'::jsonb,
    corner_cases            JSONB NOT NULL DEFAULT '[]'::jsonb,
    stale_reason            TEXT,
    last_event_seq          BIGINT NOT NULL REFERENCES events (event_seq) ON DELETE RESTRICT,
    created_at              TIMESTAMPTZ NOT NULL,
    updated_at              TIMESTAMPTZ NOT NULL,
    CONSTRAINT chk_nodes_proj_type CHECK (
        node_type IN (
            'plan_input', 'strategy', 'business_model', 'goal', 'plan',
            'promise', 'segment', 'offer', 'channel', 'assumption',
            'mechanism', 'feature', 'spec', 'api', 'database',
            'integration', 'build'
        )
    ),
    CONSTRAINT chk_nodes_proj_state CHECK (
        lifecycle_state IN ('Proposed', 'Active', 'Stale', 'LikelyOverturned', 'Superseded', 'Dropped')
    ),
    CONSTRAINT chk_nodes_proj_risk CHECK (risk_tier IN ('low', 'high')),
    CONSTRAINT chk_nodes_proj_ver_pos CHECK (aggregate_version >= 1),
    CONSTRAINT chk_nodes_proj_paying_nonneg CHECK (active_paying_customers >= 0)
);

CREATE INDEX IF NOT EXISTS idx_nodes_proj_bu_state
    ON decision_nodes_projection (bu_id, lifecycle_state, node_type);

CREATE INDEX IF NOT EXISTS idx_nodes_proj_bu_group
    ON decision_nodes_projection (bu_id, visibility_group);

-- 6. Impact Edges Projection (5 edge types, no self-loop)
CREATE TABLE IF NOT EXISTS impact_edges_projection (
    edge_id           TEXT PRIMARY KEY,
    bu_id             TEXT NOT NULL,
    source_node_id    TEXT NOT NULL,
    target_node_id    TEXT NOT NULL,
    edge_type         TEXT NOT NULL,
    aggregate_version BIGINT NOT NULL,
    is_active         BOOLEAN NOT NULL DEFAULT TRUE,
    last_event_seq    BIGINT NOT NULL REFERENCES events (event_seq) ON DELETE RESTRICT,
    updated_at        TIMESTAMPTZ NOT NULL,
    CONSTRAINT uq_edges_proj_triple UNIQUE (source_node_id, target_node_id, edge_type),
    CONSTRAINT chk_edges_proj_type CHECK (
        edge_type IN ('supports', 'implements', 'depends_on', 'validated_by', 'contradicts')
    ),
    CONSTRAINT chk_edges_proj_no_self_loop CHECK (source_node_id <> target_node_id),
    CONSTRAINT chk_edges_proj_ver_pos CHECK (aggregate_version >= 1)
);

CREATE INDEX IF NOT EXISTS idx_edges_proj_source
    ON impact_edges_projection (source_node_id)
    WHERE is_active;

CREATE INDEX IF NOT EXISTS idx_edges_proj_target
    ON impact_edges_projection (target_node_id)
    WHERE is_active;

-- 7. Gate Decisions Projection (8 canonical Gate IDs, 6 lowercase states)
CREATE TABLE IF NOT EXISTS gate_decisions_projection (
    gate_decision_id         TEXT PRIMARY KEY,
    bu_id                    TEXT NOT NULL,
    gate_id                  TEXT NOT NULL,
    state                    TEXT NOT NULL,
    target_aggregate_type    TEXT NOT NULL,
    target_aggregate_id      TEXT NOT NULL,
    target_aggregate_version BIGINT NOT NULL,
    author_user_id           TEXT NOT NULL,
    forbid_author_approval   BOOLEAN NOT NULL DEFAULT TRUE,
    min_approvers            INTEGER NOT NULL DEFAULT 1,
    required_roles           JSONB NOT NULL DEFAULT '[]'::jsonb,
    mandatory_roles          JSONB NOT NULL DEFAULT '[]'::jsonb,
    approvals                JSONB NOT NULL DEFAULT '[]'::jsonb,
    bindings                 JSONB NOT NULL DEFAULT '{}'::jsonb,
    expires_at               TIMESTAMPTZ NOT NULL,
    aggregate_version        BIGINT NOT NULL,
    last_event_seq           BIGINT NOT NULL REFERENCES events (event_seq) ON DELETE RESTRICT,
    created_at               TIMESTAMPTZ NOT NULL,
    updated_at               TIMESTAMPTZ NOT NULL,
    CONSTRAINT chk_gates_proj_gate_id CHECK (
        gate_id IN ('Gate1', 'Gate2', 'TCA', 'Gate3', 'promise_change', 'drop_paying_customer', 'data_erasure', 'role_grant')
    ),
    CONSTRAINT chk_gates_proj_state CHECK (
        state IN ('pending', 'active', 'stale', 'superseded', 'rejected', 'expired')
    ),
    CONSTRAINT chk_gates_proj_ver_pos CHECK (aggregate_version >= 1)
);

CREATE INDEX IF NOT EXISTS idx_gates_proj_target
    ON gate_decisions_projection (bu_id, target_aggregate_id, gate_id, state);

-- 8. Mock / Swappable Directory Users
CREATE TABLE IF NOT EXISTS directory_users (
    user_id          TEXT PRIMARY KEY,
    email            TEXT NOT NULL UNIQUE,
    display_name     TEXT NOT NULL,
    roles            JSONB NOT NULL DEFAULT '[]'::jsonb,
    bu_ids           JSONB NOT NULL DEFAULT '[]'::jsonb,
    groups           JSONB NOT NULL DEFAULT '[]'::jsonb,
    disabled         BOOLEAN NOT NULL DEFAULT FALSE,
    revocation_epoch BIGINT NOT NULL DEFAULT 1,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- 9. Personal Agent Auth Tokens (hashed only, bound to owner_user_id)
CREATE TABLE IF NOT EXISTS agent_tokens (
    token_id      TEXT PRIMARY KEY,
    owner_user_id TEXT NOT NULL REFERENCES directory_users (user_id) ON DELETE RESTRICT,
    name          TEXT NOT NULL,
    token_hash    TEXT NOT NULL UNIQUE,
    scopes        JSONB NOT NULL DEFAULT '[]'::jsonb,
    revoked_at    TIMESTAMPTZ,
    expires_at    TIMESTAMPTZ NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_agent_tokens_owner
    ON agent_tokens (owner_user_id);

-- 10. Per-User Configurable Local AI Agent Profiles
CREATE TABLE IF NOT EXISTS agent_profiles (
    user_id                 TEXT PRIMARY KEY REFERENCES directory_users (user_id) ON DELETE RESTRICT,
    agent_type              TEXT NOT NULL,
    workspace_path_template TEXT NOT NULL DEFAULT '~/workspace/{bu_id}',
    output_format           TEXT NOT NULL DEFAULT 'markdown',
    enabled_tools           JSONB NOT NULL DEFAULT '[]'::jsonb,
    custom_config           JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT chk_agent_profiles_type CHECK (
        agent_type IN ('claude_code', 'codex', 'gemini_cli', 'cursor', 'custom_mcp')
    ),
    CONSTRAINT chk_agent_profiles_format CHECK (
        output_format IN ('markdown', 'json')
    )
);
