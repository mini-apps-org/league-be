package players

// Writes. A tripped constraint maps to its sentinel via handler.ConstraintError.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

// constraintErrors maps each constraint a write in this package can trip, by the name in
// db/migrations, to its sentinel. Every foreign key into players is listed: any of them
// failing a permanent delete means the player has history.
var constraintErrors = map[string]error{
	"member_id_sequences_last_value_check":                     ErrMemberIDExhausted,
	"team_rosters_player_id_fkey":                              ErrPlayerHasHistory,
	"team_roster_events_player_id_fkey":                        ErrPlayerHasHistory,
	"skill_level_history_player_id_fkey":                       ErrPlayerHasHistory,
	"player_matches_home_player_id_fkey":                       ErrPlayerHasHistory,
	"player_matches_away_player_id_fkey":                       ErrPlayerHasHistory,
	"team_match_submission_player_matches_home_player_id_fkey": ErrPlayerHasHistory,
	"team_match_submission_player_matches_away_player_id_fkey": ErrPlayerHasHistory,
	"team_match_replay_requests_player_id_fkey":                ErrPlayerHasHistory,
	"players_stats_player_id_fkey":                             ErrPlayerHasHistory,
	"teams_captain_player_id_fkey":                             ErrPlayerHasHistory,
}

// CreatePlayer inserts the player; member_id comes from its default, next_member_id().
func (r *repository) CreatePlayer(ctx context.Context, params CreatePlayerServiceParams) (*Player, error) {
	const query = `
INSERT INTO players (full_name, skill_level, is_paid, status)
VALUES ($1, $2, $3, $4)
RETURNING ` + playerColumns
	args := []any{
		params.FullName,   // $1 full_name
		params.SkillLevel, // $2 skill_level
		params.IsPaid,     // $3 is_paid
		params.Status,     // $4 status
	}

	player, err := repo.QueryOne[Player](ctx, r.conn(ctx), query, args...)
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return nil, sentinel
	}
	if err != nil {
		return nil, fmt.Errorf("players: create player: %w", err)
	}
	return player, nil
}

// UpdatePlayerByID is one statement: COALESCE leaves a column alone when its argument is
// NULL, so concurrent PATCHes cannot lose an update.
func (r *repository) UpdatePlayerByID(ctx context.Context, id string, params UpdatePlayerServiceParams) (*Player, error) {
	const query = `
UPDATE players SET
    full_name   = COALESCE($2, full_name),
    skill_level = COALESCE($3, skill_level),
    is_paid     = COALESCE($4, is_paid),
    status      = COALESCE($5, status),
    updated_at  = now()
WHERE id = $1 AND NOT is_deleted
RETURNING ` + playerColumns
	args := []any{
		id,                // $1 id
		params.FullName,   // $2 full_name, NULL leaves it
		params.SkillLevel, // $3 skill_level, NULL leaves it
		params.IsPaid,     // $4 is_paid, NULL leaves it
		params.Status,     // $5 status, NULL leaves it
	}

	player, err := repo.QueryOne[Player](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPlayerNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("players: update player %s: %w", id, err)
	}
	return player, nil
}

func (r *repository) CreateSkillLevelHistory(ctx context.Context, params CreateSkillLevelHistoryParams) error {
	const query = `
INSERT INTO skill_level_history (player_id, old_skill_level, new_skill_level, reason, changed_by)
VALUES ($1, $2, $3, $4, $5)`
	args := []any{
		params.PlayerID,      // $1 player_id
		params.OldSkillLevel, // $2 old_skill_level
		params.NewSkillLevel, // $3 new_skill_level
		params.Reason,        // $4 reason
		params.ChangedBy,     // $5 changed_by
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("players: create skill level history for player %s: %w", params.PlayerID, err)
	}
	return nil
}

// SoftDeletePlayerByID hides the player and takes them off every team, in one statement
// and so one transaction: their active roster entries close, each with a REMOVED event by
// changedBy, and a live team they captain loses its captain. The REMOVED event is what
// unconfirms a confirmed roster, as a remove through the roster routes does.
func (r *repository) SoftDeletePlayerByID(ctx context.Context, id, changedBy string) error {
	// Writable CTEs share one snapshot, so the later ones find the player through the
	// player CTE, not through players.is_deleted, which they would still see as false.
	const query = `
WITH player AS (
    UPDATE players SET
        is_deleted = true,
        updated_at = now()
    WHERE id = $1 AND NOT is_deleted
    RETURNING id
), closed_rosters AS (
    UPDATE team_rosters SET
        left_at    = now(),
        updated_at = now()
    WHERE player_id IN (SELECT id FROM player) AND left_at IS NULL
    RETURNING division_id, team_id, player_id
), removed_events AS (
    INSERT INTO team_roster_events (division_id, team_id, player_id, event_type, changed_by)
    SELECT division_id, team_id, player_id, 'REMOVED', $2 FROM closed_rosters
), cleared_captains AS (
    UPDATE teams SET
        captain_player_id = NULL,
        updated_at        = now()
    WHERE captain_player_id IN (SELECT id FROM player) AND NOT is_deleted
)
SELECT count(*) FROM player`
	args := []any{
		id,        // $1 player id
		changedBy, // $2 changed_by of the REMOVED events
	}

	var deleted int64
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&deleted); err != nil {
		return fmt.Errorf("players: soft delete player %s: %w", id, err)
	}
	if deleted == 0 {
		return ErrPlayerNotFound
	}
	return nil
}

// PermanentDeletePlayerByID removes a soft-deleted player who left no history. It deletes
// no child rows: a roster entry, roster event, skill level change, match or stats row
// fails a foreign key, and the player stays (ErrPlayerHasHistory).
func (r *repository) PermanentDeletePlayerByID(ctx context.Context, id string) error {
	const query = `DELETE FROM players WHERE id = $1 AND is_deleted`
	args := []any{
		id,
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if sentinel := handler.ConstraintError(err, constraintErrors); sentinel != nil {
		return sentinel
	}
	if err != nil {
		return fmt.Errorf("players: permanently delete player %s: %w", id, err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	return r.missingOrLivePlayerError(ctx, id)
}

// missingOrLivePlayerError explains why a permanent delete matched nothing.
func (r *repository) missingOrLivePlayerError(ctx context.Context, id string) error {
	const query = `SELECT EXISTS (SELECT 1 FROM players WHERE id = $1)`
	args := []any{
		id,
	}

	var exists bool
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&exists); err != nil {
		return fmt.Errorf("players: check player %s: %w", id, err)
	}
	if exists {
		return ErrPlayerNotSoftDeleted
	}
	return ErrPlayerNotFound
}
