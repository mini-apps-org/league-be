-- Replay requests get their own table, one row per player asked per match, instead of one slot
-- on team_matches that each new request overwrote. Asking a second player no longer erases the
-- first one's answer, a decline is a row, and who agreed to replay which match stays on record.
-- The player match does not exist until Confirm, so the row hangs off the team match and the
-- match order. Drops the team_matches columns 20261221-2 and 20261221-3 added for the single
-- slot.
--
-- Re-runnable: CREATE … IF NOT EXISTS and DROP COLUMN IF EXISTS change nothing on a second run,
-- or on a database just built from 000001-init.sql.

BEGIN;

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

COMMIT;
