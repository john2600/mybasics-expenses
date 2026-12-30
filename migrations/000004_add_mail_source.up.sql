-- ------------------------------------------------------------
-- movements: mail provenance
-- Records which email a movement was ingested from, so a re-run can tell an
-- already-processed message from a new one. Both columns stay NULL for the
-- movements a user enters by hand.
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
-- hand-entered movements never collide with each other.
--
-- Why this migration is written defensively
-- -----------------------------------------
-- The two columns and an earlier, *unscoped* uq_mail_source were applied to the
-- local database by hand, outside golang-migrate, before this migration existed
-- — schema_migrations was left at 3 while the table already carried them. So
-- this has to produce the same end state from either starting point:
--
--   * a fresh database (migrations 1-3 only): add both columns and the key;
--   * the hand-patched one: leave the columns alone, replace the key.
--
-- MySQL has no ADD COLUMN IF NOT EXISTS, hence the information_schema checks and
-- the prepared statements. Adding user_id makes the key strictly less
-- restrictive than the old one, so it can never fail on existing duplicates.
--
-- Nothing here rewrites a row.
-- ------------------------------------------------------------

SET @schema := DATABASE();

-- mail_uid ---------------------------------------------------------------
SET @exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = @schema AND table_name = 'movements' AND column_name = 'mail_uid'
);
SET @sql := IF(@exists = 0,
    'ALTER TABLE movements ADD COLUMN mail_uid BIGINT UNSIGNED NULL AFTER hour',
    'DO 0');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

-- mail_message_id --------------------------------------------------------
SET @exists := (
    SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = @schema AND table_name = 'movements' AND column_name = 'mail_message_id'
);
SET @sql := IF(@exists = 0,
    'ALTER TABLE movements ADD COLUMN mail_message_id VARCHAR(255) NULL AFTER mail_uid',
    'DO 0');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

-- Drop whatever uq_mail_source is there now, so the scoped one can replace it.
SET @exists := (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = @schema AND table_name = 'movements' AND index_name = 'uq_mail_source'
);
SET @sql := IF(@exists > 0,
    'ALTER TABLE movements DROP INDEX uq_mail_source',
    'DO 0');
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

-- The owner-scoped key.
ALTER TABLE movements
    ADD UNIQUE KEY uq_mail_source (user_id, mail_uid, mail_message_id);
