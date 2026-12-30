-- Drops the trigger that kept team_matches.home_points / away_points (20261223-2). The publish
-- now sums them itself: matches.UpdateTeamMatchPublished sets each total to the player matches'
-- points plus the bonus, in the statement that moves the play day to PUBLISHED.
--
-- A play day not yet published held its bonus in home_points / away_points (the trigger added
-- it at the second submit). The totals now stay 0 until the publish, so those are reset; a
-- published play day keeps its totals, which the trigger had already summed.
--
-- Re-runnable: DROP … IF EXISTS changes nothing on a second run, or on a database just built
-- from 000001-init.sql, and the reset then matches no row.

BEGIN;

DROP TRIGGER IF EXISTS player_matches_sum_team_match_points ON player_matches;
DROP FUNCTION IF EXISTS sum_team_match_points();

UPDATE team_matches
SET home_points = 0,
    away_points = 0
WHERE status <> 'PUBLISHED'
  AND (home_points, away_points) <> (0, 0);

COMMIT;
