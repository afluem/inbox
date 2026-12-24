ALTER TABLE messages ADD COLUMN decided_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE message_events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  kind TEXT NOT NULL,
  actor_kind TEXT NOT NULL,
  actor_name TEXT NOT NULL,
  evidence TEXT NOT NULL DEFAULT '{}'
) STRICT;
CREATE INDEX message_events_message ON message_events (message_id, seq);

CREATE TRIGGER message_events_stay BEFORE UPDATE ON message_events
BEGIN
  SELECT RAISE(ABORT, 'the history of a message is only added to');
END;

CREATE TRIGGER message_events_end BEFORE DELETE ON message_events
WHEN EXISTS (SELECT 1 FROM messages WHERE id = OLD.message_id)
BEGIN
  SELECT RAISE(ABORT, 'the history of a message ends with the message');
END;
