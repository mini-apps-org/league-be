-- Adds what 20261128-1 left out, as 000001-init.sql has it: the changed_by foreign key and
-- history index on team_roster_events, and the divisions roster range check. Safe to run twice.

BEGIN;

-- A changed_by whose account was deleted before the key existed; ON DELETE SET NULL would
-- have cleared it.
UPDATE team_roster_events e SET changed_by = NULL
WHERE e.changed_by IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = e.changed_by);

-- ADD CONSTRAINT has no IF NOT EXISTS.
DO $$
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'team_roster_events_changed_by_fkey') THEN
		ALTER TABLE team_roster_events ADD CONSTRAINT team_roster_events_changed_by_fkey
			FOREIGN KEY (changed_by) REFERENCES users (id) ON DELETE SET NULL;
	END IF;

	IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'divisions_roster_min_max_check') THEN
		ALTER TABLE divisions ADD CONSTRAINT divisions_roster_min_max_check
			CHECK (roster_min_players IS NULL OR roster_max_players IS NULL OR roster_min_players <= roster_max_players);
	END IF;
END
$$;

CREATE INDEX IF NOT EXISTS team_roster_events_division_id_team_id_created_at_idx
	ON team_roster_events (division_id, team_id, created_at DESC, id DESC);

COMMIT;
