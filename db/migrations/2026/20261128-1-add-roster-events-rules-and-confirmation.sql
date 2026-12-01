-- Roster change log and per-division roster rules. A roster is confirmed while its latest
-- log row is CONFIRMED.
--
-- Brings an existing database to what 000001-init.sql defines for divisions,
-- division_teams and team_roster_events. Every step checks first: a no-op on a database
-- just built from init, and safe to run twice.

BEGIN;

-- NULL means no rule (20261201-2 then sets the player range).
ALTER TABLE divisions ADD COLUMN IF NOT EXISTS roster_min_players     SMALLINT CHECK (roster_min_players > 0);
ALTER TABLE divisions ADD COLUMN IF NOT EXISTS roster_max_players     SMALLINT CHECK (roster_max_players > 0);
-- An earlier copy of this file added a roster skill-level cap, not used yet.
ALTER TABLE divisions DROP COLUMN IF EXISTS roster_skill_level_cap;

-- A database that ran an earlier copy of this file stamped confirmations on division_teams;
-- the change log records them now.
ALTER TABLE division_teams DROP COLUMN IF EXISTS roster_confirmed_at;
ALTER TABLE division_teams DROP COLUMN IF EXISTS roster_confirmed_by;

CREATE TABLE IF NOT EXISTS team_roster_events (
	id               UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	division_id      UUID        NOT NULL,
	team_id          UUID        NOT NULL,
	player_id        UUID,  -- NULL for CONFIRMED
	event_type       TEXT        NOT NULL,  -- ADDED, REMOVED, TRANSFERRED_IN, TRANSFERRED_OUT, CONFIRMED
	changed_by       TEXT,
	-- TRANSFERRED_OUT: the team the player went to; TRANSFERRED_IN: the team they came from.
	transfer_team_id UUID,
	created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

	CONSTRAINT team_roster_events_division_team_fkey
		FOREIGN KEY (division_id, team_id) REFERENCES division_teams (division_id, team_id),
	CONSTRAINT team_roster_events_player_id_fkey
		FOREIGN KEY (player_id) REFERENCES players (id),
);

-- An earlier copy of this file created related_team_id and an event_type CHECK.
DO $$
BEGIN
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_name = 'team_roster_events' AND column_name = 'related_team_id'
	) THEN
		ALTER TABLE team_roster_events RENAME COLUMN related_team_id TO transfer_team_id;
	END IF;
END
$$;

ALTER TABLE team_roster_events DROP CONSTRAINT IF EXISTS team_roster_events_event_type_check;

COMMIT;
