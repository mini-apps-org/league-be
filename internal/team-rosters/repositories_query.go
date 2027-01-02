package roster

// Reads. A roster list and its count share rosterListFilters.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
	"github.com/nguyentanvinh/league-be/internal/teams"
)

// rosterPlayerSelect reads active rows; callers add the tr.division_id and tr.team_id filters.
const rosterPlayerSelect = `
SELECT
    tr.id                                           AS roster_id,
    tr.division_id                                  AS division_id,
    tr.team_id                                      AS team_id,
    p.id                                            AS player_id,
    p.member_id                                     AS member_id,
    p.full_name                                     AS full_name,
    p.skill_level                                   AS skill_level,
    p.is_paid                                       AS is_paid,
    (t.captain_player_id IS NOT DISTINCT FROM p.id) AS is_captain,
    COALESCE(ps.matches_played, 0)                  AS matches_played,
    COALESCE(ps.matches_won, 0)                     AS matches_won,
    COALESCE(ps.total_points, 0)                    AS total_points,
    tr.joined_at                                    AS joined_at
FROM team_rosters tr
JOIN teams t   ON t.id = tr.team_id
JOIN players p ON p.id = tr.player_id
LEFT JOIN players_stats ps ON ps.player_id = p.id AND ps.division_id = tr.division_id
WHERE tr.left_at IS NULL`

func (r *repository) ListRosterPlayersByTeamID(ctx context.Context, params ListRosterPlayersServiceParams) ([]RosterPlayer, error) {
	filters, args := rosterListFilters(params)

	column, columnType := rosterSortColumn(params.Sort.Field)
	if after := params.Page.After; after != nil {
		args = append(args, after.LastValue, after.LastID)
		operator := params.Sort.KeysetOperator() // ">" ascending, "<" descending
		// Rows after the cursor's row in this sort, e.g. (p.full_name, p.id) > (?::text, ?::uuid).
		keysetFilter := fmt.Sprintf("(%s, p.id) %s (?::%s, ?::uuid)", column, operator, columnType)
		filters = append(filters, keysetFilter)
	}
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf("%s\n  AND %s\nORDER BY %s %s, p.id %s\nLIMIT ?",
		rosterPlayerSelect, strings.Join(filters, " AND "),
		column, params.Sort.Direction(), params.Sort.Direction())

	players, err := repo.QueryAll[RosterPlayer](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("roster: list roster of team %s in division %s: %w", params.TeamID, params.DivisionID, err)
	}
	return players, nil
}

// rosterPlayerCount joins only what rosterListFilters reads; other joins don't change it.
const rosterPlayerCount = `
SELECT count(*)
FROM team_rosters tr
JOIN players p ON p.id = tr.player_id
WHERE tr.left_at IS NULL`

// CountRosterPlayersByTeamID counts the list's rows, without the cursor or the limit.
func (r *repository) CountRosterPlayersByTeamID(ctx context.Context, params ListRosterPlayersServiceParams) (int64, error) {
	filters, args := rosterListFilters(params)
	query := fmt.Sprintf("%s\n  AND %s", rosterPlayerCount, strings.Join(filters, " AND "))

	total, err := repo.QueryCount(ctx, r.conn(ctx), query, args...)
	if err != nil {
		return 0, fmt.Errorf("roster: count roster of team %s in division %s: %w", params.TeamID, params.DivisionID, err)
	}
	return total, nil
}

// rosterListFilters builds the WHERE clauses and args of the roster list and its count.
func rosterListFilters(params ListRosterPlayersServiceParams) (filters []string, args []any) {
	add := func(clause string, values ...any) {
		args = append(args, values...)
		filters = append(filters, clause)
	}

	add("tr.division_id = ?", params.DivisionID)
	add("tr.team_id = ?", params.TeamID)
	if params.Query != "" {
		search := common.EscapeLike(params.Query)
		add(`(p.full_name ILIKE '%' || ? || '%' OR p.member_id LIKE '%' || ? || '%')`, search, search)
	}
	return filters, args
}

func (r *repository) GetRosterPlayer(ctx context.Context, params RosterEntryServiceParams) (*RosterPlayer, error) {
	const query = rosterPlayerSelect + `
  AND tr.division_id = ?
  AND tr.team_id = ?
  AND tr.player_id = ?`
	args := []any{
		params.DivisionID, // division_id
		params.TeamID,     // team_id
		params.PlayerID,   // player_id
	}

	player, err := repo.QueryOne[RosterPlayer](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRosterPlayerNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("roster: get roster player %s on team %s: %w", params.PlayerID, params.TeamID, err)
	}
	return player, nil
}

// GetPlayerIDByUserID returns the player linked to an account, or ErrPlayerNotFound.
func (r *repository) GetPlayerIDByUserID(ctx context.Context, userID string) (string, error) {
	const query = `SELECT id FROM players WHERE user_id = ?`
	args := []any{
		userID,
	}

	var playerID string
	err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&playerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrPlayerNotFound
	}
	if err != nil {
		return "", fmt.Errorf("roster: get player of user %s: %w", userID, err)
	}
	return playerID, nil
}

