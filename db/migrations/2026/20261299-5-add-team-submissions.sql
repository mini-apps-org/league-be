-- Each team's submitted version of a team night (internal/matches/README.md, Part 2). In-progress
-- drafts stay on the phone; the backend keeps none.
--
-- A scorekeeper holds one player match, so the five matches can be scored on five phones.
-- When a player match ends, its scorekeeper sends the finished result and racks here. The
-- captain reviews all five and submits, which sets submitted_at.
--
-- A submission waits here until it is verified; only the agreed version is copied into
-- player_matches and player_matches_racks. The submission tables mirror those two column for
-- column: a change to a column on one changes the other in the same migration.
--
-- 000001-init.sql has the tables for a fresh database; this brings an existing one up to
-- date, and changes nothing on a database just built from init.

BEGIN;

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
	innings                   SMALLINT    CHECK (innings >= 0),
	home_def_shots            SMALLINT    NOT NULL DEFAULT 0 CHECK (home_def_shots >= 0),
	away_def_shots            SMALLINT    NOT NULL DEFAULT 0 CHECK (away_def_shots >= 0),
	home_points               SMALLINT    NOT NULL DEFAULT 0,
	away_points               SMALLINT    NOT NULL DEFAULT 0,
	-- The scorekeeper who sent this result, and when.
	entered_by                TEXT        REFERENCES users (id) ON DELETE SET NULL,
	updated_at                TIMESTAMPTZ NOT NULL DEFAULT now(),

	PRIMARY KEY (team_match_submission_id, match_order)
);

CREATE TABLE IF NOT EXISTS team_match_submission_player_matches_racks (
	team_match_submission_id  UUID      NOT NULL,
	match_order               SMALLINT  NOT NULL,
	rack_no                   SMALLINT  NOT NULL CHECK (rack_no > 0),
	breaker_side              TEXT      NOT NULL CHECK (breaker_side IN ('HOME', 'AWAY')),
	winner_side               TEXT      NOT NULL CHECK (winner_side IN ('HOME', 'AWAY')),
	innings                   SMALLINT  NOT NULL DEFAULT 0 CHECK (innings >= 0),
	home_def_shots            SMALLINT  NOT NULL DEFAULT 0 CHECK (home_def_shots >= 0),
	away_def_shots            SMALLINT  NOT NULL DEFAULT 0 CHECK (away_def_shots >= 0),

	PRIMARY KEY (team_match_submission_id, match_order, rack_no),
	CONSTRAINT team_match_submission_player_matches_racks_player_match_fkey
		FOREIGN KEY (team_match_submission_id, match_order)
		REFERENCES team_match_submission_player_matches (team_match_submission_id, match_order)
);

COMMIT;
