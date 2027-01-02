-- Required for uuid_generate_v4().
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

BEGIN;


-- -----------------------------------------------------------------------------
-- League structure
-- -----------------------------------------------------------------------------

-- User identity is managed by the Google login upsert.
-- id is TEXT holding a uuid_generate_v4() value, so auth.User.ID and auth.Session.UserID
-- are Go strings. Every FK into this table is therefore TEXT too — a BIGINT one cannot be
-- created at all ("incompatible types: bigint and text").
CREATE TABLE IF NOT EXISTS users (
	id              TEXT        PRIMARY KEY DEFAULT uuid_generate_v4(),
	google_sub      TEXT        NOT NULL UNIQUE,  -- Google login upsert key
	email           TEXT        NOT NULL,
	email_verified  BOOLEAN     NOT NULL DEFAULT false,
	name            TEXT        NOT NULL,
	avatar_url      TEXT        NOT NULL DEFAULT '',
	hd              TEXT,                         -- Google Workspace domain
	created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
	last_login_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Server-side sessions expire by absolute age and inactivity.
CREATE TABLE IF NOT EXISTS users_sessions (
	id            TEXT        PRIMARY KEY DEFAULT uuid_generate_v4(),
	user_id       TEXT        NOT NULL REFERENCES users (id),
	created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
	last_seen_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One session per user: auth.ReplaceSession upserts with ON CONFLICT (user_id), which
-- Postgres rejects unless user_id has a unique index. Also serves the logout-everywhere
-- and session-expiry lookups.
CREATE UNIQUE INDEX IF NOT EXISTS users_sessions_user_id_key ON users_sessions (user_id);

-- Hierarchy: League -> Season -> Division -> Team -> Roster.
-- Timezone controls league-local scheduling and season boundaries.
CREATE TABLE IF NOT EXISTS leagues (
	id             UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	name           TEXT        NOT NULL,
	description    TEXT,
	location       TEXT,
	contact_email  TEXT,
	contact_phone  TEXT,
	timezone       TEXT        NOT NULL DEFAULT 'UTC',
	status         TEXT        NOT NULL DEFAULT 'ACTIVE'
		CHECK (status IN ('ACTIVE', 'INACTIVE', 'ARCHIVED')),
	created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Maps users to the leagues they operate; RBAC defines permissions,
-- while this table defines their league scope.
CREATE TABLE IF NOT EXISTS league_operators (
	league_id   UUID        NOT NULL REFERENCES leagues (id),
	user_id     TEXT        NOT NULL REFERENCES users (id),
	granted_by  TEXT        REFERENCES users (id),  -- audit trail
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

	PRIMARY KEY (league_id, user_id)
);

-- Supports reverse lookups by user.
CREATE INDEX IF NOT EXISTS league_operators_user_id_idx ON league_operators (user_id);

CREATE TABLE IF NOT EXISTS league_sessions (
	id          UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	league_id   UUID        NOT NULL REFERENCES leagues (id),
	name        TEXT        NOT NULL,  -- e.g. 'Fall 2026'
	session_type  TEXT      NOT NULL
		CHECK (session_type IN ('SPRING', 'SUMMER', 'FALL')),
	session_year  SMALLINT  NOT NULL,  -- Explicit because seasons may cross calendar years
	starts_on   DATE        NOT NULL,
	ends_on     DATE        NOT NULL,
	status      TEXT        NOT NULL DEFAULT 'DRAFT'
		CHECK (status IN ('DRAFT', 'IN_PROGRESS', 'COMPLETE', 'CANCELLED')),
	is_active   BOOLEAN     NOT NULL DEFAULT false,
	-- A soft-deleted session is hidden from every read and never active; its name stays taken.
	is_deleted  BOOLEAN     NOT NULL DEFAULT false,
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

	UNIQUE (league_id, name),
	CHECK (ends_on >= starts_on)
);

-- The API deactivates the league's other sessions in the same transaction first,
-- so this only fires on a bug or a manual write.
CREATE UNIQUE INDEX IF NOT EXISTS league_sessions_one_active_per_league
	ON league_sessions (league_id) WHERE is_active;

CREATE TABLE IF NOT EXISTS divisions (
	id               UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	session_id       UUID        NOT NULL REFERENCES league_sessions (id),
	name             TEXT        NOT NULL,             -- e.g. '8-Ball Open'
	format           TEXT        NOT NULL DEFAULT '8-ball',
	skill_level_cap  SMALLINT    NOT NULL DEFAULT 23,  -- 23-Rule
	-- Roster player range, checked on join (max) and on confirm (min); default 2-8.
	roster_min_players      SMALLINT NOT NULL DEFAULT 2 CHECK (roster_min_players > 0),
	roster_max_players      SMALLINT NOT NULL DEFAULT 8 CHECK (roster_max_players > 0),
	-- The league night: ISO weekday, 1 = Monday … 7 = Sunday. NULL until an operator sets it;
	-- a player may not be on two active teams whose divisions share a play day.
	play_day         SMALLINT
		CONSTRAINT divisions_play_day_check CHECK (play_day BETWEEN 1 AND 7),
	-- When matches start on play_day, in league-local time (leagues.timezone). It repeats
	-- every week of the session, so it is a TIME; each fixture's own instant is
	-- team_matches.scheduled_at.
	start_time       TIME,
	-- How many teams the division takes. NULL: no limit set.
	max_teams        SMALLINT
		CONSTRAINT divisions_max_teams_check CHECK (max_teams > 0),
	-- What a team gets for a bye, prefilled by the API from format. NULL: not decided.
	bye_points       SMALLINT
		CONSTRAINT divisions_bye_points_check CHECK (bye_points >= 0),
	-- DRAFT, OPEN (taking teams), IN_PLAY or COMPLETED, validated by the API. Not a delete.
	status           TEXT        NOT NULL DEFAULT 'DRAFT',
	-- DELETE /divisions sets it; DELETE /divisions/permanent removes only a row already marked.
	is_deleted       BOOLEAN     NOT NULL DEFAULT false,
	created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

	UNIQUE (session_id, name),
	CONSTRAINT divisions_roster_min_max_check
		CHECK (roster_min_players IS NULL OR roster_max_players IS NULL OR roster_min_players <= roster_max_players),
	-- A start time means nothing without the night it starts on.
	CONSTRAINT divisions_start_time_play_day_check
		CHECK (start_time IS NULL OR play_day IS NOT NULL)
);

CREATE TABLE IF NOT EXISTS venues (
	id          UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	league_id   UUID        REFERENCES leagues (id) ON DELETE SET NULL,
	name        TEXT        NOT NULL,
	address     TEXT,
	-- How many matches fit in one night, across divisions. NULL: not checked.
	matches_per_night  SMALLINT  CHECK (matches_per_night > 0),
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One counter per month of sign-ups, for next_member_id(). A table rather than a SEQUENCE:
-- it restarts every month, and a rolled-back insert gives its number back.
CREATE TABLE IF NOT EXISTS member_id_sequences (
	year_month  CHAR(4)  PRIMARY KEY,  -- YYMM
	last_value  INTEGER  NOT NULL
		CONSTRAINT member_id_sequences_last_value_check CHECK (last_value BETWEEN 1 AND 9999)
);

-- The next member id, YYMM then the 4-digit order of sign-up that month: 26120004. The
-- upsert locks the month's counter row until commit, so concurrent sign-ups never share a
-- number. The month is the active league's, so a late sign-up is not dated by UTC. The
-- 10 000th sign-up of a month fails member_id_sequences_last_value_check.
CREATE OR REPLACE FUNCTION next_member_id() RETURNS TEXT
LANGUAGE sql VOLATILE AS $$
	INSERT INTO member_id_sequences (year_month, last_value)
	VALUES (
		to_char(now() AT TIME ZONE COALESCE(
			(SELECT timezone FROM leagues WHERE status = 'ACTIVE' ORDER BY created_at LIMIT 1),
			'UTC'), 'YYMM'),
		1)
	ON CONFLICT (year_month) DO UPDATE SET last_value = member_id_sequences.last_value + 1
	RETURNING year_month || lpad(last_value::text, 4, '0');
$$;

CREATE TABLE IF NOT EXISTS players (
	id           UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	-- Optional account link; most players never sign in.
	user_id      TEXT        UNIQUE REFERENCES users (id) ON DELETE SET NULL,
	-- Membership id, generated on insert. '' only for players created before the generator
	-- and not yet given one. Unique once set, through players_member_id_key below rather than
	-- a UNIQUE here, which would allow one '' only.
	member_id    TEXT        NOT NULL DEFAULT next_member_id(),
	full_name    TEXT        NOT NULL,
	skill_level  SMALLINT    NOT NULL DEFAULT 3 CHECK (skill_level BETWEEN 2 AND 7),
	is_paid      BOOLEAN     NOT NULL DEFAULT false,  -- Captains may add only paid members
	-- ACTIVE or INACTIVE, validated by the API. INACTIVE: kept and listed, but not in use.
	-- Not a delete.
	status       TEXT        NOT NULL DEFAULT 'ACTIVE',
	-- A soft-deleted player is hidden from every read; their member_id stays taken.
	is_deleted   BOOLEAN     NOT NULL DEFAULT false,
	created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Any number of players may lack a member id (''); a set one is never reused.
CREATE UNIQUE INDEX IF NOT EXISTS players_member_id_key
	ON players (member_id) WHERE member_id <> '';

CREATE TABLE IF NOT EXISTS teams (
	id                 UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	division_id        UUID        NOT NULL REFERENCES divisions (id),
	team_code          TEXT        NOT NULL,  -- External team code, XXyyA
	name               TEXT        NOT NULL,
	captain_player_id  UUID        REFERENCES players (id),
	venue_id           UUID        REFERENCES venues (id) ON DELETE SET NULL,
	-- ACTIVE or INACTIVE, validated by the API. INACTIVE: kept and listed, but not in use.
	-- Not a delete.
	status             TEXT        NOT NULL DEFAULT 'ACTIVE',
  is_deleted         BOOLEAN NOT NULL DEFAULT false,
	created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),

	-- Named so a database created here and one migrated by 20261122-4 agree; the code maps
	-- this name to a 409.
	CONSTRAINT teams_division_id_team_code_key UNIQUE (division_id, team_code),
	-- A team belongs to one division; rosters, their log and fixtures reference
	-- (id, division_id).
	CONSTRAINT teams_id_division_id_key UNIQUE (id, division_id)
);

-- Historical roster membership of a team within a division. Transfers close the old row
-- and create a new one, preserving match history.
CREATE TABLE IF NOT EXISTS team_rosters (
	id           UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	division_id  UUID        NOT NULL,
	team_id      UUID        NOT NULL,
	player_id    UUID        NOT NULL REFERENCES players (id),
	joined_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
	left_at      TIMESTAMPTZ,  -- NULL means currently active
	created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),

	CONSTRAINT team_rosters_division_team_fkey
		FOREIGN KEY (team_id, division_id) REFERENCES teams (id, division_id),
	UNIQUE (team_id, player_id, joined_at),
	CHECK (left_at IS NULL OR left_at > joined_at)
);

-- One active team per player per division, enforced here rather than by a check-then-insert.
CREATE UNIQUE INDEX IF NOT EXISTS team_rosters_player_id_division_id_active_key
	ON team_rosters (player_id, division_id) WHERE left_at IS NULL;

-- Supports lookups of a team's current players in a division.
CREATE INDEX IF NOT EXISTS team_rosters_division_id_team_id_active_idx
	ON team_rosters (division_id, team_id) WHERE left_at IS NULL;

-- Append-only log of who changed a roster and when. No ON DELETE (database.md §11): a hard
-- delete removes these rows first. transfer_team_id has no foreign key, so deleting that
-- team keeps this team's history.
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
		FOREIGN KEY (team_id, division_id) REFERENCES teams (id, division_id),
	CONSTRAINT team_roster_events_player_id_fkey
		FOREIGN KEY (player_id) REFERENCES players (id),
	CONSTRAINT team_roster_events_changed_by_fkey
		FOREIGN KEY (changed_by) REFERENCES users (id) ON DELETE SET NULL
);

-- A team's history, newest first.
CREATE INDEX IF NOT EXISTS team_roster_events_division_id_team_id_created_at_idx
	ON team_roster_events (division_id, team_id, created_at DESC, id DESC);

-- Audit trail for skill-level changes.
CREATE TABLE IF NOT EXISTS skill_level_history (
	id               BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	player_id        UUID        NOT NULL REFERENCES players (id),
	old_skill_level  SMALLINT    NOT NULL,
	new_skill_level  SMALLINT    NOT NULL CHECK (new_skill_level BETWEEN 2 AND 7),
	reason           TEXT,
	changed_by       TEXT        REFERENCES users (id),
	changed_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);


-- -----------------------------------------------------------------------------
-- Rules data
-- -----------------------------------------------------------------------------

-- APA Equalizer lookup: race_a and race_b are games required by each player.
CREATE TABLE IF NOT EXISTS race_chart (
	skill_level_a  SMALLINT NOT NULL CHECK (skill_level_a BETWEEN 2 AND 7),
	skill_level_b  SMALLINT NOT NULL CHECK (skill_level_b BETWEEN 2 AND 7),
	race_a         SMALLINT NOT NULL,
	race_b         SMALLINT NOT NULL,

	PRIMARY KEY (skill_level_a, skill_level_b)
);

-- Race values are symmetric: (a,b) -> (x,y) implies (b,a) -> (y,x).
INSERT INTO race_chart (skill_level_a, skill_level_b, race_a, race_b) VALUES
	(2, 2, 2, 2), (2, 3, 2, 3), (2, 4, 2, 4), (2, 5, 2, 5), (2, 6, 2, 6), (2, 7, 2, 7),
	(3, 2, 3, 2), (3, 3, 2, 2), (3, 4, 2, 3), (3, 5, 2, 4), (3, 6, 2, 5), (3, 7, 2, 6),
	(4, 2, 4, 2), (4, 3, 3, 2), (4, 4, 3, 3), (4, 5, 3, 4), (4, 6, 3, 5), (4, 7, 2, 5),
	(5, 2, 5, 2), (5, 3, 4, 2), (5, 4, 4, 3), (5, 5, 4, 4), (5, 6, 4, 5), (5, 7, 3, 5),
	(6, 2, 6, 2), (6, 3, 5, 2), (6, 4, 5, 3), (6, 5, 5, 4), (6, 6, 5, 5), (6, 7, 4, 5),
	(7, 2, 7, 2), (7, 3, 6, 2), (7, 4, 5, 2), (7, 5, 5, 3), (7, 6, 5, 4), (7, 7, 5, 5)
ON CONFLICT (skill_level_a, skill_level_b) DO NOTHING;


-- -----------------------------------------------------------------------------
-- Schedules
-- -----------------------------------------------------------------------------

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
	-- {team id: venue id or null}. NULL: not recorded, so a new venue can't be noticed.
	team_venue_ids   JSONB,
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


-- -----------------------------------------------------------------------------
-- Matches
-- -----------------------------------------------------------------------------

-- One row per team night, consisting of five player matches.
CREATE TABLE IF NOT EXISTS team_matches (
	id            UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	division_id   UUID        NOT NULL REFERENCES divisions (id),
	week_no       SMALLINT    NOT NULL,
	home_team_id  UUID        NOT NULL REFERENCES teams (id),
	away_team_id  UUID        REFERENCES teams (id),  -- NULL: the home team has a bye
	venue_id      UUID        REFERENCES venues (id),
	scheduled_at  TIMESTAMPTZ NOT NULL,
	-- The first published date and time; a move never changes it.
	original_scheduled_at  TIMESTAMPTZ,
	-- DRAFT, SCHEDULED, BYE, IN_PROGRESS, PENDING_VERIFICATION or PUBLISHED, validated by the
	-- API. A DRAFT is never shown to players.
	status        VARCHAR(20) NOT NULL DEFAULT 'SCHEDULED',
	-- The player matches' points plus the bonus, summed by matches.UpdateTeamMatchPublished in the
	-- publish transaction. 0 until PUBLISHED.
	home_points   SMALLINT    NOT NULL DEFAULT 0,
	away_points   SMALLINT    NOT NULL DEFAULT 0,
	-- +1 each when both teams' scorecards agree, written when the second captain submits.
	home_bonus_points  SMALLINT  NOT NULL DEFAULT 0 CHECK (home_bonus_points >= 0),
	away_bonus_points  SMALLINT  NOT NULL DEFAULT 0 CHECK (away_bonus_points >= 0),
	published_at       TIMESTAMPTZ,  -- When the League Operator published the result
	submitted_by  TEXT        REFERENCES users (id),
	submitted_at  TIMESTAMPTZ,
	-- Who puts up first in Match 1, chosen by the coin flip on the phone; the coin result is
	-- not kept. Matches 2..5 alternate, so they are derived, not stored.
	first_put_up_side    TEXT        CHECK (first_put_up_side IN ('HOME', 'AWAY')),
	first_put_up_set_by  TEXT        REFERENCES users (id) ON DELETE SET NULL,
	first_put_up_set_at  TIMESTAMPTZ,
	-- The put-up lease: who is putting up on their phone, until when. Free once it runs out.
	put_up_locked_by     TEXT        REFERENCES users (id) ON DELETE SET NULL,
	put_up_locked_until  TIMESTAMPTZ,
	-- The last player match reset back to put-up, so the other team's phone can say who did.
	last_reset_match_order  SMALLINT    CHECK (last_reset_match_order BETWEEN 1 AND 5),
	last_reset_team_id      UUID        REFERENCES teams (id),
	last_reset_at           TIMESTAMPTZ,
	created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),

	CONSTRAINT team_matches_first_put_up_complete_check
		CHECK ((first_put_up_side IS NULL) = (first_put_up_set_at IS NULL)),
	-- Deleting the holder's account clears only put_up_locked_by; the lease then runs out.
	CONSTRAINT team_matches_put_up_lock_complete_check
		CHECK (put_up_locked_by IS NULL OR put_up_locked_until IS NOT NULL),
	-- Both teams must be in the match's division. No ON DELETE: a team with a fixture stays.
	CONSTRAINT team_matches_home_division_team_fkey
		FOREIGN KEY (home_team_id, division_id) REFERENCES teams (id, division_id),
	CONSTRAINT team_matches_away_division_team_fkey
		FOREIGN KEY (away_team_id, division_id) REFERENCES teams (id, division_id),
	CONSTRAINT team_matches_bye_check CHECK (
		(away_team_id IS NOT NULL OR status IN ('DRAFT', 'BYE'))
		AND (status <> 'BYE' OR away_team_id IS NULL)
	),
	CHECK (home_team_id <> away_team_id)
);

CREATE INDEX IF NOT EXISTS team_matches_division_id_week_no_idx
	ON team_matches (division_id, week_no);

-- Venue capacity counts matches per venue and night, across divisions.
CREATE INDEX IF NOT EXISTS team_matches_venue_id_scheduled_at_idx
	ON team_matches (venue_id, scheduled_at) WHERE venue_id IS NOT NULL;

-- One player against one player, Match 1..5 of a team night: the official, published result.
-- Snapshot skill levels and race values at put-up to preserve match history.
CREATE TABLE IF NOT EXISTS player_matches (
	id                UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	team_match_id     UUID        NOT NULL REFERENCES team_matches (id),
	match_order       SMALLINT    NOT NULL CHECK (match_order BETWEEN 1 AND 5),
	first_put_up_side TEXT        NOT NULL,  -- HOME or AWAY, from team_matches' put-up order
	home_player_id    UUID        REFERENCES players (id),
	away_player_id    UUID        REFERENCES players (id),
	home_skill_level  SMALLINT,
	away_skill_level  SMALLINT,
	home_race         SMALLINT,
	away_race         SMALLINT,
	home_games        SMALLINT    NOT NULL DEFAULT 0 CHECK (home_games >= 0),
	away_games        SMALLINT    NOT NULL DEFAULT 0 CHECK (away_games >= 0),
	total_innings     SMALLINT    CHECK (total_innings >= 0),
	home_innings      SMALLINT    NOT NULL DEFAULT 0 CHECK (home_innings >= 0),
	away_innings      SMALLINT    NOT NULL DEFAULT 0 CHECK (away_innings >= 0),
	home_def_shots    SMALLINT    NOT NULL DEFAULT 0 CHECK (home_def_shots >= 0),
	away_def_shots    SMALLINT    NOT NULL DEFAULT 0 CHECK (away_def_shots >= 0),
	home_timeouts     SMALLINT    NOT NULL DEFAULT 0 CHECK (home_timeouts >= 0),
	away_timeouts     SMALLINT    NOT NULL DEFAULT 0 CHECK (away_timeouts >= 0),
	home_points       SMALLINT    NOT NULL DEFAULT 0,
	away_points       SMALLINT    NOT NULL DEFAULT 0,
	lag_winner_side   TEXT        CHECK (lag_winner_side IN ('HOME', 'AWAY')),
	-- IN_PROGRESS (created by the put-up Confirm) or PUBLISHED, validated by the API.
	status            TEXT        NOT NULL DEFAULT 'IN_PROGRESS',
	-- PLAYED, FORFEIT_HOME or FORFEIT_AWAY (that team forfeited), validated by the API.
	outcome           TEXT        NOT NULL DEFAULT 'PLAYED',
	entered_by        TEXT        REFERENCES users (id),
	updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),

	UNIQUE (team_match_id, match_order)
);

