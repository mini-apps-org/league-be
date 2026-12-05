package players

// Reads. ListPlayers and CountPlayers share playerListFilters.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// activeTeamThisSession matches an active roster entry of player p on a live team in the
// current session. Callers append extra predicates before closing the EXISTS.
const activeTeamThisSession = `
SELECT 1 FROM team_rosters r
JOIN teams t ON t.id = r.team_id AND NOT t.is_deleted
JOIN divisions d ON d.id = r.division_id
WHERE r.player_id = p.id
  AND r.left_at IS NULL
  AND r.division_id IN (` + currentSessionDivisionIDs + `)`

func (r *repository) GetPlayerByID(ctx context.Context, id string) (*Player, error) {
	const query = `SELECT ` + playerColumns + ` FROM players WHERE id = $1 AND NOT is_deleted`
	args := []any{
		id,
	}

	player, err := repo.QueryOne[Player](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPlayerNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("players: get player %s: %w", id, err)
	}
	return player, nil
}

// GetPlayerByIDForUpdate locks the row until the caller's transaction ends, so the old
// skill level written to skill_level_history is the one the update replaces.
func (r *repository) GetPlayerByIDForUpdate(ctx context.Context, id string) (*Player, error) {
	const query = `SELECT ` + playerColumns + ` FROM players WHERE id = $1 AND NOT is_deleted FOR UPDATE`
	args := []any{
		id,
	}

	player, err := repo.QueryOne[Player](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPlayerNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("players: lock player %s: %w", id, err)
	}
	return player, nil
}

func (r *repository) ListPlayers(ctx context.Context, params ListPlayersServiceParams) ([]Player, error) {
	filters, args := playerListFilters(params)

	column, columnType := playerSortColumn(params.Sort.Field)
	if after := params.Page.After; after != nil {
		args = append(args, after.LastValue, after.LastID)
		var (
			operator             = params.Sort.KeysetOperator() // ">" ascending, "<" descending
			lastValuePlaceholder = len(args) - 1                // $n of after.LastValue
			lastIDPlaceholder    = len(args)                    // $n of after.LastID
		)
		// Rows after the cursor's row in this sort, e.g. (skill_level, id) < ($1::smallint, $2::uuid).
		keysetFilter := fmt.Sprintf("(p.%s, p.id) %s ($%d::%s, $%d::uuid)",
			column, operator, lastValuePlaceholder, columnType, lastIDPlaceholder)
		filters = append(filters, keysetFilter)
	}
	// Limit+1 is a lookahead: its presence tells the service a next page exists.
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf("SELECT %s FROM players p WHERE %s ORDER BY p.%s %s, p.id %s LIMIT $%d",
		playerColumns, strings.Join(filters, " AND "),
		column, params.Sort.Direction(), params.Sort.Direction(), len(args))

	players, err := repo.QueryAll[Player](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("players: list players: %w", err)
	}
	return players, nil
}

// CountPlayers counts the players ListPlayers pages through: the same filters, without the
// cursor's keyset predicate or the limit.
func (r *repository) CountPlayers(ctx context.Context, params ListPlayersServiceParams) (int64, error) {
	filters, args := playerListFilters(params)
	query := fmt.Sprintf("SELECT count(*) FROM players p WHERE %s", strings.Join(filters, " AND "))

	total, err := repo.QueryCount(ctx, r.conn(ctx), query, args...)
	if err != nil {
		return 0, fmt.Errorf("players: count players: %w", err)
	}
	return total, nil
}

// playerListFilters builds a player list's WHERE clauses over players p and their args.
// ListPlayers and CountPlayers both start from it, so a page and its total agree.
func playerListFilters(params ListPlayersServiceParams) (filters []string, args []any) {
	filters = []string{"NOT p.is_deleted"}
	add := func(clause string, value any) {
		args = append(args, value)
		filters = append(filters, fmt.Sprintf(clause, len(args)))
	}

	if params.Query != "" {
		add(`(p.full_name ILIKE '%%' || $%[1]d || '%%' OR p.member_id LIKE $%[1]d || '%%')`, common.EscapeLike(params.Query))
	}
	if params.SkillLevel != 0 {
		add("p.skill_level = $%d", params.SkillLevel)
	}
	if params.IsPaid != nil {
		add("p.is_paid = $%d", *params.IsPaid)
	}
	if params.Status != "" {
		add("p.status = $%d", params.Status)
	}
	if params.TeamID != "" {
		add(`EXISTS (
    SELECT 1 FROM team_rosters r
    JOIN teams t ON t.id = r.team_id AND NOT t.is_deleted
    WHERE r.player_id = p.id AND r.left_at IS NULL AND r.team_id = $%d)`, params.TeamID)
	}
	if params.FreeAgent {
		filters = append(filters, "NOT EXISTS ("+activeTeamThisSession+")")
	}
	if params.FreeOn != 0 {
		add("NOT EXISTS ("+activeTeamThisSession+" AND d.play_day = $%d)", params.FreeOn)
	}
	return filters, args
}

// playerSortColumn maps an allowed sort field to its column and the type a cursor's text
// value is cast to. id always follows it, so rows with the same value keep one order and
// a page boundary never skips or repeats one. Keep in step with playerSortValue.
func playerSortColumn(field string) (column, columnType string) {
	switch field {
	case PlayerSortBySkillLevel:
		return "skill_level", "smallint"
	case PlayerSortByMemberID:
		return "member_id", "text"
	case PlayerSortByCreatedAt:
		return "created_at", "timestamptz"
	default:
		return "full_name", "text"
	}
}

