-- player_matches.first_put_up becomes first_put_up_side, the name team_matches already uses
-- for the same HOME / AWAY value.
--
-- "20261220" sorts before 20261299-1, which makes player_matches from individual_matches. On
-- a database older than that, the table is missing here, -1 brings it in with first_put_up,
-- and the next `make migrate` (which re-runs every file) renames it. 20261299-8 upper-cases
-- whichever of the two names the table has.
--
-- Re-runnable: once the column is first_put_up_side, nothing changes.

BEGIN;

DO $$
BEGIN
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'player_matches' AND column_name = 'first_put_up'
	) THEN
		ALTER TABLE player_matches RENAME COLUMN first_put_up TO first_put_up_side;
	END IF;
END
$$;

COMMIT;
