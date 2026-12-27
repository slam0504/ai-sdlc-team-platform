-- UAT P1 Construction Pack + Meeting Co-View Collaboration Schema (PostgreSQL 16+)
-- Pure idempotent DDL only; never modifies 001, 002, or 003 migrations.

ALTER TABLE plans ADD COLUMN IF NOT EXISTS domain_pack TEXT NOT NULL DEFAULT 'software_saas';

CREATE TABLE IF NOT EXISTS bu_meeting_chat_messages (
    message_id          TEXT PRIMARY KEY,
    bu_id               TEXT NOT NULL,
    visibility_group    TEXT NOT NULL,
    author_user_id      TEXT NOT NULL,
    author_display_name TEXT NOT NULL,
    author_role         TEXT NOT NULL,
    question            TEXT NOT NULL,
    answer              TEXT NOT NULL,
    provider            TEXT NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_bu_meeting_chat_bu_created
    ON bu_meeting_chat_messages (bu_id, created_at ASC);

CREATE TABLE IF NOT EXISTS node_presence (
    bu_id        TEXT NOT NULL,
    node_id      TEXT NOT NULL,
    user_id      TEXT NOT NULL,
    display_name TEXT NOT NULL,
    role         TEXT NOT NULL,
    mode         TEXT NOT NULL CHECK (mode IN ('viewing', 'editing')),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (bu_id, node_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_node_presence_bu_node_updated
    ON node_presence (bu_id, node_id, updated_at DESC);
