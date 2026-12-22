-- The last player match reset back to put-up (which match, by which team, when), so the other
-- team's phone can say who reset it. And the one replay request of the night: the player who
-- already played and is asked to play Match replay_request_match_order too, and their answer.
--
-- Re-runnable: ADD COLUMN IF NOT EXISTS changes nothing on a second run, or on a database
-- just built from 000001-init.sql.

BEGIN;

ALTER TABLE IF EXISTS team_matches
	ADD COLUMN IF NOT EXISTS last_reset_match_order    SMALLINT CHECK (last_reset_match_order BETWEEN 1 AND 5),
	ADD COLUMN IF NOT EXISTS last_reset_team_id        UUID REFERENCES teams (id),
	ADD COLUMN IF NOT EXISTS last_reset_at             TIMESTAMPTZ,

COMMIT;
