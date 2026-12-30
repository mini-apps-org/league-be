-- When each team's version of a player match was first sent. updated_at moves on every re-send;
-- created_at stays, as the submission upsert leaves it out of its DO UPDATE SET.
--
-- Rows sent before this migration have no first-send time, so they take updated_at, their last
-- send: the closest time known.
--
-- Re-runnable: the column is added without a default first, so the backfill matches only rows
-- still NULL, then gets its default and NOT NULL. A second run, or a database just built from
-- 000001-init.sql, changes nothing.

BEGIN;

ALTER TABLE IF EXISTS team_match_submission_player_matches
	ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ;

UPDATE team_match_submission_player_matches
SET created_at = updated_at
WHERE created_at IS NULL;

ALTER TABLE IF EXISTS team_match_submission_player_matches
	ALTER COLUMN created_at SET DEFAULT now(),
	ALTER COLUMN created_at SET NOT NULL;

COMMIT;
