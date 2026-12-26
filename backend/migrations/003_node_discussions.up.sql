-- Stage 2 Decision Node Discussions Schema (PostgreSQL 16+)
-- Pure idempotent DDL only; never modifies 001 or 002 migrations.

CREATE TABLE IF NOT EXISTS decision_node_comments (
    comment_id       TEXT PRIMARY KEY,
    bu_id            TEXT NOT NULL,
    node_id          TEXT NOT NULL REFERENCES decision_nodes_projection (node_id) ON DELETE CASCADE,
    visibility_group TEXT NOT NULL,
    author_user_id   TEXT NOT NULL,
    author_role      TEXT NOT NULL,
    body             TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT chk_node_comments_bu_nonempty CHECK (length(btrim(bu_id)) > 0),
    CONSTRAINT chk_node_comments_visibility_group_nonempty CHECK (length(btrim(visibility_group)) > 0),
    CONSTRAINT chk_node_comments_author_nonempty CHECK (length(btrim(author_user_id)) > 0),
    CONSTRAINT chk_node_comments_body_nonempty CHECK (
        length(btrim(body)) > 0 AND char_length(btrim(body)) <= 4000
    )
);

CREATE INDEX IF NOT EXISTS idx_node_comments_bu_node_created
    ON decision_node_comments (bu_id, node_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_node_comments_bu_group
    ON decision_node_comments (bu_id, visibility_group);
