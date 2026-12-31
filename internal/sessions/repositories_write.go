package sessions

// Writes: create, update, and bulk soft and permanent delete. A constraint a write trips
// is mapped to its sentinel by handler.ConstraintError.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// constraintErrors maps each constraint a write can trip, by its name in db/migrations,
// to its sentinel.
var constraintErrors = map[string]error{
	"league_sessions_league_id_name_key":    ErrDuplicateSessionName,
	"league_sessions_one_active_per_league": ErrSessionActiveConflict,
	"league_sessions_check":                 ErrInvalidSession, // ends_on >= starts_on
	"league_sessions_session_type_check":    ErrInvalidSession,
	"league_sessions_status_check":          ErrInvalidSession,
}

// CreateSession deactivates the league's other sessions first when the new one is
// active, in the same transaction: league_sessions_one_active_per_league would reject
// the insert otherwise.
func (r *repository) CreateSession(ctx context.Context, leagueID string, params CreateSessionServiceParams) (*Session, error) {
	const query = `
INSERT INTO league_sessions (league_id, name, session_type, session_year, starts_on, ends_on, status, is_active)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id`
	args := []any{
		leagueID,                   // $1 league_id
		params.Name,                // $2 name
		string(params.SessionType), // $3 session_type
		params.SessionYear,         // $4 session_year
		params.StartsOn,            // $5 starts_on
		params.EndsOn,              // $6 ends_on
		string(params.Status),      // $7 status
		params.IsActive,            // $8 is_active
	}

	var session *Session
	err := pgx.BeginFunc(ctx, r.conn(ctx), func(tx pgx.Tx) error {
		if params.IsActive {
			if err := deactivateOtherSessions(ctx, tx, leagueID, nil); err != nil {
				return err
			}
		}

		var sessionID string
		if err := tx.QueryRow(ctx, query, args...).Scan(&sessionID); err != nil {
			return err
		}

		var err error
		session, err = getSession(ctx, tx, leagueID, sessionID)
		return err
	})
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return nil, sentinel
	}
	if err != nil {
		return nil, fmt.Errorf("sessions: create league session: %w", err)
	}
	return session, nil
}

// UpdateSession applies a partial update: COALESCE leaves a column alone when its
// argument is NULL. The service has already validated the merged result; the schema
// checks catch a concurrent update that breaks it anyway.
func (r *repository) UpdateSession(ctx context.Context, leagueID, sessionID string, params UpdateSessionServiceParams) (*Session, error) {
	const query = `
UPDATE league_sessions SET
    name         = COALESCE($3, name),
    session_type = COALESCE($4, session_type),
    session_year  = COALESCE($5, session_year),
    starts_on    = COALESCE($6, starts_on),
    ends_on      = COALESCE($7, ends_on),
    status       = COALESCE($8, status),
    is_active    = COALESCE($9, is_active),
    updated_at   = now()
WHERE league_id = $1 AND id = $2 AND NOT is_deleted`
	args := []any{
		leagueID,           // $1 league_id
		sessionID,          // $2 id
		params.Name,        // $3 name, NULL leaves it
		params.SessionType, // $4 session_type, NULL leaves it
		params.SessionYear, // $5 session_year, NULL leaves it
		params.StartsOn,    // $6 starts_on, NULL leaves it
		params.EndsOn,      // $7 ends_on, NULL leaves it
		params.Status,      // $8 status, NULL leaves it
		params.IsActive,    // $9 is_active, NULL leaves it
	}

	var session *Session
	err := pgx.BeginFunc(ctx, r.conn(ctx), func(tx pgx.Tx) error {
		if params.IsActive != nil && *params.IsActive {
			if err := deactivateOtherSessions(ctx, tx, leagueID, &sessionID); err != nil {
				return err
			}
		}

		tag, err := tx.Exec(ctx, query, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			// Returned inside the transaction so the deactivation above rolls back.
			return ErrSessionNotFound
		}

		session, err = getSession(ctx, tx, leagueID, sessionID)
		return err
	})
	if errors.Is(err, ErrSessionNotFound) {
		return nil, ErrSessionNotFound
	}
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return nil, sentinel
	}
	if err != nil {
		return nil, fmt.Errorf("sessions: update league session %s: %w", sessionID, err)
	}
	return session, nil
}