CREATE INDEX IF NOT EXISTS player_matches_home_player_id_idx
	ON player_matches (home_player_id);

CREATE INDEX IF NOT EXISTS player_matches_away_player_id_idx
	ON player_matches (away_player_id);

-- A player who already played tonight, asked to play Match match_order too because the team is
-- short of players, and their answer. One row per player per match; the player match itself
-- does not exist until the put-up Confirm.
CREATE TABLE IF NOT EXISTS team_match_replay_requests (
	id             UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	team_match_id  UUID        NOT NULL REFERENCES team_matches (id),
	match_order    SMALLINT    NOT NULL CHECK (match_order BETWEEN 1 AND 5),
	player_id      UUID        NOT NULL REFERENCES players (id),
	-- PENDING, AGREED or DECLINED, validated by the API.
	status         TEXT        NOT NULL DEFAULT 'PENDING',
	requested_by   TEXT        REFERENCES users (id) ON DELETE SET NULL,
	answered_at    TIMESTAMPTZ,
	created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),

	-- Asking the same player again for the same match reopens their row.
	CONSTRAINT team_match_replay_requests_match_order_player_id_key
		UNIQUE (team_match_id, match_order, player_id)
);

-- The official racks of one player match, copied from the verified team submission.
CREATE TABLE IF NOT EXISTS player_matches_racks (
	id               UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	player_match_id  UUID        NOT NULL REFERENCES player_matches (id),
	rack_no          SMALLINT    NOT NULL CHECK (rack_no > 0),
	breaker_side     TEXT        NOT NULL CHECK (breaker_side IN ('HOME', 'AWAY')),
	winner_side      TEXT        NOT NULL CHECK (winner_side IN ('HOME', 'AWAY')),
	-- How the rack ended (MAKE_8, BREAK_AND_RUN, …), validated by the API.
	outcome          TEXT,
	total_innings    SMALLINT    NOT NULL DEFAULT 0 CHECK (total_innings >= 0),
	home_innings     SMALLINT    NOT NULL DEFAULT 0 CHECK (home_innings >= 0),
	away_innings     SMALLINT    NOT NULL DEFAULT 0 CHECK (away_innings >= 0),
	home_def_shots   SMALLINT    NOT NULL DEFAULT 0 CHECK (home_def_shots >= 0),
	away_def_shots   SMALLINT    NOT NULL DEFAULT 0 CHECK (away_def_shots >= 0),
	created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

	CONSTRAINT player_matches_racks_player_match_id_rack_no_key UNIQUE (player_match_id, rack_no)
);


