CREATE VIRTUAL TABLE masked_fts USING fts5(subject, sender, text, inbox, content='', contentless_delete=1);

ALTER TABLE inboxes ADD COLUMN hold_warnings INTEGER NOT NULL DEFAULT 0;
ALTER TABLE past_rules ADD COLUMN hold_warnings INTEGER NOT NULL DEFAULT 0;

ALTER TABLE inboxes ADD COLUMN masked INTEGER NOT NULL DEFAULT 0;
ALTER TABLE inboxes ADD COLUMN masks_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE inboxes ADD COLUMN unindexed_before INTEGER NOT NULL DEFAULT 0;
CREATE INDEX inboxes_masked ON inboxes (id) WHERE masked = 1;
CREATE INDEX inboxes_unindexed ON inboxes (id) WHERE unindexed_before > 0;
UPDATE inboxes SET masked = 1, masks_version = 1, unindexed_before = (SELECT coalesce(max(seq), 0) + 1 FROM messages WHERE inbox_id = inboxes.id)
  WHERE coalesce(json_array_length(redactions, '$.kinds'), 0) + coalesce(json_array_length(redactions, '$.patterns'), 0) > 0;

ALTER TABLE webhooks ADD COLUMN originals INTEGER NOT NULL DEFAULT 0;
ALTER TABLE webhook_deliveries ADD COLUMN original TEXT NOT NULL DEFAULT '';

ALTER TABLE notices ADD COLUMN since INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notices ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notices ADD COLUMN next_at INTEGER NOT NULL DEFAULT 0;
UPDATE notices SET since = at, next_at = at;
DROP INDEX notices_pending;
CREATE INDEX notices_due ON notices (next_at) WHERE pending = 1;