// deactivateOtherSessions clears is_active on every session of the league except
// keepID; a nil keepID clears them all, since nothing IS DISTINCT FROM NULL fails.
func deactivateOtherSessions(ctx context.Context, tx pgx.Tx, leagueID string, keepID *string) error {
	const query = `
UPDATE league_sessions SET
    is_active  = false,
    updated_at = now()
WHERE league_id = $1 AND is_active AND id IS DISTINCT FROM $2`
	args := []any{
		leagueID, // $1 league_id
		keepID,   // $2 id to keep, NULL keeps none
	}

	if _, err := tx.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("sessions: deactivate other league sessions: %w", err)
	}
	return nil
}

// sessionDeleteState is what a bulk permanent delete reads to explain why a session
// stayed.
type sessionDeleteState struct {
	ID            string `db:"id"`
	SessionExists bool   `db:"session_exists"`
	IsDeleted     bool   `db:"is_deleted"`
}

// deleteFailure is the sentinel for a session in this state, or nil when it may be
// deleted.
func (state sessionDeleteState) deleteFailure() error {
	switch {
	case !state.SessionExists:
		return ErrSessionNotFound
	case !state.IsDeleted:
		return ErrSessionNotSoftDeleted
	default:
		return nil
	}
}

// BulkSoftDeleteSessions soft-deletes every live session of the league in ids, in one
// statement. A requested session it did not delete was missing or already deleted:
// ErrSessionNotFound. ids must be canonical uuids.
func (r *repository) BulkSoftDeleteSessions(ctx context.Context, leagueID string, ids []string) (*BulkDeleteSessionsResult, error) {
	const query = `
UPDATE league_sessions SET
    is_deleted = true,
    is_active  = false,
    updated_at = now()
WHERE league_id = $1 AND id = ANY($2::uuid[]) AND NOT is_deleted
RETURNING id`
	args := []any{
		leagueID, // $1 league_id
		ids,      // $2 session ids
	}

	rows, err := r.conn(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sessions: bulk soft delete league sessions: %w", err)
	}
	deletedIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("sessions: bulk soft delete league sessions: %w", err)
	}

	return newBulkDeleteSessionsResult(ids, deletedIDs, func(string) error { return ErrSessionNotFound }), nil
}

