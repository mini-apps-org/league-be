package divisions

// Writes. A tripped constraint maps to its sentinel via handler.ConstraintError. Create and
// update read their row back through divisionSessionJoin, so they serve what a GET serves.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

// constraintErrors maps each constraint a division write can trip, by the name given in
// db/migrations, to its sentinel. The service checks the same rules first; these catch a
// PATCH whose single field breaks a rule only together with a stored one.
var constraintErrors = map[string]error{
	"divisions_session_id_name_key":       ErrDuplicateDivisionName,
	"divisions_session_id_fkey":           ErrSessionNotFound,
	"divisions_roster_min_max_check":      ErrRosterRange,
	"divisions_start_time_play_day_check": ErrStartTimeWithoutPlayDay,
	// A permanent delete skips divisions with teams or results; these catch one written
	// between that check and the DELETE, which then fails the whole batch.
	"teams_division_id_fkey":         ErrDivisionHasTeams,
	"team_matches_division_id_fkey":  ErrDivisionHasResults,
	"players_stats_division_id_fkey": ErrDivisionHasResults,
}

// CreateDivision inserts only into a session that exists and isn't deleted: no row back
// means ErrSessionNotFound. Status takes the column default, DRAFT.
func (r *repository) CreateDivision(ctx context.Context, params CreateDivisionServiceParams) (*Division, error) {
	const query = `
WITH inserted AS (
    INSERT INTO divisions (session_id, name, format, play_day, start_time, max_teams,
                           roster_min_players, roster_max_players, skill_level_cap, bye_points)
    SELECT id, $2, $3, $4::smallint, $5::text::time, $6::smallint, $7::smallint, $8::smallint, $9::smallint,
           $10::smallint
    FROM league_sessions
    WHERE id = $1 AND NOT is_deleted
    RETURNING *
)
SELECT ` + divisionColumns + ` FROM inserted AS divisions ` + divisionSessionJoin
	args := []any{
		params.SessionID,        // $1 session_id
		params.Name,             // $2 name
		params.Format,           // $3 format
		params.PlayDay,          // $4 play_day, NULL: no night yet
		params.StartTime,        // $5 start_time "HH:MM", NULL: none
		params.MaxTeams,         // $6 max_teams, NULL: no limit
		params.RosterMinPlayers, // $7 roster_min_players
		params.RosterMaxPlayers, // $8 roster_max_players
		params.SkillLevelCap,    // $9 skill_level_cap
		params.ByePoints,        // $10 bye_points, NULL: not decided
	}

	division, err := repo.QueryOne[Division](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSessionNotFound
	}
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return nil, sentinel
	}
	if err != nil {
		return nil, fmt.Errorf("divisions: create division: %w", err)
	}
	return division, nil
}

// LockDivisionByID holds the division row until the transaction ends. FOR UPDATE conflicts
// with the FOR KEY SHARE that a foreign key check takes, so a team or roster entry inserted
// into the division waits for the lock. Call it with a txCtx: alone, the lock ends at once.
func (r *repository) LockDivisionByID(ctx context.Context, id string) error {
	const query = `
SELECT divisions.id
FROM ` + divisionTables + `
WHERE divisions.id = $1 AND NOT divisions.is_deleted
FOR UPDATE OF divisions`
	args := []any{
		id,
	}

	var lockedID string
	err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrDivisionNotFound
	}
	if err != nil {
		return fmt.Errorf("divisions: lock division %s: %w", id, err)
	}
	return nil
}

// UpdateDivisionByID is one statement: COALESCE leaves a column alone when its argument is
// NULL, and the clearable columns take a flag saying whether to write theirs.
func (r *repository) UpdateDivisionByID(ctx context.Context, id string, params UpdateDivisionServiceParams) (*Division, error) {
	const query = `
WITH updated AS (
    UPDATE divisions SET
        name               = COALESCE($2, name),
        format             = COALESCE($3, format),
        play_day           = COALESCE($4::smallint, play_day),
        start_time         = CASE WHEN $5::boolean THEN $6::text::time ELSE start_time END,
        max_teams          = CASE WHEN $7::boolean THEN $8::smallint ELSE max_teams END,
        roster_min_players = COALESCE($9::smallint, roster_min_players),
        roster_max_players = COALESCE($10::smallint, roster_max_players),
        skill_level_cap    = COALESCE($11::smallint, skill_level_cap),
        status             = COALESCE($12, status),
        bye_points         = CASE WHEN $13::boolean THEN $14::smallint ELSE bye_points END,
        updated_at         = now()
    WHERE id = $1 AND NOT is_deleted
      AND session_id IN (SELECT id FROM league_sessions WHERE NOT is_deleted)
    RETURNING *
)
SELECT ` + divisionColumns + ` FROM updated AS divisions ` + divisionSessionJoin
	args := []any{
		id,                      // $1 id
		params.Name,             // $2 name, NULL leaves it
		params.Format,           // $3 format, NULL leaves it
		params.PlayDay,          // $4 play_day, NULL leaves it
		params.StartTime.Set,    // $5 whether to write start_time
		params.StartTime.Value,  // $6 start_time, NULL clears it
		params.MaxTeams.Set,     // $7 whether to write max_teams
		params.MaxTeams.Value,   // $8 max_teams, NULL clears it
		params.RosterMinPlayers, // $9 roster_min_players, NULL leaves it
		params.RosterMaxPlayers, // $10 roster_max_players, NULL leaves it
		params.SkillLevelCap,    // $11 skill_level_cap, NULL leaves it
		params.Status,           // $12 status, NULL leaves it
		params.ByePoints.Set,    // $13 whether to write bye_points
		params.ByePoints.Value,  // $14 bye_points, NULL clears it
	}

	division, err := repo.QueryOne[Division](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDivisionNotFound
	}
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return nil, sentinel
	}
	if err != nil {
		return nil, fmt.Errorf("divisions: update division %s: %w", id, err)
	}
	return division, nil
}

