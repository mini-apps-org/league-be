-- divisions.season_id becomes session_id, matching the session naming used by the API
-- (session_id in division responses) and by league_sessions.
--
-- The column's constraints are renamed with it, so an existing database ends with the same
-- names 000001-init.sql generates: divisions_session_id_fkey and divisions_session_id_name_key.
--
-- RENAME has no IF EXISTS, so each step runs only while the old name is still there: a no-op
-- on a database built from the current 000001-init.sql, and safe to run twice.

BEGIN;

DO $$
BEGIN
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name = 'divisions'
		  AND column_name = 'season_id'
	) THEN
		ALTER TABLE divisions RENAME COLUMN season_id TO session_id;
	END IF;

	IF EXISTS (
		SELECT 1 FROM pg_constraint
		WHERE conrelid = 'divisions'::regclass AND conname = 'divisions_season_id_fkey'
	) THEN
		ALTER TABLE divisions RENAME CONSTRAINT divisions_season_id_fkey TO divisions_session_id_fkey;
	END IF;

	IF EXISTS (
		SELECT 1 FROM pg_constraint
		WHERE conrelid = 'divisions'::regclass AND conname = 'divisions_season_id_name_key'
	) THEN
		ALTER TABLE divisions RENAME CONSTRAINT divisions_season_id_name_key TO divisions_session_id_name_key;
	END IF;
END
$$;

COMMIT;
