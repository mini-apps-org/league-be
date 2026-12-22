-- The last player match reset back to put-up (which match, by which team, when), so the other
-- team's phone can say who reset it. Replay requests have their own table (20261221-3).
--
-- Re-runnable: ADD COLUMN IF NOT EXISTS changes nothing on a second run, or on a database
-- just built from 000001-init.sql.

BEGIN;

ALTER TABLE IF EXISTS team_matches
	ADD COLUMN IF NOT EXISTS last_reset_match_order    SMALLINT CHECK (last_reset_match_order BETWEEN 1 AND 5),
	ADD COLUMN IF NOT EXISTS last_reset_team_id        UUID REFERENCES teams (id),
	ADD COLUMN IF NOT EXISTS last_reset_at             TIMESTAMPTZ;

COMMIT;
