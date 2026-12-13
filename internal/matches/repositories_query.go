package matches

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

func (r *repository) GetTeamMatchByID(ctx context.Context, id string) (*TeamMatch, error) {
	const query = `SELECT ` + teamMatchColumns + ` FROM ` + teamMatchTables + ` WHERE team_matches.id = $1`
	args := []any{
		id,
	}

	teamMatch, err := repo.QueryOne[TeamMatch](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTeamMatchNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("matches: get team match %s: %w", id, err)
	}
	return teamMatch, nil
}

// HasRosterUserByTeamMatchID is whether the account's player is on the active roster of the
// home or the away team of the team match.
func (r *repository) HasRosterUserByTeamMatchID(ctx context.Context, teamMatchID, userID string) (bool, error) {
	const query = `
SELECT EXISTS (
    SELECT 1
    FROM team_matches
    JOIN team_rosters ON team_rosters.division_id = team_matches.division_id
                     AND team_rosters.team_id IN (team_matches.home_team_id, team_matches.away_team_id)
                     AND team_rosters.left_at IS NULL
    JOIN players      ON players.id = team_rosters.player_id AND NOT players.is_deleted
    WHERE team_matches.id = $1 AND players.user_id = $2
)`
	args := []any{
		teamMatchID, // $1
		userID,      // $2
	}

	var isOnRoster bool
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&isOnRoster); err != nil {
		return false, fmt.Errorf("matches: check roster user of team match %s: %w", teamMatchID, err)
	}
	return isOnRoster, nil
}
