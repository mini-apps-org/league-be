package roster

// Writes: adding, removing and transferring a player, and logging the change. A constraint
// a write trips is mapped to its sentinel by handler.ConstraintError.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/teams"
)

// constraintErrors maps a constraint name from db/migrations to its sentinel.
var constraintErrors = map[string]error{
	"team_rosters_division_team_fkey":               teams.ErrTeamNotInDivision,
	"team_rosters_player_id_fkey":                   ErrPlayerNotFound,
	"team_rosters_player_id_division_id_active_key": ErrPlayerAlreadyInDivision,
	"team_roster_events_division_team_fkey":         teams.ErrTeamNotInDivision,
	"team_roster_events_player_id_fkey":             ErrPlayerNotFound,
}

func (r *repository) AddRosterPlayer(ctx context.Context, params RosterEntryServiceParams) error {
	if err := insertRosterRow(ctx, r.conn(ctx), params); err != nil {
		return fmt.Errorf("roster: add roster player %s to team %s: %w", params.PlayerID, params.TeamID, err)
	}
	return nil
}

func (r *repository) RemoveRosterPlayer(ctx context.Context, params RosterEntryServiceParams) error {
	if err := closeRosterRow(ctx, r.conn(ctx), params); err != nil {
		return fmt.Errorf("roster: remove roster player %s from team %s: %w", params.PlayerID, params.TeamID, err)
	}
	return nil
}

// TransferRosterPlayer closes the source row, then opens the target row, in one transaction;
// closing first frees the player's place for a move within the division.
func (r *repository) TransferRosterPlayer(ctx context.Context, params TransferRosterPlayerServiceParams) error {
	err := pgx.BeginFunc(ctx, r.conn(ctx), func(tx pgx.Tx) error {
		if err := closeRosterRow(ctx, tx, params.From); err != nil {
			return err
		}
		return insertRosterRow(ctx, tx, RosterEntryServiceParams{
			DivisionID: params.ToDivisionID,
			TeamID:     params.ToTeamID,
			PlayerID:   params.From.PlayerID,
		})
	})
	if err != nil {
		return fmt.Errorf("roster: transfer player %s from team %s to %s: %w",
			params.From.PlayerID, params.From.TeamID, params.ToTeamID, err)
	}
	return nil
}

// LockRosterRules locks the team's roster until the transaction ends and returns its rules,
// so writes to one roster run in turn and each rule check sees the others' rows. The session
// is share-locked so it can't close mid-write (ErrRosterSessionClosed). A soft-deleted team,
// or one in another division, is ErrTeamNotInDivision. Call it inside a transaction.
func (r *repository) LockRosterRules(ctx context.Context, divisionID, teamID string) (*RosterRules, error) {
	const query = `
SELECT
    d.roster_min_players,
    d.roster_max_players,
    s.status IN ('COMPLETE', 'CANCELLED')
FROM teams t
JOIN divisions d       ON d.id = t.division_id AND NOT d.is_deleted
JOIN league_sessions s ON s.id = d.session_id
WHERE t.division_id = $1 AND t.id = $2 AND NOT t.is_deleted
FOR UPDATE OF t
FOR SHARE OF s`
	args := []any{
		divisionID, // $1 division_id
		teamID,     // $2 team_id
	}

	var (
		rules           RosterRules
		isSessionClosed bool
	)
	err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(
		&rules.MinPlayers, // roster_min_players
		&rules.MaxPlayers, // roster_max_players
		&isSessionClosed,  // s.status IN (…)
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, teams.ErrTeamNotInDivision
	}
	if err != nil {
		return nil, fmt.Errorf("roster: lock roster of team %s in division %s: %w", teamID, divisionID, err)
	}
	if isSessionClosed {
		return nil, ErrRosterSessionClosed
	}
	return &rules, nil
}

// CreateRosterEvent stamps created_at with clock_timestamp(), not the default now(), which is
// the transaction start, before the roster lock. The caller holds LockRosterRules, so a
// roster's events sort in lock order; GetRosterConfirmationByTeamID relies on it.
func (r *repository) CreateRosterEvent(ctx context.Context, params CreateRosterEventServiceParams) error {
	const query = `
INSERT INTO team_roster_events (division_id, team_id, player_id, event_type, changed_by, transfer_team_id, created_at)
VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, NULLIF($6, '')::uuid, clock_timestamp())`
	args := []any{
		params.DivisionID,    // $1 division_id
		params.TeamID,        // $2 team_id
		params.PlayerID,      // $3 player_id
		params.EventType,     // $4 event_type
		params.ChangedBy,     // $5 changed_by
		params.RelatedTeamID, // $6 transfer_team_id
	}

	_, err := r.conn(ctx).Exec(ctx, query, args...)
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return sentinel
	}
	if err != nil {
		return fmt.Errorf("roster: log %s on team %s in division %s: %w", params.EventType, params.TeamID, params.DivisionID, err)
	}
	return nil
}

func insertRosterRow(ctx context.Context, conn db.Querier, params RosterEntryServiceParams) error {
	// Inserts nothing when the team or the player is soft-deleted, and says which, in the
	// same statement, so neither can be deleted between the check and the insert.
	const query = `
WITH live AS (
    SELECT
        EXISTS (SELECT 1 FROM teams WHERE id = $2 AND NOT is_deleted)   AS team_is_live,
        EXISTS (SELECT 1 FROM players WHERE id = $3 AND NOT is_deleted) AS player_is_live
), inserted AS (
    INSERT INTO team_rosters (division_id, team_id, player_id)
    SELECT $1::uuid, $2::uuid, $3::uuid
    FROM live
    WHERE live.team_is_live AND live.player_is_live
    RETURNING 1
)
SELECT team_is_live, player_is_live FROM live`
	args := []any{
		params.DivisionID, // $1 division_id
		params.TeamID,     // $2 team_id
		params.PlayerID,   // $3 player_id
	}

	var teamIsLive, playerIsLive bool
	err := conn.QueryRow(ctx, query, args...).Scan(&teamIsLive, &playerIsLive)
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return sentinel
	}
	if err != nil {
		return fmt.Errorf("insert roster row: %w", err)
	}
	if !teamIsLive {
		return teams.ErrTeamNotFound
	}
	if !playerIsLive {
		return ErrPlayerNotFound
	}
	return nil
}

func closeRosterRow(ctx context.Context, conn db.Execer, params RosterEntryServiceParams) error {
	const query = `
UPDATE team_rosters SET
    left_at    = now(),
    updated_at = now()
WHERE division_id = $1
  AND team_id = $2
  AND player_id = $3
  AND left_at IS NULL`
	args := []any{
		params.DivisionID, // $1 division_id
		params.TeamID,     // $2 team_id
		params.PlayerID,   // $3 player_id
	}

	tag, err := conn.Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("close roster row: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrRosterPlayerNotFound
	}
	return nil
}
