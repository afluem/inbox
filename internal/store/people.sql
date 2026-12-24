ALTER TABLE accounts ADD COLUMN role TEXT NOT NULL DEFAULT 'admin' CHECK (role IN ('reader', 'approver', 'admin'));
ALTER TABLE accounts ADD COLUMN inboxes TEXT NOT NULL DEFAULT '[]';
ALTER TABLE accounts ADD COLUMN last_seen_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE links (
  id TEXT PRIMARY KEY,
  token_hash BLOB NOT NULL UNIQUE,
  email TEXT NOT NULL UNIQUE,
  account_id TEXT REFERENCES accounts(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK (role IN ('reader', 'approver', 'admin')),
  inboxes TEXT NOT NULL DEFAULT '[]',
  created_by TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
) STRICT;
CREATE INDEX links_account ON links (account_id, email);
CREATE INDEX links_by ON links (created_by);
CREATE INDEX sessions_account ON sessions (account_id);
