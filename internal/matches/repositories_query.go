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

// GetRosterTeamIDByTeamMatchID is the team of the team match whose active roster holds the
// account's player. A player is on one active roster per division, so there is at most one.
// bypassRoster skips the players.user_id check, so the home team comes first, then the away team.
func (r *repository) GetRosterTeamIDByTeamMatchID(ctx context.Context, teamMatchID, userID string, bypassRoster bool) (string, error) {
	const query = `
SELECT team_rosters.team_id
FROM team_matches
JOIN team_rosters ON team_rosters.division_id = team_matches.division_id
                 AND team_rosters.team_id IN (team_matches.home_team_id, team_matches.away_team_id)
                 AND team_rosters.left_at IS NULL
JOIN players      ON players.id = team_rosters.player_id AND NOT players.is_deleted
WHERE team_matches.id = $1 AND ($3 OR players.user_id = $2)
ORDER BY team_rosters.team_id = team_matches.home_team_id DESC
LIMIT 1`
	args := []any{
		teamMatchID,  // $1 team_matches.id
		userID,       // $2 players.user_id
		bypassRoster, // $3 skip the players.user_id check
	}

	var teamID string
	err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&teamID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotOnTeamMatchRoster
	}
	if err != nil {
		return "", fmt.Errorf("matches: get roster team of user in team match %s: %w", teamMatchID, err)
	}
	return teamID, nil
}

// GetUserByID is the account with the codes of its roles. A soft-deleted role is left out, as
// it grants nothing.
func (r *repository) GetUserByID(ctx context.Context, userID string) (*User, error) {
	const query = `
SELECT
    users.id AS id,
    COALESCE(
        array_agg(roles.code ORDER BY roles.code) FILTER (WHERE roles.id IS NOT NULL),
        '{}'
    )        AS role_codes
FROM users
LEFT JOIN users_roles ON users_roles.user_id = users.id
LEFT JOIN roles       ON roles.id = users_roles.role_id AND NOT roles.is_deleted
WHERE users.id = $1
GROUP BY users.id`
	args := []any{
		userID,
	}

	user, err := repo.QueryOne[User](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("matches: get user %s: %w", userID, err)
	}
	return user, nil
}

// ListPutUpRosterPlayersByTeamID is the team's active roster in the team match's division,
// each player with the match orders of that play day the team already put them up for.
func (r *repository) ListPutUpRosterPlayersByTeamID(ctx context.Context, teamMatchID, teamID string) ([]PutUpRosterPlayer, error) {
	const query = `
SELECT
    players.id          AS player_id,
    players.member_id   AS member_id,
    players.full_name   AS full_name,
    players.skill_level AS skill_level,
    COALESCE(
        array_agg(player_matches.match_order ORDER BY player_matches.match_order)
            FILTER (WHERE player_matches.id IS NOT NULL),
        '{}'
    )                   AS played_match_orders
FROM team_matches
JOIN team_rosters ON team_rosters.division_id = team_matches.division_id
                 AND team_rosters.team_id = $2
                 AND team_rosters.left_at IS NULL
JOIN players      ON players.id = team_rosters.player_id AND NOT players.is_deleted
LEFT JOIN player_matches
       ON player_matches.team_match_id = team_matches.id
      AND players.id = CASE WHEN team_matches.home_team_id = $2
                            THEN player_matches.home_player_id
                            ELSE player_matches.away_player_id END
WHERE team_matches.id = $1
GROUP BY players.id
ORDER BY players.full_name, players.id`
	args := []any{
		teamMatchID, // $1
		teamID,      // $2
	}

	players, err := repo.QueryAll[PutUpRosterPlayer](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("matches: list put-up roster of team %s in team match %s: %w", teamID, teamMatchID, err)
	}
	return players, nil
}

// GetPutUpSkillLevelUsedByTeamID adds up the skill levels, as snapshotted at put-up, of every
// player the team has put up in the team match so far. A player who plays twice counts twice.
func (r *repository) GetPutUpSkillLevelUsedByTeamID(ctx context.Context, teamMatchID, teamID string) (int, error) {
	const query = `
SELECT COALESCE(SUM(
    CASE WHEN team_matches.home_team_id = $2
         THEN player_matches.home_skill_level
         ELSE player_matches.away_skill_level END
), 0)
FROM player_matches
JOIN team_matches ON team_matches.id = player_matches.team_match_id
WHERE player_matches.team_match_id = $1`
	args := []any{
		teamMatchID, // $1
		teamID,      // $2
	}

	skillLevelUsed, err := repo.QueryCount(ctx, r.conn(ctx), query, args...)
	if err != nil {
		return 0, fmt.Errorf("matches: get put-up skill level used by team %s in team match %s: %w", teamID, teamMatchID, err)
	}
	return int(skillLevelUsed), nil
}

func (r *repository) LockTeamMatchByID(ctx context.Context, id string) (*TeamMatch, error) {
	const query = `SELECT ` + teamMatchColumns + ` FROM ` + teamMatchTables + `
WHERE team_matches.id = $1
FOR UPDATE OF team_matches`
	args := []any{
		id,
	}

	teamMatch, err := repo.QueryOne[TeamMatch](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTeamMatchNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("matches: lock team match %s: %w", id, err)
	}
	return teamMatch, nil
}

func (r *repository) ListPlayerMatchesByTeamMatchID(ctx context.Context, teamMatchID string) ([]PlayerMatch, error) {
	const query = `SELECT ` + playerMatchColumns + ` FROM ` + playerMatchTables + `
WHERE player_matches.team_match_id = $1
ORDER BY player_matches.match_order`
	args := []any{
		teamMatchID,
	}

	playerMatches, err := repo.QueryAll[PlayerMatch](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("matches: list player matches of team match %s: %w", teamMatchID, err)
	}
	return playerMatches, nil
}

func (r *repository) GetPlayerMatchByMatchOrder(ctx context.Context, teamMatchID string, matchOrder int) (*PlayerMatch, error) {
	const query = `SELECT ` + playerMatchColumns + ` FROM ` + playerMatchTables + `
WHERE player_matches.team_match_id = $1 AND player_matches.match_order = $2`
	args := []any{
		teamMatchID, // $1
		matchOrder,  // $2
	}

	playerMatch, err := repo.QueryOne[PlayerMatch](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPlayerMatchNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("matches: get player match %d of team match %s: %w", matchOrder, teamMatchID, err)
	}
	return playerMatch, nil
}
