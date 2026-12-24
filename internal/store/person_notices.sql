ALTER TABLE accounts ADD COLUMN notices INTEGER NOT NULL DEFAULT 0;

CREATE TABLE new_notices (
  inbox_id TEXT NOT NULL REFERENCES inboxes(id) ON DELETE CASCADE,
  account_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  since INTEGER NOT NULL,
  next_at INTEGER NOT NULL,
  reason TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  pending INTEGER NOT NULL,
  PRIMARY KEY (inbox_id, account_id)
) STRICT, WITHOUT ROWID;
INSERT INTO new_notices (inbox_id, account_id, at, since, next_at, reason, attempts, pending)
  SELECT inbox_id, '', at, since, next_at, reason, attempts, pending FROM notices;
DROP TABLE notices;
ALTER TABLE new_notices RENAME TO notices;
CREATE INDEX notices_due ON notices (next_at) WHERE pending = 1;
CREATE INDEX notices_account ON notices (account_id);
