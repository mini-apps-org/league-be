-- The official racks of one player match, one row per rack. Filled when the League Operator
-- publishes a team night, copied from the verified team submission.
--
-- 000001-init.sql has the table for a fresh database; this brings an existing one up to
-- date, and changes nothing on a database just built from init.

BEGIN;

CREATE TABLE IF NOT EXISTS player_matches_racks (
	id               UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
	player_match_id  UUID        NOT NULL REFERENCES player_matches (id),
	rack_no          SMALLINT    NOT NULL CHECK (rack_no > 0),
	breaker_side     TEXT        NOT NULL CHECK (breaker_side IN ('HOME', 'AWAY')),
	winner_side      TEXT        NOT NULL CHECK (winner_side IN ('HOME', 'AWAY')),
	innings          SMALLINT    NOT NULL DEFAULT 0 CHECK (innings >= 0),
	home_def_shots   SMALLINT    NOT NULL DEFAULT 0 CHECK (home_def_shots >= 0),
	away_def_shots   SMALLINT    NOT NULL DEFAULT 0 CHECK (away_def_shots >= 0),
	created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

	CONSTRAINT player_matches_racks_player_match_id_rack_no_key UNIQUE (player_match_id, rack_no)
);

COMMIT;
