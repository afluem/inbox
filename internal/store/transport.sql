CREATE TABLE tls_policies (
  domain TEXT PRIMARY KEY,
  id TEXT NOT NULL,
  body TEXT NOT NULL,
  fetched_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
) STRICT;

CREATE INDEX tls_policies_expires ON tls_policies (expires_at);

ALTER TABLE domains ADD COLUMN signing TEXT NOT NULL DEFAULT '{}';
