CREATE TABLE new_api_keys (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash BLOB NOT NULL UNIQUE,
  hint TEXT NOT NULL,
  access TEXT NOT NULL CHECK (access IN ('read', 'send', 'manage', 'ingest', 'returns')),
  inboxes TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  limits TEXT NOT NULL DEFAULT '{}'
) STRICT;
INSERT INTO new_api_keys (id, name, token_hash, hint, access, inboxes, created_at, last_used_at, limits)
  SELECT id, name, token_hash, hint, access, inboxes, created_at, last_used_at, limits FROM api_keys;
DROP TABLE api_keys;
ALTER TABLE new_api_keys RENAME TO api_keys;

CREATE INDEX relay_ids_name ON relay_ids (relay_id, message_id);
