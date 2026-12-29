-- Reverse of 000004_add_mail_source.up.sql. DESTRUCTIVE — dropping the columns
-- discards the record of which email each movement came from, so a later
-- ingestion run would re-create every already-ingested movement as new. The
-- movements themselves survive. Only runs on an explicit `migrate down`.
ALTER TABLE movements
    DROP INDEX uq_mail_source,
    DROP COLUMN mail_message_id,
    DROP COLUMN mail_uid;
