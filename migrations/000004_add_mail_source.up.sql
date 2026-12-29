-- ------------------------------------------------------------
-- movements: mail provenance
-- Records which email a movement was ingested from, so a re-run can tell an
-- already-processed message from a new one. Both columns stay NULL for the
-- movements a user enters by hand, which is every movement that exists today.
--
-- The unique key carries user_id on purpose. A mail_uid is an IMAP UID, which
-- is assigned per mailbox: message number 1 of one inbox and message number 1
-- of another are both UID 1. Keying on (mail_uid, mail_message_id) alone would
-- let a second user's mailbox collide with the first's, and the ingestion would
-- skip their messages as duplicates — losing movements silently, which is the
-- worst way for this to fail. Scoping the key to the owner keeps each mailbox
-- in its own namespace.
--
-- MySQL does not enforce uniqueness across rows whose key columns are NULL, so
-- hand-entered movements never collide with each other. This migration only
-- adds columns; it rewrites no existing row.
-- ------------------------------------------------------------
ALTER TABLE movements
    ADD COLUMN mail_uid        BIGINT UNSIGNED  NULL AFTER hour,
    ADD COLUMN mail_message_id VARCHAR(255)     NULL AFTER mail_uid,
    ADD UNIQUE KEY uq_mail_source (user_id, mail_uid, mail_message_id);
