CREATE TABLE relay_ids (
  inbox_id TEXT NOT NULL,
  relay_id TEXT NOT NULL,
  message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
  PRIMARY KEY (inbox_id, relay_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX relay_ids_message ON relay_ids (message_id);
