-- Soft delete for divisions: DELETE /divisions sets is_deleted instead of removing the row,
-- and DELETE /divisions/permanent removes only a division already marked. A soft-deleted
-- division keeps its name, so it never names two divisions of a session while the first
-- still exists.
--
-- 000001-init.sql has the column for a fresh database; this brings an existing one up to
-- date, and changes nothing on a database just built from init.

BEGIN;

ALTER TABLE divisions ADD COLUMN IF NOT EXISTS is_deleted BOOLEAN NOT NULL DEFAULT false;

COMMIT;
