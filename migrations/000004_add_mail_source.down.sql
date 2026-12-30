-- Reverse of 000004_add_mail_source.up.sql. DESTRUCTIVE — dropping the columns
-- discards the record of which email each movement came from, so a later
-- ingestion run would re-create every already-ingested movement as new. On the
-- local database that is 635 rows. The movements themselves survive.
--
-- Note that this returns the table to the state migration 000001 leaves, not to
-- whatever a hand-patched database had before 000004 ran: if the columns existed
-- outside golang-migrate, going down removes them too.
--
-- Only runs on an explicit `migrate down`.
ALTER TABLE movements
    DROP INDEX uq_mail_source,
    DROP COLUMN mail_message_id,
    DROP COLUMN mail_uid;