-- -----------------------------------------------------------------------------
-- Scorekeeping (internal/matches/README.md)
-- -----------------------------------------------------------------------------

-- Who may score each player match for each team (match_order 1..5). version is a fencing
-- token: +1 on every handover, and the scorekeeper's writes send it, so a phone that lost
-- control is rejected. The backend scores from no draft: on RELEASE the draft waits in
-- handoff_draft for the new scorekeeper's phone, and stays there as a snapshot of the handover.
CREATE TABLE IF NOT EXISTS team_match_scorekeepers (
	team_match_id        UUID        NOT NULL REFERENCES team_matches (id),
	team_id              UUID        NOT NULL REFERENCES teams (id),
	match_order          SMALLINT    NOT NULL CHECK (match_order BETWEEN 1 AND 5),
	scorekeeper_user_id  TEXT        NOT NULL REFERENCES users (id),
	version              INTEGER     NOT NULL DEFAULT 1 CHECK (version > 0),
	claimed_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
	last_seen_at         TIMESTAMPTZ NOT NULL DEFAULT now(),

	PRIMARY KEY (team_match_id, team_id, match_order)
);

CREATE TABLE IF NOT EXISTS team_match_takeover_requests (
	id                      UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	team_match_id           UUID        NOT NULL REFERENCES team_matches (id),
	team_id                 UUID        NOT NULL REFERENCES teams (id),
	match_order             SMALLINT    NOT NULL CHECK (match_order BETWEEN 1 AND 5),
	requested_by            TEXT        NOT NULL REFERENCES users (id),
	-- The scorekeeper version this request wants to replace; a stale request cannot win.
	from_version            INTEGER     NOT NULL,
	-- PENDING, RELEASED, DECLINED, AUTO_GRANTED or CANCELLED, validated by the API.
	status                  TEXT        NOT NULL DEFAULT 'PENDING',
	expires_at              TIMESTAMPTZ NOT NULL,  -- created_at + 20 s
	resolved_by             TEXT        REFERENCES users (id) ON DELETE SET NULL,
	resolved_at             TIMESTAMPTZ,
	handoff_draft           JSONB,
	handoff_schema_version  SMALLINT,
	handoff_delivered_at    TIMESTAMPTZ,
	created_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- At most one open request per player match per team.
CREATE UNIQUE INDEX IF NOT EXISTS team_match_takeover_requests_pending_key
	ON team_match_takeover_requests (team_match_id, team_id, match_order) WHERE status = 'PENDING';

-- One team's submitted version of the night, waiting to be verified. Each player match's
-- scorekeeper sends its finished result; the captain then submits. Only the agreed version
-- is copied into player_matches and player_matches_racks. The submission tables mirror those
-- two column for column: a change to a column on one changes the other in the same migration.
CREATE TABLE IF NOT EXISTS team_match_submissions (
	id             UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	team_match_id  UUID        NOT NULL REFERENCES team_matches (id),
	team_id        UUID        NOT NULL REFERENCES teams (id),
	-- NULL until the team taps Submit; player matches can be sent before that.
	submitted_by   TEXT        REFERENCES users (id) ON DELETE SET NULL,
	submitted_at   TIMESTAMPTZ,
	-- Set on both submissions once both teams have submitted; then nothing can be replaced.
	is_locked      BOOLEAN     NOT NULL DEFAULT false,
	created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),

	CONSTRAINT team_match_submissions_team_match_id_team_id_key UNIQUE (team_match_id, team_id)
);

