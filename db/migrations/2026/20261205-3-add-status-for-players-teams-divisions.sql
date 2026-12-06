-- Adds status (default 'ACTIVE') to players, teams and divisions, as 000001-init.sql has it.
-- The allowed values, ACTIVE and INACTIVE, are validated by the API, not by a CHECK.
-- INACTIVE keeps a row listed but out of use; it is not a delete, which stays is_deleted.
-- league_sessions keeps its own status (DRAFT … CANCELLED).
--
-- Existing rows become ACTIVE through the default. A no-op on a database built from the
-- current 000001-init.sql, and safe to run twice.

BEGIN;

ALTER TABLE players   ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'ACTIVE';
ALTER TABLE teams     ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'ACTIVE';
ALTER TABLE divisions ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'ACTIVE';

-- A first draft of this file added these checks; a database that ran it drops them here.
ALTER TABLE players   DROP CONSTRAINT IF EXISTS players_status_check;
ALTER TABLE teams     DROP CONSTRAINT IF EXISTS teams_status_check;
ALTER TABLE divisions DROP CONSTRAINT IF EXISTS divisions_status_check;

COMMIT;
