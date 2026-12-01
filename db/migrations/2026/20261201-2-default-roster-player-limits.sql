-- Every division gets a roster player range, 2 to 8 unless set per division; the columns
-- become NOT NULL. Safe to run twice: once NOT NULL, the UPDATEs match nothing.

BEGIN;

ALTER TABLE divisions ALTER COLUMN roster_min_players SET DEFAULT 2;
ALTER TABLE divisions ALTER COLUMN roster_max_players SET DEFAULT 8;

-- A division with only one bound set keeps it, so divisions_roster_min_max_check holds.
UPDATE divisions SET roster_min_players = LEAST(2, roster_max_players)
WHERE roster_min_players IS NULL AND roster_max_players IS NOT NULL;

UPDATE divisions SET roster_max_players = GREATEST(8, roster_min_players)
WHERE roster_max_players IS NULL AND roster_min_players IS NOT NULL;

UPDATE divisions SET roster_min_players = 2, roster_max_players = 8
WHERE roster_min_players IS NULL AND roster_max_players IS NULL;

ALTER TABLE divisions ALTER COLUMN roster_min_players SET NOT NULL;
ALTER TABLE divisions ALTER COLUMN roster_max_players SET NOT NULL;

COMMIT;