// divisionDeleteState is what a bulk delete reads to explain a division it left in place.
// A division of a soft-deleted session does not exist, as for every other read.
type divisionDeleteState struct {
	ID             string `db:"id"`
	DivisionExists bool   `db:"division_exists"`
	IsDeleted      bool   `db:"is_deleted"`
	HasTeams       bool   `db:"has_teams"`   // teams not deleted
	HasResults     bool   `db:"has_results"` // published fixtures or player stats
}

// softDeleteFailure is why a soft delete left the division, as of the state query.
func (state divisionDeleteState) softDeleteFailure() error {
	switch {
	case !state.DivisionExists, state.IsDeleted:
		return ErrDivisionNotFound
	default:
		// Also a division whose last team was deleted after the UPDATE ran; a retry deletes it.
		return ErrDivisionHasTeams
	}
}

// permanentDeleteFailure is why a permanent delete left the division, as of the state query.
func (state divisionDeleteState) permanentDeleteFailure() error {
	switch {
	case !state.DivisionExists:
		return ErrDivisionNotFound
	case !state.IsDeleted:
		return ErrDivisionNotSoftDeleted
	case state.HasTeams:
		return ErrDivisionHasTeams
	case state.HasResults:
		return ErrDivisionHasResults
	default:
		// Soft-deleted after the DELETE ran; a retry deletes it.
		return ErrDivisionNotSoftDeleted
	}
}

// divisionDeleteStateQuery reads a divisionDeleteState for each id in $1.
const divisionDeleteStateQuery = `
SELECT
    requested.id                          AS id,
    divisions.id IS NOT NULL              AS division_exists,
    COALESCE(divisions.is_deleted, false) AS is_deleted,
    EXISTS (
        SELECT 1 FROM teams
        WHERE teams.division_id = requested.id AND NOT teams.is_deleted
    )                                     AS has_teams,
    EXISTS (
        SELECT 1 FROM team_matches
        WHERE team_matches.division_id = requested.id AND team_matches.status <> 'DRAFT'
    )
        OR EXISTS (SELECT 1 FROM players_stats WHERE players_stats.division_id = requested.id)
                                          AS has_results
FROM unnest($1::uuid[]) AS requested (id)
LEFT JOIN divisions ON divisions.id = requested.id
    AND divisions.session_id IN (SELECT id FROM league_sessions WHERE NOT is_deleted)`

// BulkSoftDeleteDivisions soft-deletes every live division in ids that has no live team,
// then reads why each other one stayed: missing or already deleted (ErrDivisionNotFound),
// or with teams (ErrDivisionHasTeams). ids must be canonical uuids.
//
// The rows are locked FOR UPDATE first: the UPDATE alone takes a lock that a team insert's
// foreign-key check does not wait for, so a team could land in a division being deleted.
// With the lock, the insert waits and then sees the division deleted, and the UPDATE, a new
// statement, sees every team committed while it waited.
func (r *repository) BulkSoftDeleteDivisions(ctx context.Context, ids []string) (*BulkDeleteDivisionsResult, error) {
	// Ordered, so two overlapping bulk deletes take their locks in the same order.
	const lockQuery = `
SELECT id FROM divisions
WHERE id = ANY($1::uuid[]) AND NOT is_deleted
ORDER BY id
FOR UPDATE`
	const deleteQuery = `
UPDATE divisions SET
    is_deleted = true,
    updated_at = now()
WHERE id = ANY($1::uuid[])
  AND NOT is_deleted
  AND session_id IN (SELECT id FROM league_sessions WHERE NOT is_deleted)
  AND NOT EXISTS (
      SELECT 1 FROM teams
      WHERE teams.division_id = divisions.id AND NOT teams.is_deleted
  )
RETURNING id`
	args := []any{
		ids, // $1 division ids
	}

	deletedIDs, states, err := r.bulkDeleteDivisions(ctx, lockQuery, deleteQuery, args)
	if err != nil {
		return nil, fmt.Errorf("divisions: bulk soft delete divisions: %w", err)
	}

	return newBulkDeleteDivisionsResult(ids, deletedIDs, func(id string) error {
		return states[id].softDeleteFailure()
	}), nil
}

