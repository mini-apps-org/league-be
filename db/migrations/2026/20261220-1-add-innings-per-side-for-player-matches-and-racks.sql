-- Innings per player, next to the shared innings count: on each player match and each rack,
-- for the agreed result and for each team's submitted copy (the submission tables mirror
-- player_matches and player_matches_racks column for column).
--
-- "20261220" sorts before the 20261299 files that create player_matches_racks (-2) and the
-- submission tables (-5). On a database older than those, ALTER TABLE IF EXISTS skips the
-- missing table, and the next `make migrate` (which re-runs every file) adds the columns.
--
-- Re-runnable: ADD COLUMN IF NOT EXISTS changes nothing on a second run, or on a database
-- just built from 000001-init.sql.

BEGIN;

ALTER TABLE IF EXISTS player_matches
	ADD COLUMN IF NOT EXISTS home_innings SMALLINT NOT NULL DEFAULT 0 CHECK (home_innings >= 0),
	ADD COLUMN IF NOT EXISTS away_innings SMALLINT NOT NULL DEFAULT 0 CHECK (away_innings >= 0);

ALTER TABLE IF EXISTS player_matches_racks
	ADD COLUMN IF NOT EXISTS home_innings SMALLINT NOT NULL DEFAULT 0 CHECK (home_innings >= 0),
	ADD COLUMN IF NOT EXISTS away_innings SMALLINT NOT NULL DEFAULT 0 CHECK (away_innings >= 0);

ALTER TABLE IF EXISTS team_match_submission_player_matches
	ADD COLUMN IF NOT EXISTS home_innings SMALLINT NOT NULL DEFAULT 0 CHECK (home_innings >= 0),
	ADD COLUMN IF NOT EXISTS away_innings SMALLINT NOT NULL DEFAULT 0 CHECK (away_innings >= 0);

ALTER TABLE IF EXISTS team_match_submission_player_matches_racks
	ADD COLUMN IF NOT EXISTS home_innings SMALLINT NOT NULL DEFAULT 0 CHECK (home_innings >= 0),
	ADD COLUMN IF NOT EXISTS away_innings SMALLINT NOT NULL DEFAULT 0 CHECK (away_innings >= 0);

COMMIT;
