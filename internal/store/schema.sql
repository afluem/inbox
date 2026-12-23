CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
) STRICT;

CREATE TABLE accounts (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE sessions (
  token_hash BLOB PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE domains (
  name TEXT PRIMARY KEY,
  checks TEXT NOT NULL DEFAULT '[]',
  checked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE inboxes (
  id TEXT PRIMARY KEY,
  address TEXT NOT NULL UNIQUE,
  domain TEXT NOT NULL REFERENCES domains(name),
  name TEXT NOT NULL,
  receive_policy TEXT NOT NULL CHECK (receive_policy IN ('anyone', 'trusted')),
  send_policy TEXT NOT NULL CHECK (send_policy IN ('approval', 'replies', 'anyone')),
  trusted TEXT NOT NULL DEFAULT '[]',
  daily_limit INTEGER NOT NULL,
  created_by TEXT NOT NULL,
  created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX inboxes_domain ON inboxes (domain);

CREATE TABLE messages (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  id TEXT NOT NULL UNIQUE,
  inbox_id TEXT NOT NULL REFERENCES inboxes(id) ON DELETE CASCADE,
  thread_id TEXT NOT NULL,
  direction TEXT NOT NULL CHECK (direction IN ('inbound', 'outbound')),
  status TEXT NOT NULL,
  from_address TEXT NOT NULL,
  subject TEXT NOT NULL,
  preview TEXT NOT NULL,
  header_id TEXT NOT NULL,
  digest BLOB,
  attempts INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  sent_at INTEGER NOT NULL DEFAULT 0,
  detail TEXT NOT NULL,
  text TEXT NOT NULL
) STRICT;
CREATE INDEX messages_inbox ON messages (inbox_id, seq);
CREATE INDEX messages_thread ON messages (thread_id, seq);
CREATE INDEX messages_header ON messages (inbox_id, header_id);
CREATE UNIQUE INDEX messages_digest ON messages (inbox_id, digest) WHERE digest IS NOT NULL;
CREATE INDEX messages_queued ON messages (next_attempt_at) WHERE status = 'queued';
CREATE INDEX messages_status ON messages (status, seq);
CREATE INDEX messages_waiting ON messages (inbox_id, seq) WHERE status = 'waiting_approval';
CREATE INDEX messages_held ON messages (inbox_id, seq) WHERE status = 'held';

CREATE VIRTUAL TABLE messages_fts USING fts5(subject, sender, text, inbox, content='', contentless_delete=1);

CREATE TABLE sends (
  message_id TEXT PRIMARY KEY,
  address TEXT NOT NULL,
  at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX sends_address ON sends (address, at);

CREATE TABLE past_rules (
  address TEXT PRIMARY KEY,
  receive_policy TEXT NOT NULL,
  send_policy TEXT NOT NULL,
  trusted TEXT NOT NULL,
  daily_limit INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE idempotency (
  actor TEXT NOT NULL,
  key TEXT NOT NULL,
  request_hash BLOB NOT NULL,
  message_id TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (actor, key)
) STRICT, WITHOUT ROWID;

CREATE TABLE api_keys (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash BLOB NOT NULL UNIQUE,
  hint TEXT NOT NULL,
  access TEXT NOT NULL CHECK (access IN ('read', 'send', 'manage', 'ingest')),
  inboxes TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE webhooks (
  id TEXT PRIMARY KEY,
  url TEXT NOT NULL,
  events TEXT NOT NULL,
  inboxes TEXT NOT NULL DEFAULT '[]',
  disabled_reason TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE webhook_deliveries (
  id TEXT PRIMARY KEY,
  webhook_id TEXT NOT NULL REFERENCES webhooks(id) ON DELETE CASCADE,
  event TEXT NOT NULL,
  payload TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('queued', 'delivered', 'failed')),
  attempts INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL,
  response_code INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX webhook_deliveries_due ON webhook_deliveries (webhook_id, next_attempt_at) WHERE state = 'queued';
CREATE INDEX webhook_deliveries_webhook ON webhook_deliveries (webhook_id, created_at);

CREATE TABLE oauth_clients (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  redirect_uris TEXT NOT NULL,
  created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE oauth_grants (
  id TEXT PRIMARY KEY,
  client_id TEXT NOT NULL REFERENCES oauth_clients(id) ON DELETE CASCADE,
  access TEXT NOT NULL CHECK (access IN ('read', 'send', 'manage')),
  inboxes TEXT NOT NULL DEFAULT '[]',
  code_hash BLOB UNIQUE,
  redirect_uri TEXT NOT NULL,
  challenge TEXT NOT NULL,
  code_expires_at INTEGER NOT NULL,
  access_hash BLOB UNIQUE,
  access_expires_at INTEGER NOT NULL DEFAULT 0,
  refresh_hash BLOB UNIQUE,
  refresh_expires_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX oauth_grants_client ON oauth_grants (client_id);

CREATE TABLE oauth_spent (
  refresh_hash BLOB PRIMARY KEY,
  grant_id TEXT NOT NULL REFERENCES oauth_grants(id) ON DELETE CASCADE,
  at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX oauth_spent_grant ON oauth_spent (grant_id);

CREATE TABLE activity (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  at INTEGER NOT NULL,
  actor_kind TEXT NOT NULL,
  actor_name TEXT NOT NULL,
  action TEXT NOT NULL,
  subject TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT ''
) STRICT;
