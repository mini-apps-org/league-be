-- team_matches.status moves to upper-case values for the scorekeeping flow
-- (internal/matches/README.md):
--
--   SCHEDULED             the fixture exists; nothing played yet (the default)
--   IN_PROGRESS           the first put-up is saved
--   PENDING_VERIFICATION  both teams have submitted; waiting for the League Operator
--   PUBLISHED             the agreed result is in player_matches; standings count it
--
-- Values are validated by the API, like teams.status and players.status. 'submitted' was
-- never written by the code; any such row becomes PUBLISHED, its results being final.
--
-- Safe to run twice: the UPDATEs match nothing the second time.

BEGIN;

UPDATE team_matches SET status = 'SCHEDULED' WHERE status = 'scheduled';
UPDATE team_matches SET status = 'PUBLISHED' WHERE status = 'submitted';

ALTER TABLE team_matches ALTER COLUMN status SET DEFAULT 'SCHEDULED';

COMMIT;
