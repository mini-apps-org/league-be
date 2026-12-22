-- Gives team_match_submission_player_matches an id primary key in place of the composite
-- (team_match_submission_id, match_order) key that 20261213-5 created; the composite becomes the
-- UNIQUE constraint team_match_submission_player_matches_match_order_key, which the upsert in
-- matches.UpsertSubmissionPlayerMatch conflicts on. 20261213-5 itself stays as it was run.
--
-- 20261217-3 already made this change, so on a database that ran it this file changes nothing.
-- 000001-init.sql has this shape for a fresh database. Re-runnable: every step is guarded.

BEGIN;

DO $$
BEGIN
	IF to_regclass('public.team_match_submission_player_matches') IS NULL THEN
		RETURN;
	END IF;

	ALTER TABLE team_match_submission_player_matches
		ADD COLUMN IF NOT EXISTS id UUID NOT NULL DEFAULT uuid_generate_v4();

	-- The composite key stays unique before it stops being the primary key.
	IF NOT EXISTS (
		SELECT 1 FROM pg_constraint
		WHERE conrelid = 'public.team_match_submission_player_matches'::regclass
		  AND conname = 'team_match_submission_player_matches_match_order_key'
	) THEN
		ALTER TABLE team_match_submission_player_matches
			ADD CONSTRAINT team_match_submission_player_matches_match_order_key
				UNIQUE (team_match_submission_id, match_order);
	END IF;

	IF NOT EXISTS (
		SELECT 1
		FROM pg_constraint
		JOIN pg_attribute
		  ON pg_attribute.attrelid = pg_constraint.conrelid
		 AND pg_attribute.attnum = ANY (pg_constraint.conkey)
		WHERE pg_constraint.conrelid = 'public.team_match_submission_player_matches'::regclass
		  AND pg_constraint.contype = 'p'
		  AND cardinality(pg_constraint.conkey) = 1
		  AND pg_attribute.attname = 'id'
	) THEN
		ALTER TABLE team_match_submission_player_matches
			DROP CONSTRAINT IF EXISTS team_match_submission_player_matches_pkey,
			ADD PRIMARY KEY (id);
	END IF;
END
$$;

COMMIT;
