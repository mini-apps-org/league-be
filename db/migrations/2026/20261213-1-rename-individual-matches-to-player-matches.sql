-- individual_matches becomes player_matches, so every table name says its level:
-- team match, then player match, then rack (internal/matches/README.md).
--
-- A table rename keeps the old prefix on its constraints and indexes. They are renamed too,
-- so a database migrated here and one built from 000001-init.sql agree on every name the
-- code maps errors from. Renaming the primary key or the unique constraint renames its index.
--
-- Safe to run twice and a no-op on a database built from the current 000001-init.sql: the
-- table rename is IF EXISTS, and the loop only finds constraints still carrying the old prefix.

BEGIN;

ALTER TABLE IF EXISTS individual_matches RENAME TO player_matches;

DO $$
DECLARE
	old_name TEXT;
BEGIN
	FOR old_name IN
		SELECT conname FROM pg_constraint
		WHERE conrelid = 'player_matches'::regclass
		  AND conname LIKE 'individual\_matches\_%'
	LOOP
		EXECUTE format('ALTER TABLE player_matches RENAME CONSTRAINT %I TO %I',
			old_name, replace(old_name, 'individual_matches_', 'player_matches_'));
	END LOOP;
END
$$;

ALTER INDEX IF EXISTS individual_matches_home_player_id_idx RENAME TO player_matches_home_player_id_idx;
ALTER INDEX IF EXISTS individual_matches_away_player_id_idx RENAME TO player_matches_away_player_id_idx;

COMMIT;
