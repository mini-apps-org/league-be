-- Generates a player's member id on insert (member_id_sequences, next_member_id()) and adds
-- players.is_deleted for the player soft delete, as 000001-init.sql has them.
--
-- Players already without a member id keep ''; they are given one separately. The counters
-- start above every id already set, so neither that backfill nor a new player can reuse one.
--
-- A no-op on a database built from the current 000001-init.sql, and safe to run twice.

BEGIN;

CREATE TABLE IF NOT EXISTS member_id_sequences (
	year_month  CHAR(4)  PRIMARY KEY,  -- YYMM
	last_value  INTEGER  NOT NULL
		CONSTRAINT member_id_sequences_last_value_check CHECK (last_value BETWEEN 1 AND 9999)
);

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

-- Each month's counter starts at its highest id already set. GREATEST keeps a counter that
-- has already moved past it, so a second run changes nothing.
INSERT INTO member_id_sequences (year_month, last_value)
SELECT left(member_id, 4), max(right(member_id, 4)::integer)
FROM players
WHERE member_id ~ '^[0-9]{8}$'
  AND right(member_id, 4) <> '0000'
GROUP BY left(member_id, 4)
ON CONFLICT (year_month) DO UPDATE
	SET last_value = GREATEST(member_id_sequences.last_value, EXCLUDED.last_value);

ALTER TABLE players ADD COLUMN IF NOT EXISTS is_deleted BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE players ALTER COLUMN member_id SET DEFAULT next_member_id();

COMMIT;
