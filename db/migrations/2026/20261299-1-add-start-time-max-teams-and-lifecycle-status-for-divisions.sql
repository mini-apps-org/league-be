-- Divisions get the settings the admin Divisions screens show, as 000001-init.sql has them:
--
--   start_time  when matches start on play_day, league-local ("Tuesdays at 19:30"). A TIME,
--               not a timestamp: it repeats every week. Fixtures keep their own instant in
--               team_matches.scheduled_at. Needs play_day (divisions_start_time_play_day_check).
--   max_teams   how many teams the division takes; NULL means no limit set.
--   status      DRAFT, OPEN, IN_PLAY or COMPLETED replace ACTIVE / INACTIVE: ACTIVE becomes
--               IN_PLAY, INACTIVE becomes COMPLETED, and a new division starts as DRAFT.
--
-- 20261299-2 (play_day) and 20261299-3 (status) sort after this file, so a database that has
-- not run them yet gets both columns here first. They stay no-ops afterwards: each adds its
-- column only when missing. The first draft of 20261299-3 added divisions_status_check
-- (ACTIVE, INACTIVE only), which would reject the new values, so it is dropped here as well.
--
-- Safe to run twice: columns and constraints are added only when missing, and the status
-- UPDATE matches nothing once no division is ACTIVE or INACTIVE.

BEGIN;

ALTER TABLE divisions ADD COLUMN IF NOT EXISTS play_day SMALLINT;
ALTER TABLE divisions ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'ACTIVE';
ALTER TABLE divisions DROP CONSTRAINT IF EXISTS divisions_status_check;

ALTER TABLE divisions ADD COLUMN IF NOT EXISTS start_time TIME;
ALTER TABLE divisions ADD COLUMN IF NOT EXISTS max_teams SMALLINT;

-- ADD CONSTRAINT has no IF NOT EXISTS.
DO $$
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'divisions_max_teams_check') THEN
		ALTER TABLE divisions ADD CONSTRAINT divisions_max_teams_check
			CHECK (max_teams > 0);
	END IF;

	IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'divisions_start_time_play_day_check') THEN
		ALTER TABLE divisions ADD CONSTRAINT divisions_start_time_play_day_check
			CHECK (start_time IS NULL OR play_day IS NOT NULL);
	END IF;
END
$$;

UPDATE divisions
SET status = CASE status WHEN 'ACTIVE' THEN 'IN_PLAY' ELSE 'COMPLETED' END
WHERE status IN ('ACTIVE', 'INACTIVE');

ALTER TABLE divisions ALTER COLUMN status SET DEFAULT 'DRAFT';

COMMIT;
