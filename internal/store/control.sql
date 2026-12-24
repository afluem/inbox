ALTER TABLE inboxes ADD COLUMN practice INTEGER NOT NULL DEFAULT 0;
ALTER TABLE inboxes ADD COLUMN redactions TEXT NOT NULL DEFAULT '{}';
ALTER TABLE past_rules ADD COLUMN practice INTEGER NOT NULL DEFAULT 0;
ALTER TABLE past_rules ADD COLUMN redactions TEXT NOT NULL DEFAULT '{}';
ALTER TABLE api_keys ADD COLUMN limits TEXT NOT NULL DEFAULT '{}';
ALTER TABLE oauth_grants ADD COLUMN limits TEXT NOT NULL DEFAULT '{}';

CREATE TABLE actor_sends (
  message_id TEXT NOT NULL,
  actor TEXT NOT NULL,
  address TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (message_id, address)
) STRICT, WITHOUT ROWID;
CREATE INDEX actor_sends_actor ON actor_sends (actor, at, address);

CREATE INDEX messages_senders ON messages (inbox_id, from_address) WHERE direction = 'inbound' AND status = 'received';
CREATE INDEX messages_practice ON messages (inbox_id, seq) WHERE status = 'practice';

CREATE TABLE notices (
  inbox_id TEXT PRIMARY KEY REFERENCES inboxes(id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  reason TEXT NOT NULL,
  pending INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX notices_pending ON notices (inbox_id) WHERE pending = 1;
