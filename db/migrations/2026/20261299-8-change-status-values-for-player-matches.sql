-- player_matches.status moves to the scorekeeping flow (internal/matches/README.md, Part 2).
-- A row is created by the put-up Confirm with both players, so it starts IN_PROGRESS:
--
--   IN_PROGRESS  both players are up, with their skill levels and races; teams score it
--   PUBLISHED    the League Operator copied the agreed result in
--
-- Values are validated by the API, like team_matches.status, so the old CHECK goes.
-- first_put_up moves to HOME / AWAY like every other side column.
--
-- Safe to run twice: the UPDATEs match nothing the second time.

BEGIN;

ALTER TABLE player_matches DROP CONSTRAINT IF EXISTS player_matches_status_check;

UPDATE player_matches SET status = 'PUBLISHED' WHERE status = 'complete';
UPDATE player_matches SET status = 'IN_PROGRESS' WHERE status = 'pending';

UPDATE player_matches SET first_put_up = upper(first_put_up) WHERE first_put_up <> upper(first_put_up);

ALTER TABLE player_matches ALTER COLUMN status SET DEFAULT 'IN_PROGRESS';

COMMIT;
