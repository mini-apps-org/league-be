-- Each team's venue when the draft was generated, to notice a later change: the draft's home
-- matches stay at the old venue, so it must be regenerated before it is published.
--
-- Nothing is backfilled: the venues an existing draft was generated with are not known. NULL
-- skips the check until the draft is regenerated.

BEGIN;

ALTER TABLE division_schedules ADD COLUMN IF NOT EXISTS team_venue_ids JSONB;

COMMIT;
