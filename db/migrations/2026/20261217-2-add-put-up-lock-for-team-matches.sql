-- The put-up lease: one phone puts up both players of a match while every other phone waits.
-- Opening put-up claims the lease for a short while and the phone renews it while the screen
-- is open; Confirm releases it. A lease past put_up_locked_until is free, so a phone that
-- closes without releasing holds nobody up for long.
--
-- 000001-init.sql has the columns and the check for a fresh database; this brings an existing
-- one up to date, and changes nothing on a database just built from init.

BEGIN;

ALTER TABLE team_matches
	ADD COLUMN IF NOT EXISTS put_up_locked_by TEXT REFERENCES users (id) ON DELETE SET NULL,
	ADD COLUMN IF NOT EXISTS put_up_locked_until TIMESTAMPTZ;

-- Both set together or neither, except that deleting the holder's account clears only
-- put_up_locked_by; the lease then just runs out. ADD CONSTRAINT has no IF NOT EXISTS.
DO $$
BEGIN
	IF NOT EXISTS (
		SELECT 1 FROM pg_constraint WHERE conname = 'team_matches_put_up_lock_complete_check'
	) THEN
		ALTER TABLE team_matches ADD CONSTRAINT team_matches_put_up_lock_complete_check
			CHECK (put_up_locked_by IS NULL OR put_up_locked_until IS NOT NULL);
	END IF;
END
$$;

COMMIT;
