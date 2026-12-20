-- player_matches.status moves to the scorekeeping flow (internal/matches/README.md, Part 2).
-- A row is created by the put-up Confirm with both players, so it starts IN_PROGRESS:
--
--   IN_PROGRESS  both players are up, with their skill levels and races; teams score it
--   PUBLISHED    the League Operator copied the agreed result in
--
-- Values are validated by the API, like team_matches.status, so the old CHECK goes.
-- first_put_up moves to HOME / AWAY like every other side column. 20261220-3 renames it to
-- first_put_up_side, and runs first on every `make migrate`, so this upper-cases whichever
-- name the table has.
--
-- Safe to run twice: the UPDATEs match nothing the second time.

BEGIN;

ALTER TABLE player_matches DROP CONSTRAINT IF EXISTS player_matches_status_check;

UPDATE player_matches SET status = 'PUBLISHED' WHERE status = 'complete';
UPDATE player_matches SET status = 'IN_PROGRESS' WHERE status = 'pending';

DO $$
DECLARE
	side_column TEXT;
BEGIN
	SELECT column_name INTO side_column
	FROM information_schema.columns
	WHERE table_schema = 'public' AND table_name = 'player_matches'
	  AND column_name IN ('first_put_up', 'first_put_up_side');

	IF side_column IS NOT NULL THEN
		EXECUTE format('UPDATE player_matches SET %1$I = upper(%1$I) WHERE %1$I <> upper(%1$I)', side_column);
	END IF;
END
$$;

ALTER TABLE player_matches ALTER COLUMN status SET DEFAULT 'IN_PROGRESS';

COMMIT;
