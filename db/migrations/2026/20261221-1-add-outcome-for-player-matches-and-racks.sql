-- How each player match ended (PLAYED, FORFEIT_HOME, FORFEIT_AWAY) on the agreed result, as
-- team_match_submission_player_matches already has it, and how each rack ended (MAKE_8,
-- BREAK_AND_RUN, EIGHT_ON_BREAK, EARLY_8, SCRATCH_ON_8, WRONG_POCKET_8) on the agreed racks and
-- each team's submitted copy. Values are validated by the API.
--
-- Re-runnable: ADD COLUMN IF NOT EXISTS changes nothing on a second run, or on a database
-- just built from 000001-init.sql.

BEGIN;

ALTER TABLE IF EXISTS player_matches
	ADD COLUMN IF NOT EXISTS outcome TEXT NOT NULL DEFAULT 'PLAYED';

ALTER TABLE IF EXISTS player_matches_racks
	ADD COLUMN IF NOT EXISTS outcome TEXT;

ALTER TABLE IF EXISTS team_match_submission_player_matches_racks
	ADD COLUMN IF NOT EXISTS outcome TEXT;

COMMIT;
