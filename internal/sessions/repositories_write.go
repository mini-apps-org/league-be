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
	// A delete that races a team entering another session's division: the delete removes
	// the team but not that division's entry, roster or fixtures, which still reference it.
	"team_matches_home_division_team_fkey": ErrSessionHasSharedTeams,
	"team_matches_away_division_team_fkey": ErrSessionHasSharedTeams,
	"division_teams_team_id_fkey":          ErrSessionHasSharedTeams,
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

// sessionHomesSharedTeams is true for the session ls when it homes a team
// (teams.division_id) that has also entered a division of another session. A permanent
// delete refuses such a session: it deletes the teams the session homes, which would take
// that team out of the other session too, roster included.
const sessionHomesSharedTeams = `EXISTS (
    SELECT 1
    FROM teams t
    JOIN divisions home    ON home.id = t.division_id
    JOIN division_teams dt ON dt.team_id = t.id
    JOIN divisions other   ON other.id = dt.division_id
    WHERE home.season_id = ls.id AND other.season_id <> ls.id
)`

// sessionDeleteState is what a bulk permanent delete reads to explain why a session
// stayed.
type sessionDeleteState struct {
	ID             string `db:"id"`
	SessionExists  bool   `db:"session_exists"`
	IsDeleted      bool   `db:"is_deleted"`
	HasSharedTeams bool   `db:"has_shared_teams"`
}

// deleteFailure is the sentinel for a session in this state, or nil when it may be
// deleted.
func (state sessionDeleteState) deleteFailure() error {
	switch {
	case !state.SessionExists:
		return ErrSessionNotFound
	case !state.IsDeleted:
		return ErrSessionNotSoftDeleted
	case state.HasSharedTeams:
		return ErrSessionHasSharedTeams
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

// BulkPermanentDeleteSessions removes every soft-deleted session of the league in ids that
// homes no shared team (see sessionHomesSharedTeams), then reads why each other one
// stayed. Two statements in one transaction. ids must be canonical uuids.
func (r *repository) BulkPermanentDeleteSessions(ctx context.Context, leagueID string, ids []string) (*BulkDeleteSessionsResult, error) {
	// A session with shared teams is skipped here rather than left to the team_matches
	// foreign keys: a violation aborts the whole statement, and with it every other session.
	// No foreign key cascades, so every row under a deleted session goes in this same
	// statement: its divisions, and in them the fixtures with their matches, player stats,
	// rosters with their change log, division entries and the teams homed there.
	const deleteQuery = `
WITH doomed_sessions AS (
    SELECT ls.id FROM league_sessions ls
    WHERE ls.league_id = $1
      AND ls.id = ANY($2::uuid[])
      AND ls.is_deleted
      AND NOT ` + sessionHomesSharedTeams + `
), doomed_divisions AS (
    SELECT id FROM divisions WHERE season_id IN (SELECT id FROM doomed_sessions)
), removed_individual_matches AS (
    DELETE FROM individual_matches
    WHERE team_match_id IN (
        SELECT id FROM team_matches WHERE division_id IN (SELECT id FROM doomed_divisions)
    )
), removed_team_matches AS (
    DELETE FROM team_matches WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_players_stats AS (
    DELETE FROM players_stats WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_team_roster_events AS (
    DELETE FROM team_roster_events WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_team_rosters AS (
    DELETE FROM team_rosters WHERE division_id IN (SELECT id FROM doomed_divisions)
), removed_division_teams AS (
    DELETE FROM division_teams WHERE division_id IN (SELECT id FROM doomed_divisions)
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
    COALESCE(ls.is_deleted, false)           AS is_deleted,
    ` + sessionHomesSharedTeams + ` AS has_shared_teams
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
	// Only a team entering another session between the NOT EXISTS and the DELETE reaches
	// the foreign keys: the whole batch then fails as ErrSessionHasSharedTeams.
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return nil, sentinel
	}
	if err != nil {
		return nil, fmt.Errorf("sessions: bulk permanently delete league sessions: %w", err)
	}

	return newBulkDeleteSessionsResult(ids, deletedIDs, func(id string) error {
		if failure := states[id].deleteFailure(); failure != nil {
			return failure
		}
		// Deletable now but not when the DELETE ran: a session whose last shared team left
		// in between. Retrying deletes it.
		return ErrSessionHasSharedTeams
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
