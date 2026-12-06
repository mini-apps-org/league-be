-- Adds divisions.play_day, the league night as an ISO weekday (1 = Monday … 7 = Sunday), as
-- 000001-init.sql has it. Existing divisions get NULL until an operator sets it.
--
-- A no-op on a database built from the current 000001-init.sql, and safe to run twice.

BEGIN;

ALTER TABLE divisions ADD COLUMN IF NOT EXISTS play_day SMALLINT;

-- ADD CONSTRAINT has no IF NOT EXISTS.
DO $$
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'divisions_play_day_check') THEN
		ALTER TABLE divisions ADD CONSTRAINT divisions_play_day_check
			CHECK (play_day BETWEEN 1 AND 7);
	END IF;
END
$$;

COMMIT;
