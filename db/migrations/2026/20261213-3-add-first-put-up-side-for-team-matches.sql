-- Who puts up first in Match 1 of a team night, chosen by the coin flip on the phone. The coin
-- result itself is not kept. Matches 2..5 alternate, so they are derived, not stored.
--
-- 000001-init.sql has the columns and the check for a fresh database; this brings an existing
-- one up to date, and changes nothing on a database just built from init.

BEGIN;

ALTER TABLE team_matches
	ADD COLUMN IF NOT EXISTS first_put_up_side TEXT
		CHECK (first_put_up_side IN ('HOME', 'AWAY')),
	ADD COLUMN IF NOT EXISTS first_put_up_set_by TEXT REFERENCES users (id) ON DELETE SET NULL,
	ADD COLUMN IF NOT EXISTS first_put_up_set_at TIMESTAMPTZ;

-- Both set together or neither. ADD CONSTRAINT has no IF NOT EXISTS, so check first.
DO $$
BEGIN
	IF NOT EXISTS (
		SELECT 1 FROM pg_constraint WHERE conname = 'team_matches_first_put_up_complete_check'
	) THEN
		ALTER TABLE team_matches ADD CONSTRAINT team_matches_first_put_up_complete_check
			CHECK ((first_put_up_side IS NULL) = (first_put_up_set_at IS NULL));
	END IF;
END
$$;

COMMIT;