func (r *repository) IsPaidPlayer(ctx context.Context, playerID string) (bool, error) {
	// A soft-deleted player is not found, so they cannot be added to a roster.
	const query = `SELECT is_paid FROM players WHERE id = ? AND NOT is_deleted`
	args := []any{
		playerID,
	}

	var isPaid bool
	err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&isPaid)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrPlayerNotFound
	}
	if err != nil {
		return false, fmt.Errorf("roster: check player %s paid: %w", playerID, err)
	}
	return isPaid, nil
}

// rosterSortColumn maps a sort field to its column; stats sort as shown (0, not NULL).
// Keep in step with rosterSortValue.
func rosterSortColumn(field string) (column, columnType string) {
	switch field {
	case RosterSortByMemberID:
		return "p.member_id", "text"
	case RosterSortBySkillLevel:
		return "p.skill_level", "integer"
	case RosterSortByMatchesPlayed:
		return "COALESCE(ps.matches_played, 0)", "integer"
	case RosterSortByMatchesWon:
		return "COALESCE(ps.matches_won, 0)", "integer"
	case RosterSortByTotalPoints:
		return "COALESCE(ps.total_points, 0)", "integer"
	case RosterSortByJoinedAt:
		return "tr.joined_at", "timestamptz"
	default:
		return "p.full_name", "text"
	}
}

// ListRosterEventsByTeamID pages a team's history in a division, newest first; id breaks ties.
func (r *repository) ListRosterEventsByTeamID(ctx context.Context, params ListRosterEventsServiceParams) ([]RosterEvent, error) {
	args := []any{
		params.DivisionID, // division_id
		params.TeamID,     // team_id
	}
	keysetFilter := ""
	if after := params.Page.After; after != nil {
		args = append(args,
			after.LastValue, // created_at of the cursor's row
			after.LastID,    // id of the cursor's row
		)
		keysetFilter = "\n  AND (e.created_at, e.id) < (?::timestamptz, ?::uuid)"
	}
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf(`
SELECT
    e.id               AS id,
    e.division_id      AS division_id,
    e.team_id          AS team_id,
    e.event_type       AS event_type,
    e.player_id        AS player_id,
    p.full_name        AS player_name,
    e.transfer_team_id AS related_team_id,
    e.changed_by       AS changed_by,
    u.name             AS changed_by_name,
    e.created_at       AS created_at
FROM team_roster_events e
LEFT JOIN players p ON p.id = e.player_id
LEFT JOIN users u   ON u.id = e.changed_by
WHERE e.division_id = ?
  AND e.team_id = ?%s
ORDER BY e.created_at DESC, e.id DESC
LIMIT ?`, keysetFilter)

	events, err := repo.QueryAll[RosterEvent](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("roster: list history of team %s in division %s: %w", params.TeamID, params.DivisionID, err)
	}
	return events, nil
}

// GetRosterSummaryByTeamID totals the team's active roster in the division.
func (r *repository) GetRosterSummaryByTeamID(ctx context.Context, divisionID, teamID string) (*RosterSummary, error) {
	const query = `
SELECT
    count(*)                               AS active_players,
    count(*) FILTER (WHERE NOT p.is_paid)  AS unpaid_players
FROM team_rosters tr
JOIN players p ON p.id = tr.player_id
WHERE tr.division_id = ?
  AND tr.team_id = ?
  AND tr.left_at IS NULL`
	args := []any{
		divisionID, // division_id
		teamID,     // team_id
	}

	summary, err := repo.QueryOne[RosterSummary](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("roster: summarise roster of team %s in division %s: %w", teamID, divisionID, err)
	}
	return summary, nil
}

// GetRosterConfirmationByTeamID reads the confirmation from the change log: a roster is
// confirmed while its latest event is CONFIRMED.
func (r *repository) GetRosterConfirmationByTeamID(ctx context.Context, divisionID, teamID string) (*RosterConfirmation, error) {
	const query = `
SELECT
    t.division_id,
    t.id AS team_id,
    latest.created_at AS roster_confirmed_at,
    latest.changed_by AS roster_confirmed_by
FROM teams t
LEFT JOIN LATERAL (
    SELECT e.event_type, e.created_at, e.changed_by
    FROM team_roster_events e
    WHERE e.division_id = t.division_id AND e.team_id = t.id
    ORDER BY e.created_at DESC, e.id DESC
    LIMIT 1
) latest ON latest.event_type = ?
WHERE t.division_id = ? AND t.id = ? AND NOT t.is_deleted`
	args := []any{
		RosterEventConfirmed, // event_type
		divisionID,           // division_id
		teamID,               // team_id
	}

	confirmation, err := repo.QueryOne[RosterConfirmation](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, teams.ErrTeamNotInDivision
	}
	if err != nil {
		return nil, fmt.Errorf("roster: get confirmation of team %s in division %s: %w", teamID, divisionID, err)
	}
	return confirmation, nil
}
