-- The published result of a night:
--   team_matches.home_bonus_points / away_bonus_points: +1 each when both teams' scorecards
--     agree, written when the second captain submits.
--   team_matches.home_points / away_points: kept by trigger as the player matches' points plus
--     the team's bonus.
--   team_matches.published_at: when the League Operator published the night.
--   player_matches.lag_winner_side: copied from the chosen submission at publish.
--
-- Re-runnable: ADD COLUMN IF NOT EXISTS, CREATE OR REPLACE FUNCTION and DROP TRIGGER IF EXISTS
-- change nothing on a second run, or on a database just built from 000001-init.sql.

BEGIN;

ALTER TABLE IF EXISTS player_matches
	ADD COLUMN IF NOT EXISTS lag_winner_side TEXT CHECK (lag_winner_side IN ('HOME', 'AWAY'));

ALTER TABLE IF EXISTS team_matches
	ADD COLUMN IF NOT EXISTS home_bonus_points SMALLINT NOT NULL DEFAULT 0 CHECK (home_bonus_points >= 0),
	ADD COLUMN IF NOT EXISTS away_bonus_points SMALLINT NOT NULL DEFAULT 0 CHECK (away_bonus_points >= 0),
	ADD COLUMN IF NOT EXISTS published_at      TIMESTAMPTZ;

CREATE OR REPLACE FUNCTION sum_team_match_points() RETURNS TRIGGER AS $$
DECLARE
	team_match_ids UUID[];
BEGIN
	IF TG_OP IN ('UPDATE', 'DELETE') THEN
		team_match_ids := team_match_ids || OLD.team_match_id;
	END IF;
	IF TG_OP IN ('INSERT', 'UPDATE') THEN
		team_match_ids := team_match_ids || NEW.team_match_id;
	END IF;

	UPDATE team_matches
	SET home_points = totals.home_points + team_matches.home_bonus_points,
	    away_points = totals.away_points + team_matches.away_bonus_points
	FROM (
		SELECT team_matches.id AS team_match_id,
		       COALESCE(SUM(player_matches.home_points), 0) AS home_points,
		       COALESCE(SUM(player_matches.away_points), 0) AS away_points
		FROM team_matches
		LEFT JOIN player_matches ON player_matches.team_match_id = team_matches.id
		WHERE team_matches.id = ANY (team_match_ids)
		GROUP BY team_matches.id
	) AS totals
	WHERE team_matches.id = totals.team_match_id;

	RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS player_matches_sum_team_match_points ON player_matches;
CREATE TRIGGER player_matches_sum_team_match_points
	AFTER INSERT OR DELETE OR UPDATE OF home_points, away_points, team_match_id
	ON player_matches
	FOR EACH ROW EXECUTE FUNCTION sum_team_match_points();

-- Bring the team points of rows written before the trigger in line; a second run matches
-- nothing.
UPDATE team_matches
SET home_points = totals.home_points, away_points = totals.away_points
FROM (
	SELECT team_matches.id AS team_match_id,
	       COALESCE(SUM(player_matches.home_points), 0) + team_matches.home_bonus_points AS home_points,
	       COALESCE(SUM(player_matches.away_points), 0) + team_matches.away_bonus_points AS away_points
	FROM team_matches
	LEFT JOIN player_matches ON player_matches.team_match_id = team_matches.id
	GROUP BY team_matches.id
) AS totals
WHERE team_matches.id = totals.team_match_id
  AND (team_matches.home_points, team_matches.away_points) IS DISTINCT FROM (totals.home_points, totals.away_points);

COMMIT;