// BulkPermanentDeleteSessions removes the league's soft-deleted sessions in ids, then reads why
// each other one stayed. ids must be canonical uuids.
func (r *repository) BulkPermanentDeleteSessions(ctx context.Context, leagueID string, ids []string) (*BulkDeleteSessionsResult, error) {
	// Nothing cascades, so this statement deletes everything under the sessions: divisions,
	// schedules, fixtures and matches, stats, rosters and their log, and teams (each in one
	// division).
	const deleteQuery = `
WITH doomed_sessions AS (
    SELECT ls.id FROM league_sessions ls
    WHERE ls.league_id = $1
      AND ls.id = ANY($2::uuid[])
      AND ls.is_deleted
), doomed_divisions AS (
    SELECT id FROM divisions WHERE session_id IN (SELECT id FROM doomed_sessions)
), doomed_team_matches AS (
    SELECT id FROM team_matches WHERE division_id IN (SELECT id FROM doomed_divisions)
), doomed_team_match_submissions AS (
    SELECT id FROM team_match_submissions
    WHERE team_match_id IN (SELECT id FROM doomed_team_matches)
), removed_team_match_submission_player_matches_racks AS (
    DELETE FROM team_match_submission_player_matches_racks
    WHERE team_match_submission_player_match_id IN (
        SELECT id FROM team_match_submission_player_matches
        WHERE team_match_submission_id IN (SELECT id FROM doomed_team_match_submissions)
    )
), removed_team_match_submission_player_matches AS (
    DELETE FROM team_match_submission_player_matches
    WHERE team_match_submission_id IN (SELECT id FROM doomed_team_match_submissions)
), removed_team_match_submissions AS (
    DELETE FROM team_match_submissions WHERE id IN (SELECT id FROM doomed_team_match_submissions)
), removed_team_match_takeover_requests AS (
    DELETE FROM team_match_takeover_requests WHERE team_match_id IN (SELECT id FROM doomed_team_matches)
), removed_team_match_replay_requests AS (
    DELETE FROM team_match_replay_requests WHERE team_match_id IN (SELECT id FROM doomed_team_matches)
), removed_team_match_scorekeepers AS (
    DELETE FROM team_match_scorekeepers WHERE team_match_id IN (SELECT id FROM doomed_team_matches)
), removed_player_matches_racks AS (
    DELETE FROM player_matches_racks
    WHERE player_match_id IN (
        SELECT id FROM player_matches WHERE team_match_id IN (SELECT id FROM doomed_team_matches)
    )
), removed_player_matches AS (
    DELETE FROM player_matches WHERE team_match_id IN (SELECT id FROM doomed_team_matches)
), removed_team_matches AS (
    DELETE FROM team_matches WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_schedule_changes AS (
    DELETE FROM schedule_changes WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_schedule_weeks AS (
    DELETE FROM schedule_weeks WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_division_schedules AS (
    DELETE FROM division_schedules WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_division_no_play_dates AS (
    DELETE FROM division_no_play_dates WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_session_no_play_dates AS (
    DELETE FROM session_no_play_dates WHERE session_id IN (SELECT id FROM doomed_sessions)
), removed_players_stats AS (
    DELETE FROM players_stats WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_team_roster_events AS (
    DELETE FROM team_roster_events WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_team_rosters AS (
    DELETE FROM team_rosters WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_teams AS (
    DELETE FROM teams WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_divisions AS (
    DELETE FROM divisions WHERE id IN (SELECT id FROM doomed_divisions)
)
DELETE FROM league_sessions ls
WHERE ls.id IN (SELECT id FROM doomed_sessions)
RETURNING ls.id`
	const stateQuery = `
SELECT
    requested.id                             AS id,
    ls.id IS NOT NULL                        AS session_exists,
    COALESCE(ls.is_deleted, false)           AS is_deleted
FROM unnest($2::uuid[]) AS requested (id)
LEFT JOIN league_sessions ls ON ls.id = requested.id AND ls.league_id = $1`
	args := []any{
		leagueID, // $1 league_id
		ids,      // $2 session ids
	}

	var (
		deletedIDs []string
		states     = map[string]sessionDeleteState{}
	)
	err := pgx.BeginFunc(ctx, r.conn(ctx), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, deleteQuery, args...)
		if err != nil {
			return err
		}
		if deletedIDs, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}

		rows, err = tx.Query(ctx, stateQuery, args...)
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByName[sessionDeleteState])
		if err != nil {
			return err
		}
		for _, state := range found {
			states[state.ID] = state
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sessions: bulk permanently delete league sessions: %w", err)
	}

	return newBulkDeleteSessionsResult(ids, deletedIDs, func(id string) error {
		if failure := states[id].deleteFailure(); failure != nil {
			return failure
		}
		// Soft-deleted after the DELETE ran; a retry deletes it.
		return ErrSessionNotSoftDeleted
	}), nil
}

// newBulkDeleteSessionsResult lists each requested id exactly once, in request
// order: in DeletedIDs when the statement returned it, otherwise in Failures with
// failureOf(id).
func newBulkDeleteSessionsResult(requestedIDs, deletedIDs []string, failureOf func(id string) error) *BulkDeleteSessionsResult {
	deleted := make(map[string]bool, len(deletedIDs))
	for _, id := range deletedIDs {
		deleted[id] = true
	}

	result := &BulkDeleteSessionsResult{DeletedIDs: []string{}, Failures: []BulkDeleteSessionFailure{}}
	for _, id := range requestedIDs {
		if deleted[id] {
			result.DeletedIDs = append(result.DeletedIDs, id)
			continue
		}
		result.Failures = append(result.Failures, BulkDeleteSessionFailure{SessionID: id, Err: failureOf(id)})
	}
	return result
}
