-- A team belongs to one division for good; next season is a new team. Rosters, their log and
-- fixtures reference the team's (id, division_id), and division_teams goes. Safe to run twice.

BEGIN;

-- Target of the foreign keys below. ADD CONSTRAINT has no IF NOT EXISTS.
DO $$
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'teams_id_division_id_key') THEN
		ALTER TABLE teams ADD CONSTRAINT teams_id_division_id_key UNIQUE (id, division_id);
	END IF;
END
$$;

-- Runs only while division_teams exists. The foreign keys keep their names: the code maps them.
DO $$
DECLARE
	strays TEXT;
BEGIN
	IF to_regclass('division_teams') IS NULL THEN
		RETURN;
	END IF;

	-- A team entered in another division can't keep it: move its players and fixtures to a team
	-- in that division first.
	SELECT string_agg(format('team %s in division %s', dt.team_id, dt.division_id), '; ')
	INTO strays
	FROM division_teams dt
	JOIN teams t ON t.id = dt.team_id
	WHERE dt.division_id <> t.division_id;

	IF strays IS NOT NULL THEN
		RAISE EXCEPTION 'teams entered in a division other than their own: %', strays;
	END IF;

	ALTER TABLE team_rosters DROP CONSTRAINT IF EXISTS team_rosters_division_team_fkey;
	ALTER TABLE team_rosters ADD CONSTRAINT team_rosters_division_team_fkey
		FOREIGN KEY (team_id, division_id) REFERENCES teams (id, division_id);

	ALTER TABLE team_roster_events DROP CONSTRAINT IF EXISTS team_roster_events_division_team_fkey;
	ALTER TABLE team_roster_events ADD CONSTRAINT team_roster_events_division_team_fkey
		FOREIGN KEY (team_id, division_id) REFERENCES teams (id, division_id);

	ALTER TABLE team_matches DROP CONSTRAINT IF EXISTS team_matches_home_division_team_fkey;
	ALTER TABLE team_matches ADD CONSTRAINT team_matches_home_division_team_fkey
		FOREIGN KEY (home_team_id, division_id) REFERENCES teams (id, division_id);

	ALTER TABLE team_matches DROP CONSTRAINT IF EXISTS team_matches_away_division_team_fkey;
	ALTER TABLE team_matches ADD CONSTRAINT team_matches_away_division_team_fkey
		FOREIGN KEY (away_team_id, division_id) REFERENCES teams (id, division_id);

	DROP TABLE division_teams;
END
$$;

COMMIT;