CREATE TABLE IF NOT EXISTS team_match_submission_player_matches (
	id                        UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	team_match_submission_id  UUID        NOT NULL REFERENCES team_match_submissions (id),
	match_order               SMALLINT    NOT NULL CHECK (match_order BETWEEN 1 AND 5),
	-- PLAYED, FORFEIT_HOME or FORFEIT_AWAY, validated by the API.
	outcome                   TEXT        NOT NULL DEFAULT 'PLAYED',
	lag_winner_side           TEXT        CHECK (lag_winner_side IN ('HOME', 'AWAY')),
	home_player_id            UUID        REFERENCES players (id),
	away_player_id            UUID        REFERENCES players (id),
	home_skill_level          SMALLINT,
	away_skill_level          SMALLINT,
	home_race                 SMALLINT,
	away_race                 SMALLINT,
	home_games                SMALLINT    NOT NULL DEFAULT 0 CHECK (home_games >= 0),
	away_games                SMALLINT    NOT NULL DEFAULT 0 CHECK (away_games >= 0),
	total_innings             SMALLINT    CHECK (total_innings >= 0),
	home_innings              SMALLINT    NOT NULL DEFAULT 0 CHECK (home_innings >= 0),
	away_innings              SMALLINT    NOT NULL DEFAULT 0 CHECK (away_innings >= 0),
	home_def_shots            SMALLINT    NOT NULL DEFAULT 0 CHECK (home_def_shots >= 0),
	away_def_shots            SMALLINT    NOT NULL DEFAULT 0 CHECK (away_def_shots >= 0),
	home_timeouts             SMALLINT    NOT NULL DEFAULT 0 CHECK (home_timeouts >= 0),
	away_timeouts             SMALLINT    NOT NULL DEFAULT 0 CHECK (away_timeouts >= 0),
	home_points               SMALLINT    NOT NULL DEFAULT 0,
	away_points               SMALLINT    NOT NULL DEFAULT 0,
	-- The scorekeeper who sent this result; when it was first sent, and last sent.
	entered_by                TEXT        REFERENCES users (id) ON DELETE SET NULL,
	created_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at                TIMESTAMPTZ NOT NULL DEFAULT now(),

	-- The upsert in matches.UpsertSubmissionPlayerMatch conflicts on this key.
	CONSTRAINT team_match_submission_player_matches_match_order_key UNIQUE (team_match_submission_id, match_order)
);

