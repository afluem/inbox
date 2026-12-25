ALTER TABLE inboxes ADD COLUMN incoming TEXT NOT NULL DEFAULT '{"hold_account_mail":true,"hold_senders":[]}';
ALTER TABLE past_rules ADD COLUMN incoming TEXT NOT NULL DEFAULT '{"hold_account_mail":true,"hold_senders":[]}';

CREATE TABLE correspondents (
  inbox_id TEXT NOT NULL REFERENCES inboxes(id) ON DELETE CASCADE,
  address TEXT NOT NULL,
  name TEXT NOT NULL,
  PRIMARY KEY (inbox_id, address)
) STRICT, WITHOUT ROWID;
CREATE INDEX correspondents_name ON correspondents (inbox_id, name) WHERE name <> '';

INSERT OR REPLACE INTO correspondents (inbox_id, address, name)
  SELECT inbox_id, lower(from_address), CASE WHEN trim(coalesce(detail ->> '$.from_name', '')) LIKE '% %'
    THEN replace(replace(replace(replace(lower(trim(detail ->> '$.from_name')), '0', 'o'), '1', 'l'), '3', 'e'), '5', 's') ELSE '' END
  FROM messages WHERE direction = 'inbound' AND status = 'received' AND detail ->> '$.authentication.result' = 'pass' ORDER BY seq;

CREATE TABLE expectations (
  inbox_id TEXT NOT NULL REFERENCES inboxes(id) ON DELETE CASCADE,
  domain TEXT NOT NULL,
  actor TEXT NOT NULL,
  until INTEGER NOT NULL,
  PRIMARY KEY (inbox_id, domain)
) STRICT, WITHOUT ROWID;
