-- league_sessions.season_year becomes session_year, matching the session naming used by
-- the API (session_year in requests, responses, filters and sort).
--
-- RENAME COLUMN has no IF EXISTS, so it runs only while the old column is still there: a
-- no-op on a database built from the current 000001-init.sql, and safe to run twice.

BEGIN;

DO $$
BEGIN
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name = 'league_sessions'
		  AND column_name = 'season_year'
	) THEN
		ALTER TABLE league_sessions RENAME COLUMN season_year TO session_year;
	END IF;
END
$$;

COMMIT;