CREATE TABLE IF NOT EXISTS team_match_submission_player_matches_racks (
	id                                     UUID      PRIMARY KEY DEFAULT uuid_generate_v4(),
	team_match_submission_player_match_id  UUID      NOT NULL,
	rack_no                                SMALLINT  NOT NULL CHECK (rack_no > 0),
	breaker_side                           TEXT      NOT NULL CHECK (breaker_side IN ('HOME', 'AWAY')),
	winner_side                            TEXT      NOT NULL CHECK (winner_side IN ('HOME', 'AWAY')),
	outcome                                TEXT,
	total_innings                          SMALLINT  NOT NULL DEFAULT 0 CHECK (total_innings >= 0),
	home_innings                           SMALLINT  NOT NULL DEFAULT 0 CHECK (home_innings >= 0),
	away_innings                           SMALLINT  NOT NULL DEFAULT 0 CHECK (away_innings >= 0),
	home_def_shots                         SMALLINT  NOT NULL DEFAULT 0 CHECK (home_def_shots >= 0),
	away_def_shots                         SMALLINT  NOT NULL DEFAULT 0 CHECK (away_def_shots >= 0),

	CONSTRAINT team_match_submission_player_matches_racks_player_match_fkey
		FOREIGN KEY (team_match_submission_player_match_id)
		REFERENCES team_match_submission_player_matches (id),
	CONSTRAINT team_match_submission_player_matches_racks_rack_no_key
		UNIQUE (team_match_submission_player_match_id, rack_no)
);


