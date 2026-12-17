-- Gives team_match_submission_player_matches and its racks an id primary key, like
-- player_matches and player_matches_racks: the old composite keys become UNIQUE constraints,
-- and a rack points at its submission player match by that id instead of
-- (team_match_submission_id, match_order).
--
-- "-10-" sorts before "-2-", so on a database older than 20261299-5 this file runs before the
-- tables exist. It then does nothing, and the next `make migrate` (which re-runs every file)
-- converts the tables 20261299-5 created.
--
-- 000001-init.sql has the new shape for a fresh database; this brings an existing one up to
-- date, and changes nothing on a database just built from init or on a second run.

BEGIN;

DO $$
BEGIN
	IF to_regclass('public.team_match_submission_player_matches') IS NULL THEN
		RETURN;
	END IF;

	-- The parent: id becomes the primary key. The racks foreign key rests on the old primary
	-- key's index, so it goes first; the racks step below adds it back on the id.
	IF NOT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'team_match_submission_player_matches' AND column_name = 'id'
	) THEN
		ALTER TABLE team_match_submission_player_matches
			ADD COLUMN id UUID NOT NULL DEFAULT uuid_generate_v4();
		ALTER TABLE team_match_submission_player_matches_racks
			DROP CONSTRAINT IF EXISTS team_match_submission_player_matches_racks_player_match_fkey;
		ALTER TABLE team_match_submission_player_matches
			DROP CONSTRAINT team_match_submission_player_matches_pkey,
			ADD PRIMARY KEY (id),
			ADD CONSTRAINT team_match_submission_player_matches_match_order_key
				UNIQUE (team_match_submission_id, match_order);
	END IF;

	-- The racks: an id primary key, and the parent's id in place of its composite key.
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'team_match_submission_player_matches_racks'
		  AND column_name = 'team_match_submission_id'
	) THEN
		ALTER TABLE team_match_submission_player_matches_racks
			ADD COLUMN id UUID NOT NULL DEFAULT uuid_generate_v4(),
			ADD COLUMN team_match_submission_player_match_id UUID;

		UPDATE team_match_submission_player_matches_racks racks
		SET team_match_submission_player_match_id = player_matches.id
		FROM team_match_submission_player_matches player_matches
		WHERE player_matches.team_match_submission_id = racks.team_match_submission_id
		  AND player_matches.match_order = racks.match_order;

		ALTER TABLE team_match_submission_player_matches_racks
			DROP CONSTRAINT IF EXISTS team_match_submission_player_matches_racks_player_match_fkey,
			DROP CONSTRAINT team_match_submission_player_matches_racks_pkey,
			DROP COLUMN team_match_submission_id,
			DROP COLUMN match_order,
			ALTER COLUMN team_match_submission_player_match_id SET NOT NULL,
			ADD PRIMARY KEY (id),
			ADD CONSTRAINT team_match_submission_player_matches_racks_player_match_fkey
				FOREIGN KEY (team_match_submission_player_match_id)
				REFERENCES team_match_submission_player_matches (id),
			ADD CONSTRAINT team_match_submission_player_matches_racks_rack_no_key
				UNIQUE (team_match_submission_player_match_id, rack_no);
	END IF;
END
$$;

COMMIT;