// ListActiveTeamsByPlayerIDs returns the active teams in the current session of every player in
// playerIDs, in one query, so a page of players costs one round trip rather than one each.
func (r *repository) ListActiveTeamsByPlayerIDs(ctx context.Context, playerIDs []string) ([]PlayerTeam, error) {
	const query = `
SELECT
    r.player_id                                     AS player_id,
    t.id                                            AS team_id,
    t.team_code                                     AS team_code,
    t.name                                          AS team_name,
    d.id                                            AS division_id,
    d.name                                          AS division_name,
    d.play_day                                      AS play_day,
    COALESCE(t.captain_player_id = r.player_id, false) AS is_captain,
    r.joined_at                                     AS joined_at,
    COALESCE(ps.matches_played, 0)::bigint          AS matches_played,
    COALESCE(ps.matches_won, 0)::bigint             AS matches_won,
    COALESCE(ps.total_points, 0)::bigint            AS total_points
FROM team_rosters r
JOIN teams t ON t.id = r.team_id AND NOT t.is_deleted
JOIN divisions d ON d.id = r.division_id
LEFT JOIN players_stats ps ON ps.player_id = r.player_id AND ps.division_id = r.division_id
WHERE r.player_id = ANY($1::uuid[])
  AND r.left_at IS NULL
  AND r.division_id IN (` + currentSessionDivisionIDs + `)
ORDER BY r.player_id, t.created_at, t.id`
	args := []any{
		playerIDs, // $1 player ids
	}

	teams, err := repo.QueryAll[PlayerTeam](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("players: list active teams of %d players: %w", len(playerIDs), err)
	}
	return teams, nil
}

// GetPlayerSeasonStats sums the player's stats over the current session's divisions; zeros
// when they have none.
func (r *repository) GetPlayerSeasonStats(ctx context.Context, id string) (*PlayerSeasonStats, error) {
	const query = `
SELECT
    COALESCE(sum(matches_played), 0)::bigint AS matches_played,
    COALESCE(sum(matches_won), 0)::bigint    AS matches_won,
    COALESCE(sum(total_points), 0)::bigint   AS total_points
FROM players_stats
WHERE player_id = $1
  AND division_id IN (` + currentSessionDivisionIDs + `)`
	args := []any{
		id,
	}

	stats, err := repo.QueryOne[PlayerSeasonStats](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("players: get season stats of player %s: %w", id, err)
	}
	return stats, nil
}

// ListPlayerPastTeams pages the player's closed roster entries, newest first by left_at.
// A team deleted since keeps its row here: the stint still happened.
func (r *repository) ListPlayerPastTeams(ctx context.Context, id string, page model.CursorParams) ([]PlayerPastTeam, error) {
	filters := []string{"r.player_id = $1", "r.left_at IS NOT NULL"}
	args := []any{
		id, // $1 player_id
	}
	if after := page.After; after != nil {
		args = append(args, after.LastValue, after.LastID)
		filters = append(filters, fmt.Sprintf("(r.left_at, r.id) < ($%d::timestamptz, $%d::uuid)", len(args)-1, len(args)))
	}
	args = append(args, page.Limit+1)

	query := fmt.Sprintf(`
SELECT
    r.id         AS id,
    t.id         AS team_id,
    t.team_code  AS team_code,
    t.name       AS team_name,
    d.id         AS division_id,
    d.name       AS division_name,
    s.name       AS session_name,
    r.joined_at  AS joined_at,
    r.left_at    AS left_at
FROM team_rosters r
JOIN teams t ON t.id = r.team_id
JOIN divisions d ON d.id = r.division_id
JOIN league_sessions s ON s.id = d.session_id
WHERE %s
ORDER BY r.left_at DESC, r.id DESC
LIMIT $%d`, strings.Join(filters, " AND "), len(args))

	pastTeams, err := repo.QueryAll[PlayerPastTeam](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("players: list past teams of player %s: %w", id, err)
	}
	return pastTeams, nil
}

// GetPlayersSummary counts the strip above the players list over every live player. It
// ignores the list's filters.
func (r *repository) GetPlayersSummary(ctx context.Context) (*PlayersSummary, error) {
	const query = `
WITH active_teams AS (
    SELECT r.player_id, count(*) AS team_count
    FROM team_rosters r
    JOIN teams t ON t.id = r.team_id AND NOT t.is_deleted
    WHERE r.left_at IS NULL
      AND r.division_id IN (` + currentSessionDivisionIDs + `)
    GROUP BY r.player_id
)
SELECT
    count(*)                                     AS total,
    count(*) FILTER (WHERE NOT p.is_paid)        AS unpaid,
    count(*) FILTER (WHERE a.team_count IS NULL) AS free_agents,
    count(*) FILTER (WHERE a.team_count >= 2)    AS multi_team
FROM players p
LEFT JOIN active_teams a ON a.player_id = p.id
WHERE NOT p.is_deleted`

	summary, err := repo.QueryOne[PlayersSummary](ctx, r.conn(ctx), query)
	if err != nil {
		return nil, fmt.Errorf("players: get players summary: %w", err)
	}
	return summary, nil
}
