-- player_matches.first_put_up becomes first_put_up_side, the name team_matches already uses
-- for the same HOME / AWAY value.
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
