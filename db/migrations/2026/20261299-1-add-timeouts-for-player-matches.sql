-- Time-outs used in the whole player match, per side: on each team's submitted copy, where the
-- scorekeeper sends them with the result, and on the agreed result (the submission tables mirror
-- player_matches column for column).
--
-- Re-runnable: ADD COLUMN IF NOT EXISTS changes nothing on a second run, or on a database
-- just built from 000001-init.sql.

BEGIN;

ALTER TABLE IF EXISTS player_matches
	ADD COLUMN IF NOT EXISTS home_timeouts SMALLINT NOT NULL DEFAULT 0 CHECK (home_timeouts >= 0),
	ADD COLUMN IF NOT EXISTS away_timeouts SMALLINT NOT NULL DEFAULT 0 CHECK (away_timeouts >= 0);

ALTER TABLE IF EXISTS team_match_submission_player_matches
	ADD COLUMN IF NOT EXISTS home_timeouts SMALLINT NOT NULL DEFAULT 0 CHECK (home_timeouts >= 0),
	ADD COLUMN IF NOT EXISTS away_timeouts SMALLINT NOT NULL DEFAULT 0 CHECK (away_timeouts >= 0);

COMMIT;
