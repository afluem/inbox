CREATE INDEX messages_secrets ON messages (inbox_id, seq) WHERE detail ->> '$.secrets' IS NOT NULL;