// BulkPermanentDeleteDivisions removes every soft-deleted division in ids that has no live
// team, published fixture or player stats, together with its schedule and drafts, its deleted
// teams, their rosters and roster log, then reads why each other one stayed (permanentDeleteFailure). Results are never
// removed: a division with any stays. ids must be canonical uuids.
func (r *repository) BulkPermanentDeleteDivisions(ctx context.Context, ids []string) (*BulkDeleteDivisionsResult, error) {
	// Nothing cascades, so the statement names every row it removes. A fixture of one of
	// these teams is in the same division (team_matches_*_division_team_fkey), so the
	// team_matches check covers the teams too.
	const deleteQuery = `
WITH doomed AS (
    SELECT divisions.id FROM divisions
    WHERE divisions.id = ANY($1::uuid[])
      AND divisions.is_deleted
      AND divisions.session_id IN (SELECT id FROM league_sessions WHERE NOT is_deleted)
      AND NOT EXISTS (
          SELECT 1 FROM teams
          WHERE teams.division_id = divisions.id AND NOT teams.is_deleted
      )
      AND NOT EXISTS (
          SELECT 1 FROM team_matches
          WHERE team_matches.division_id = divisions.id AND team_matches.status <> 'DRAFT'
      )
      AND NOT EXISTS (SELECT 1 FROM players_stats WHERE players_stats.division_id = divisions.id)
), removed_draft_team_matches AS (
    DELETE FROM team_matches
    WHERE division_id IN (SELECT id FROM doomed) AND status = 'DRAFT'
), removed_schedule_changes AS (
    DELETE FROM schedule_changes WHERE division_id IN (SELECT id FROM doomed)
), removed_schedule_weeks AS (
    DELETE FROM schedule_weeks WHERE division_id IN (SELECT id FROM doomed)
), removed_division_schedules AS (
    DELETE FROM division_schedules WHERE division_id IN (SELECT id FROM doomed)
), removed_division_no_play_dates AS (
    DELETE FROM division_no_play_dates WHERE division_id IN (SELECT id FROM doomed)
), removed_team_roster_events AS (
    DELETE FROM team_roster_events WHERE division_id IN (SELECT id FROM doomed)
), removed_team_rosters AS (
    DELETE FROM team_rosters WHERE division_id IN (SELECT id FROM doomed)
), removed_teams AS (
    DELETE FROM teams WHERE division_id IN (SELECT id FROM doomed)
)
DELETE FROM divisions
WHERE id IN (SELECT id FROM doomed)
RETURNING id`
	args := []any{
		ids, // $1 division ids
	}

	deletedIDs, states, err := r.bulkDeleteDivisions(ctx, "", deleteQuery, args)
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return nil, sentinel
	}
	if err != nil {
		return nil, fmt.Errorf("divisions: bulk permanently delete divisions: %w", err)
	}

	return newBulkDeleteDivisionsResult(ids, deletedIDs, func(id string) error {
		return states[id].permanentDeleteFailure()
	}), nil
}

// bulkDeleteDivisions runs, in one transaction, lockQuery when given, then deleteQuery, which
// returns the ids it deleted, then divisionDeleteStateQuery. All three take args.
func (r *repository) bulkDeleteDivisions(ctx context.Context, lockQuery, deleteQuery string, args []any) ([]string, map[string]divisionDeleteState, error) {
	var (
		deletedIDs []string
		states     = map[string]divisionDeleteState{}
	)
	err := pgx.BeginFunc(ctx, r.conn(ctx), func(tx pgx.Tx) error {
		if lockQuery != "" {
			if _, err := tx.Exec(ctx, lockQuery, args...); err != nil {
				return err
			}
		}

		rows, err := tx.Query(ctx, deleteQuery, args...)
		if err != nil {
			return err
		}
		if deletedIDs, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}

		rows, err = tx.Query(ctx, divisionDeleteStateQuery, args...)
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByName[divisionDeleteState])
		if err != nil {
			return err
		}
		for _, state := range found {
			states[state.ID] = state
		}
		return nil
	})
	return deletedIDs, states, err
}

// newBulkDeleteDivisionsResult lists each requested id exactly once, in request order: in
// DeletedIDs when the statement returned it, otherwise in Failures with failureOf(id).
func newBulkDeleteDivisionsResult(requestedIDs, deletedIDs []string, failureOf func(id string) error) *BulkDeleteDivisionsResult {
	deleted := make(map[string]bool, len(deletedIDs))
	for _, id := range deletedIDs {
		deleted[id] = true
	}

	result := &BulkDeleteDivisionsResult{DeletedIDs: []string{}, Failures: []BulkDeleteDivisionFailure{}}
	for _, id := range requestedIDs {
		if deleted[id] {
			result.DeletedIDs = append(result.DeletedIDs, id)
			continue
		}
		result.Failures = append(result.Failures, BulkDeleteDivisionFailure{DivisionID: id, Err: failureOf(id)})
	}
	return result
}