-- -----------------------------------------------------------------------------
-- Aggregates
-- -----------------------------------------------------------------------------

-- Denormalised rollup of player_matches, one row per player per division, which
-- is what the roster screen reads. Counters are INTEGER rather than the SMALLINT used
-- for per-match values: these are season sums, and a rollup is where a silent overflow
-- would do the most damage.
CREATE TABLE IF NOT EXISTS players_stats (
	player_id        UUID        NOT NULL REFERENCES players (id),
	division_id      UUID        NOT NULL REFERENCES divisions (id),
	matches_played   INTEGER     NOT NULL DEFAULT 0 CHECK (matches_played >= 0),
	matches_won      INTEGER     NOT NULL DEFAULT 0 CHECK (matches_won >= 0),
	total_points     INTEGER     NOT NULL DEFAULT 0 CHECK (total_points >= 0),
	games_won        INTEGER     NOT NULL DEFAULT 0 CHECK (games_won >= 0),
	games_lost       INTEGER     NOT NULL DEFAULT 0 CHECK (games_lost >= 0),
	innings          INTEGER     NOT NULL DEFAULT 0 CHECK (innings >= 0),
	defensive_shots  INTEGER     NOT NULL DEFAULT 0 CHECK (defensive_shots >= 0),
	shutouts         INTEGER     NOT NULL DEFAULT 0 CHECK (shutouts >= 0),
	last_played_at   TIMESTAMPTZ,  -- NULL before first match
	updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

	PRIMARY KEY (player_id, division_id),

	-- Cross-column invariants: these are what catch a broken recompute, since every
	-- counter above would still pass its own >= 0 check.
	CHECK (matches_won <= matches_played),
	CHECK (shutouts <= matches_won)
);

