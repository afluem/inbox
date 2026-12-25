ALTER TABLE inboxes ADD COLUMN outgoing TEXT NOT NULL DEFAULT '{"links":[],"answers_carry":false,"after_reading":"unverified","kinds":["card","iban","cpf","contacts"],"words":[]}';
ALTER TABLE inboxes ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
ALTER TABLE past_rules ADD COLUMN outgoing TEXT NOT NULL DEFAULT '{"links":[],"answers_carry":false,"after_reading":"unverified","kinds":["card","iban","cpf","contacts"],"words":[]}';

CREATE TABLE addressed (
  message_id TEXT NOT NULL,
  address TEXT NOT NULL,
  inbox TEXT NOT NULL,
  thread_id TEXT NOT NULL,
  actor TEXT NOT NULL,
  gist TEXT NOT NULL,
  alone INTEGER NOT NULL,
  first INTEGER NOT NULL,
  gone INTEGER NOT NULL DEFAULT 0,
  at INTEGER NOT NULL,
  PRIMARY KEY (message_id, address)
) STRICT, WITHOUT ROWID;
CREATE INDEX addressed_address ON addressed (address, at);
CREATE INDEX addressed_inbox ON addressed (inbox, at);
CREATE INDEX addressed_thread ON addressed (thread_id, at);
CREATE INDEX addressed_gist ON addressed (gist, at, address) WHERE gist <> '';
CREATE INDEX addressed_first ON addressed (at, address) WHERE first = 1 AND alone = 1;
CREATE INDEX addressed_gone ON addressed (at) WHERE gone = 1;

INSERT OR IGNORE INTO addressed (message_id, address, inbox, thread_id, actor, gist, alone, first, at)
  SELECT m.id, lower(t.value ->> 'address'), i.address, m.thread_id, '', '', 0, 0, m.created_at
  FROM messages m JOIN inboxes i ON i.id = m.inbox_id, json_each(m.detail, '$.to') t
  WHERE m.direction = 'outbound' AND m.status NOT IN ('rejected', 'practice');
INSERT OR IGNORE INTO addressed (message_id, address, inbox, thread_id, actor, gist, alone, first, at)
  SELECT m.id, lower(t.value ->> 'address'), i.address, m.thread_id, '', '', 0, 0, m.created_at
  FROM messages m JOIN inboxes i ON i.id = m.inbox_id, json_each(m.detail, '$.cc') t
  WHERE m.direction = 'outbound' AND m.status NOT IN ('rejected', 'practice');
INSERT OR IGNORE INTO addressed (message_id, address, inbox, thread_id, actor, gist, alone, first, at)
  SELECT m.id, lower(t.value), i.address, m.thread_id, '', '', 0, 0, m.created_at
  FROM messages m JOIN inboxes i ON i.id = m.inbox_id, json_each(m.detail, '$.bcc') t
  WHERE m.direction = 'outbound' AND m.status NOT IN ('rejected', 'practice');

CREATE INDEX messages_from ON messages (from_address) WHERE direction = 'inbound' AND status = 'received';
CREATE INDEX messages_waiting_writer ON messages (detail ->> '$.writer') WHERE status = 'waiting_approval';

CREATE TABLE received_files (
  inbox_id TEXT NOT NULL,
  digest TEXT NOT NULL,
  message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
  PRIMARY KEY (inbox_id, digest, message_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX received_files_message ON received_files (message_id);

CREATE TABLE exposures (
  actor TEXT NOT NULL,
  message_id TEXT NOT NULL,
  thread_id TEXT NOT NULL,
  from_address TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (actor, message_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX exposures_at ON exposures (at);

CREATE TABLE suppressions (
  address TEXT PRIMARY KEY,
  reason TEXT NOT NULL,
  detail TEXT NOT NULL,
  message_id TEXT NOT NULL,
  by TEXT NOT NULL,
  created_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE returns (
  message_id TEXT NOT NULL,
  address TEXT NOT NULL,
  kind TEXT NOT NULL,
  actor TEXT NOT NULL,
  domain TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (message_id, address, kind)
) STRICT, WITHOUT ROWID;
CREATE INDEX returns_actor ON returns (actor, at);
CREATE INDEX returns_domain ON returns (domain, at);
CREATE INDEX returns_at ON returns (at);
CREATE INDEX returns_address ON returns (address, kind);

CREATE TABLE pauses (
  kind TEXT NOT NULL,
  subject TEXT NOT NULL,
  name TEXT NOT NULL,
  reason TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (kind, subject)
) STRICT, WITHOUT ROWID;
