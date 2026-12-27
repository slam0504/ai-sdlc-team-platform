CREATE TABLE IF NOT EXISTS node_attachments (
  attachment_id TEXT PRIMARY KEY,
  bu_id TEXT NOT NULL REFERENCES business_units_projection(bu_id) ON DELETE RESTRICT,
  node_id TEXT NOT NULL REFERENCES decision_nodes_projection(node_id) ON DELETE CASCADE,
  visibility_group TEXT NOT NULL,
  file_name TEXT NOT NULL,
  doc_revision TEXT NOT NULL,
  sha256_digest TEXT NOT NULL,
  mime_type TEXT NOT NULL,
  size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
  uploaded_by TEXT NOT NULL,
  uploader_role TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_node_attachments_node_lookup ON node_attachments (bu_id, node_id, created_at DESC);