-- Supports statistics lookups by division.
CREATE INDEX IF NOT EXISTS players_stats_division_id_idx
	ON players_stats (division_id);


-- -----------------------------------------------------------------------------
-- Authorization (RBAC)
-- -----------------------------------------------------------------------------

-- Role and permission codes are authorization contracts: never rename them.
-- Display names can change freely.
CREATE TABLE IF NOT EXISTS roles (
	id           UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	code         VARCHAR(50) NOT NULL UNIQUE,
	name         TEXT        NOT NULL,
	description  TEXT,
	-- A soft-deleted role grants nothing: every permission lookup joins roles on NOT is_deleted.
	is_deleted   BOOLEAN     NOT NULL DEFAULT false,
	created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS permissions (
	id           UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	code         VARCHAR(100) NOT NULL UNIQUE,
	name         TEXT        NOT NULL,
	description  TEXT,
	created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- No cascade: a role or permission is deleted only after its grants here, so a permission
-- check never reads a grant to a row that is gone.
CREATE TABLE IF NOT EXISTS roles_permissions (
	role_id        UUID        NOT NULL REFERENCES roles (id),
	permission_id  UUID        NOT NULL REFERENCES permissions (id),
	created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),

	PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE IF NOT EXISTS users_roles (
	user_id     TEXT        NOT NULL REFERENCES users (id),
	role_id     UUID        NOT NULL REFERENCES roles (id),
	granted_by  TEXT        REFERENCES users (id),  -- audit trail
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

	PRIMARY KEY (user_id, role_id)
);

-- Supports reverse lookups by permission and role.
CREATE INDEX IF NOT EXISTS roles_permissions_permission_id_idx
	ON roles_permissions (permission_id);

CREATE INDEX IF NOT EXISTS users_roles_role_id_idx
	ON users_roles (role_id);


-- -----------------------------------------------------------------------------
-- Authorization seed data
-- -----------------------------------------------------------------------------

INSERT INTO roles (code, name, description) VALUES
	('PLAYER',           'Player',                  'Reads the divisions and players they play against.'),
	('CAPTAIN',          'Team Captain',            'Runs a team: puts players up and enters scores for their own team nights.'),
	('SUPER_ADMIN',      'Super Admin',             'Manages the whole platform, across every league.')
ON CONFLICT (code) DO NOTHING;

-- Permission codes follow [entity].[action] and are authorization contracts.
-- Keep the full catalog here; use dedicated codes for non-CRUD operations.
INSERT INTO permissions (code, name, description) VALUES
	('league.read',               'View leagues',          'See a league and its settings.'),
	('league.create',             'Create leagues',        'Create a new league.'),
	('league.update',             'Update leagues',        'Edit league settings, contact details and timezone.'),
	('league.delete',             'Delete leagues',        'Archive or remove a league.'),

	('session.read',              'View sessions',         'See the sessions in a league and their dates.'),
	('session.create',            'Create sessions',       'Open a new session in a league.'),
	('session.update',            'Update sessions',       'Edit session dates, type and status.'),
	('session.delete',            'Delete sessions',       'Remove a session.'),

	('division.read',             'View divisions',        'See the divisions in a session and their formats.'),
	('division.create',           'Create divisions',      'Add a division to a session.'),
	('division.update',           'Update divisions',      'Edit division format, match day and skill-level cap.'),
	('division.delete',           'Delete divisions',      'Remove a division from a session.'),

	('venue.read',                'View venues',           'See the host locations a league plays at.'),
	('venue.create',              'Create venues',         'Add a host location.'),
	('venue.update',              'Update venues',         'Edit the name and address of a host location.'),
	('venue.delete',              'Delete venues',         'Remove a host location.'),

	('team.read',                 'View teams',            'See the teams in a division.'),
	('team.create',               'Create teams',          'Register a team into a division.'),
	('team.update',               'Update teams',          'Edit team name, number, captain and home room.'),
	('team.delete',               'Delete teams',          'Remove a team from a division.'),

	('player.read',               'View players',          'See player profiles and skill levels.'),
	('player.create',             'Create players',        'Register a new player.'),
	('player.update',             'Update players',        'Edit player profiles and membership details.'),
	('player.delete',             'Delete players',        'Remove a player record.'),
	('player.change_skill_level', 'Change a skill level',  'Adjust a skill level and write the history row.'),

	('roster.read',               'View rosters',          'See which players are on a team.'),
	('roster.create',             'Create rosters',        'Add a player to a team roster.'),
	('roster.update',             'Update rosters',        'Edit a roster entry.'),
	('roster.delete',             'Delete rosters',        'Remove a player from a roster.'),

	('match.read',                'View matches',          'See team matches, their put-up order, scorekeeper, team submissions and results.'),
	('match.create',              'Create matches',        'Schedule a team match; claim scoring for a team and request a take-over.'),
	('match.update',              'Update matches',        'Put players up, set the first put-up, answer or cancel a take-over, save the draft and submit the team scorecard.'),
	('match.delete',              'Delete matches',        'Remove a scheduled match, or clear a first put-up saved by mistake.'),

	('schedule.read',             'View schedules',        'See draft and published schedules, their checks and change log.'),
	('schedule.create',           'Create schedules',      'Add a match, preview and apply a rebuild or a team change.'),
	('schedule.update',           'Update schedules',      'Generate, publish, move matches and set no-play nights.'),
	('schedule.delete',           'Delete schedules',      'Discard a draft or delete a match.'),

	('user.read',                 'View users',            'See the accounts that can sign in.'),
	('user.create',               'Create users',          'Create an account outside the Google sign-in flow.'),
	('user.update',               'Update users',          'Edit an account.'),
	('user.delete',               'Delete users',          'Remove an account.'),

	('role.read',                 'View roles',            'See roles and the permissions they grant.'),
	('role.create',               'Create roles',          'Define a new role.'),
	('role.update',               'Update roles',          'Change which permissions a role grants.'),
	('role.delete',               'Delete roles',          'Remove a role.')
ON CONFLICT (code) DO NOTHING;


-- SUPER_ADMIN receives all permissions; rerun this grant after adding permissions.
-- Every seed INSERT is ON CONFLICT DO NOTHING, so this whole file is re-runnable.
INSERT INTO roles_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.code = 'SUPER_ADMIN'
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- All signed-in player roles can read the league structure.
INSERT INTO roles_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON p.code IN (
	'league.read', 'session.read', 'division.read', 'venue.read',
	'team.read', 'player.read', 'roster.read', 'match.read')
WHERE r.code IN ('PLAYER', 'CAPTAIN')
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- Explicit code-based grants keep the role-permission matrix reviewable.
INSERT INTO roles_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
JOIN permissions p ON (r.code, p.code) IN (
	('CAPTAIN', 'roster.create'),
	('CAPTAIN', 'roster.update'),
	('CAPTAIN', 'roster.delete'),
	('CAPTAIN', 'match.create'),
	('CAPTAIN', 'match.update'),
	-- Any player on a team may keep score or take over (internal/matches/README.md).
	('PLAYER',  'match.create'),
	('PLAYER',  'match.update')
)
ON CONFLICT (role_id, permission_id) DO NOTHING;

COMMIT;
