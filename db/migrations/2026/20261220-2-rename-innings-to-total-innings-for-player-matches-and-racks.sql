-- innings becomes total_innings on each player match and each rack, for the agreed result
-- and for each team's submitted copy, so the shared count reads apart from home_innings and
-- away_innings (20261220-1).
--
-- "20261220" sorts before the 20261299 files that create player_matches (-1),
-- player_matches_racks (-2) and the submission tables (-5). On a database older than those,
-- the loop skips the missing table, the 20261299 file creates it with innings, and the next
-- `make migrate` (which re-runs every file) renames it.
--
-- Re-runnable: a table that already has total_innings, or no innings, is left alone. The
-- CHECK constraint follows the column; only its generated name keeps "innings".

BEGIN;

DO $$
DECLARE
	target_table TEXT;
BEGIN
	FOREACH target_table IN ARRAY ARRAY[
		'player_matches',
		'player_matches_racks',
		'team_match_submission_player_matches',
		'team_match_submission_player_matches_racks'
	] LOOP
		IF EXISTS (
			SELECT 1 FROM information_schema.columns AS c
			WHERE c.table_schema = 'public' AND c.table_name = target_table AND c.column_name = 'innings'
		) THEN
			EXECUTE format('ALTER TABLE %I RENAME COLUMN innings TO total_innings', target_table);
		END IF;
	END LOOP;
END
$$;

COMMIT;
