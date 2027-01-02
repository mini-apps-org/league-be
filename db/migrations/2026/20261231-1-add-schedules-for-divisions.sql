-- The schedule of a division: generated as a draft, checked, published, then changed.
--
--   division_schedules      one row per scheduled division: settings, state and version
--   schedule_weeks          its calendar as applied, no-play nights included
--   session_no_play_dates   nights the whole session is closed
--   division_no_play_dates  nights one division adds to, or removes from, that list
--   schedule_changes        log of changes to a published schedule
--
-- team_matches holds drafts (status DRAFT) and byes (no away team, status BYE once published).
-- The API that skips both must be deployed with this file, before any draft exists.
--
-- Divisions that already have matches get a PUBLISHED schedule, with dates read in
-- leagues.timezone: set it before running this (it defaults to 'UTC').
--
-- Re-runnable: IF NOT EXISTS, ON CONFLICT DO NOTHING and guarded backfills change nothing on a
-- second run, or on a database just built from 000001-init.sql.

BEGIN;

-- Schedule settings and state. No row: the division is not scheduled.
CREATE TABLE IF NOT EXISTS division_schedules (
	division_id      UUID        PRIMARY KEY REFERENCES divisions (id),
	-- DRAFT or PUBLISHED, validated by the API.
	status           TEXT        NOT NULL DEFAULT 'DRAFT',
	first_play_date  DATE        NOT NULL,
	night_count      SMALLINT    NOT NULL CHECK (night_count BETWEEN 1 AND 60),
	-- Copied from the division when generated, to notice a later change.
	play_day         SMALLINT    NOT NULL CHECK (play_day BETWEEN 1 AND 7),
	start_time       TIME        NOT NULL,
	seed             BIGINT      NOT NULL,
	-- +1 on every write. Clients send it back; a mismatch is a 409016.
	version          INTEGER     NOT NULL DEFAULT 1,
	published_at     TIMESTAMPTZ,
	published_by     TEXT        REFERENCES users (id) ON DELETE SET NULL,
	created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The calendar as applied. A NO_PLAY night has no week number.
CREATE TABLE IF NOT EXISTS schedule_weeks (
	id           UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	division_id  UUID        NOT NULL REFERENCES division_schedules (division_id),
	kind         TEXT        NOT NULL CHECK (kind IN ('REGULAR', 'NO_PLAY')),
	week_no      SMALLINT    CHECK (week_no > 0),
	play_date    DATE        NOT NULL,
	reason       TEXT,
	created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),

	CONSTRAINT schedule_weeks_division_id_play_date_key UNIQUE (division_id, play_date),
	CONSTRAINT schedule_weeks_kind_week_no_check CHECK ((kind = 'NO_PLAY') = (week_no IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS schedule_weeks_division_id_week_no_key
	ON schedule_weeks (division_id, week_no) WHERE week_no IS NOT NULL;

CREATE TABLE IF NOT EXISTS session_no_play_dates (
	session_id  UUID        NOT NULL REFERENCES league_sessions (id),
	play_date   DATE        NOT NULL,
	reason      TEXT        NOT NULL,
	created_by  TEXT        REFERENCES users (id) ON DELETE SET NULL,
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (session_id, play_date)
);

CREATE TABLE IF NOT EXISTS division_no_play_dates (
	division_id      UUID        NOT NULL REFERENCES divisions (id),
	play_date        DATE        NOT NULL,
	-- true: this division plays although the session is closed. false: an extra closed night.
	is_play_allowed  BOOLEAN     NOT NULL DEFAULT false,
	reason           TEXT,
	created_by       TEXT        REFERENCES users (id) ON DELETE SET NULL,
	created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (division_id, play_date),
	CONSTRAINT division_no_play_dates_reason_check CHECK (is_play_allowed OR reason IS NOT NULL)
);

-- Log of changes to a published schedule.
CREATE TABLE IF NOT EXISTS schedule_changes (
	id                   UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	division_id          UUID        NOT NULL REFERENCES division_schedules (division_id),
	-- No foreign key: the log outlives a match that a rebuild removes.
	team_match_id        UUID,
	-- PUBLISH, MATCH_UPDATE, MATCH_ADD, MATCH_DELETE, REBUILD, TEAM_LEAVE, TEAM_JOIN or
	-- TEAM_VENUE, validated by the API.
	action               TEXT        NOT NULL,
	before               JSONB,
	after                JSONB,
	reason               TEXT,
	overridden_warnings  TEXT[]      NOT NULL DEFAULT '{}',
	changed_by           TEXT        REFERENCES users (id) ON DELETE SET NULL,
	created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS schedule_changes_division_id_created_at_idx
	ON schedule_changes (division_id, created_at DESC);

ALTER TABLE venues ADD COLUMN IF NOT EXISTS matches_per_night SMALLINT CHECK (matches_per_night > 0);

ALTER TABLE team_matches ALTER COLUMN away_team_id DROP NOT NULL;
ALTER TABLE team_matches ADD COLUMN IF NOT EXISTS original_scheduled_at TIMESTAMPTZ;

DO $$
BEGIN
	-- Prefilled only when the column is new: every migration runs again on each deploy, and
	-- a value an admin cleared must stay cleared.
	IF NOT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'divisions' AND column_name = 'bye_points'
	) THEN
		ALTER TABLE divisions ADD COLUMN bye_points SMALLINT
			CONSTRAINT divisions_bye_points_check CHECK (bye_points >= 0);
		UPDATE divisions SET bye_points = CASE format WHEN '8-ball' THEN 8 WHEN '9-ball' THEN 60 END;
	END IF;

	IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'team_matches_bye_check') THEN
		ALTER TABLE team_matches ADD CONSTRAINT team_matches_bye_check CHECK (
			(away_team_id IS NOT NULL OR status IN ('DRAFT', 'BYE'))
			AND (status <> 'BYE' OR away_team_id IS NULL)
		);
	END IF;
END
$$;

-- Venue capacity counts matches per venue and night, across divisions.
CREATE INDEX IF NOT EXISTS team_matches_venue_id_scheduled_at_idx
	ON team_matches (venue_id, scheduled_at) WHERE venue_id IS NOT NULL;

-- Divisions that already have matches count as published.
UPDATE team_matches SET original_scheduled_at = scheduled_at
WHERE original_scheduled_at IS NULL AND status NOT IN ('DRAFT', 'BYE');

INSERT INTO division_schedules
	(division_id, status, first_play_date, night_count, play_day, start_time, seed, published_at)
SELECT d.id, 'PUBLISHED', m.first_date, m.nights,
	COALESCE(d.play_day, EXTRACT(ISODOW FROM m.first_date)),
	COALESCE(d.start_time, m.first_time), 0, now()
FROM divisions d
JOIN league_sessions s ON s.id = d.session_id
JOIN leagues l ON l.id = s.league_id
CROSS JOIN LATERAL (
	SELECT MIN(tm.scheduled_at AT TIME ZONE l.timezone)::date AS first_date,
		MIN(tm.scheduled_at AT TIME ZONE l.timezone)::time AS first_time,
		MAX(tm.week_no) AS nights
	FROM team_matches tm WHERE tm.division_id = d.id
) m
WHERE m.first_date IS NOT NULL
ON CONFLICT (division_id) DO NOTHING;

INSERT INTO schedule_weeks (division_id, kind, week_no, play_date)
SELECT tm.division_id, 'REGULAR', tm.week_no, MIN(tm.scheduled_at AT TIME ZONE l.timezone)::date
FROM team_matches tm
JOIN divisions d ON d.id = tm.division_id
JOIN league_sessions s ON s.id = d.session_id
JOIN leagues l ON l.id = s.league_id
WHERE NOT EXISTS (SELECT 1 FROM schedule_weeks w WHERE w.division_id = tm.division_id)
GROUP BY tm.division_id, tm.week_no, l.timezone;

INSERT INTO permissions (code, name, description) VALUES
	('schedule.read',   'View schedules',   'See draft and published schedules, their checks and change log.'),
	('schedule.create', 'Create schedules', 'Add a match, preview and apply a rebuild or a team change.'),
	('schedule.update', 'Update schedules', 'Generate, publish, move matches and set no-play nights.'),
	('schedule.delete', 'Delete schedules', 'Discard a draft or delete a match.')
ON CONFLICT (code) DO NOTHING;

INSERT INTO roles_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r JOIN permissions p ON p.code IN (
	'schedule.read', 'schedule.create', 'schedule.update', 'schedule.delete')
WHERE r.code = 'SUPER_ADMIN'
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
