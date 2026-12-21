-- Who may score each player match for each team, and the take-over requests that move that
-- right to a teammate (internal/matches/README.md, Part 3). A scorekeeper holds one player match
-- (match_order 1..5), not the whole night.
--
-- version is a fencing token: it goes up by 1 on every handover, and the scorekeeper's
-- writes send it, so a phone that lost control is rejected. There is no device column: a user
-- has one session (users_sessions_user_id_key), so a second sign-in logs the first device out.
--
-- The backend keeps no draft. On RELEASE the old scorekeeper's phone sends its draft with the
-- answer; it waits in handoff_draft only until the new scorekeeper's phone fetches it, then is
-- cleared. An AUTO_GRANTED request carries no draft.
--
-- 000001-init.sql has the tables for a fresh database; this brings an existing one up to
-- date, and changes nothing on a database just built from init.

BEGIN;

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
	-- Mailbox for the draft sent with RELEASE. Cleared (NULL) once the requester fetches it.
	handoff_draft           JSONB,
	handoff_schema_version  SMALLINT,
	handoff_delivered_at    TIMESTAMPTZ,
	created_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- At most one open request per player match per team.
CREATE UNIQUE INDEX IF NOT EXISTS team_match_takeover_requests_pending_key
	ON team_match_takeover_requests (team_match_id, team_id, match_order) WHERE status = 'PENDING';

COMMIT;
