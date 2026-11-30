-- No foreign key deletes its children any more: every ON DELETE CASCADE becomes the default
-- NO ACTION, so deleting a row that is still referenced fails instead of silently removing
-- rosters, results or grants. A repository that removes a parent now deletes its children
-- itself, in the same statement. ON DELETE SET NULL is unchanged.
--
-- Each constraint is rebuilt from its own definition with the cascade removed, so its name,
-- columns and target stay what the code maps errors from. Only a constraint that still
-- cascades is touched: a no-op on a database built from the current 000001-init.sql, and
-- safe to run twice. The list is explicit so that a cascade added later, for a strong
-- reason, is never stripped by this file being re-run.

BEGIN;

DO $$
DECLARE
	fk RECORD;
BEGIN
	FOR fk IN
		SELECT c.conrelid::regclass AS table_name, c.conname, pg_get_constraintdef(c.oid) AS definition
		FROM pg_constraint c
		WHERE c.contype = 'f'
		  AND c.confdeltype = 'c'
		  AND c.connamespace = current_schema()::regnamespace
		  AND c.conname IN (
			'users_sessions_user_id_fkey',
			'league_operators_league_id_fkey',
			'league_operators_user_id_fkey',
			'league_sessions_league_id_fkey',
			'divisions_season_id_fkey',
			'teams_division_id_fkey',
			'division_teams_division_id_fkey',
			'division_teams_team_id_fkey',
			'team_rosters_player_id_fkey',
			'team_rosters_division_team_fkey',
			'skill_level_history_player_id_fkey',
			'team_matches_division_id_fkey',
			'individual_matches_team_match_id_fkey',
			'players_stats_player_id_fkey',
			'players_stats_division_id_fkey',
			'roles_permissions_role_id_fkey',
			'roles_permissions_permission_id_fkey',
			'users_roles_user_id_fkey',
			'users_roles_role_id_fkey'
		  )
	LOOP
		EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', fk.table_name, fk.conname);
		EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I %s',
			fk.table_name, fk.conname, replace(fk.definition, ' ON DELETE CASCADE', ''));
	END LOOP;
END
$$;

COMMIT;
