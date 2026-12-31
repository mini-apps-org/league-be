package teams

// Reads. ListTeams and CountTeams share teamListFilters.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

func (r *repository) GetTeamByID(ctx context.Context, id string) (*Team, error) {
	const query = `SELECT ` + teamColumns + ` FROM teams WHERE id = $1 AND NOT is_deleted`
	args := []any{
		id,
	}

	team, err := repo.QueryOne[Team](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTeamNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("teams: get team %s: %w", id, err)
	}
	return team, nil
}

func (r *repository) ListTeams(ctx context.Context, params ListTeamsServiceParams) ([]Team, error) {
	filters, args := teamListFilters(params)

	column, columnType := teamSortColumn(params.Sort.Field)
	if after := params.Page.After; after != nil {
		args = append(args, after.LastValue, after.LastID)
		var (
			operator             = params.Sort.KeysetOperator() // ">" ascending, "<" descending
			lastValuePlaceholder = len(args) - 1                // $n of after.LastValue
			lastIDPlaceholder    = len(args)                    // $n of after.LastID
		)
		// Rows after the cursor's row in this sort, e.g. (name, id) < ($1::text, $2::uuid).
		keysetFilter := fmt.Sprintf("(%s, id) %s ($%d::%s, $%d::uuid)",
			column, operator, lastValuePlaceholder, columnType, lastIDPlaceholder)
		filters = append(filters, keysetFilter)
	}
	// Limit+1 is a lookahead: its presence tells the service a next page exists.
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf("SELECT %s FROM teams WHERE %s ORDER BY %s %s, id %s LIMIT $%d",
		teamColumns, strings.Join(filters, " AND "),
		column, params.Sort.Direction(), params.Sort.Direction(), len(args))

	teams, err := repo.QueryAll[Team](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("teams: list teams: %w", err)
	}
	return teams, nil
}

// CountTeams counts the teams ListTeams pages through: the same filters, without the
// cursor's keyset predicate or the limit.
func (r *repository) CountTeams(ctx context.Context, params ListTeamsServiceParams) (int64, error) {
	filters, args := teamListFilters(params)
	query := fmt.Sprintf("SELECT count(*) FROM teams WHERE %s", strings.Join(filters, " AND "))

	total, err := repo.QueryCount(ctx, r.conn(ctx), query, args...)
	if err != nil {
		return 0, fmt.Errorf("teams: count teams: %w", err)
	}
	return total, nil
}

// teamListFilters builds a team list's WHERE clauses and their args. ListTeams and
// CountTeams both start from it, so a page and its total apply the same filters.
func teamListFilters(params ListTeamsServiceParams) (filters []string, args []any) {
	filters = []string{"NOT is_deleted"}
	add := func(clause string, value any) {
		args = append(args, value)
		filters = append(filters, fmt.Sprintf(clause, len(args)))
	}

	if params.DivisionID != "" {
		add("division_id = $%d", params.DivisionID)
	}
	if params.VenueID != "" {
		add("venue_id = $%d", params.VenueID)
	}
	if params.Query != "" {
		add(`(name ILIKE '%%' || $%[1]d || '%%' OR team_code ILIKE '%%' || $%[1]d || '%%')`, common.EscapeLike(params.Query))
	}
	return filters, args
}

// GetTeamInDivision is the live team, only when it belongs to that division.
func (r *repository) GetTeamInDivision(ctx context.Context, divisionID, teamID string) (*Team, error) {
	const query = `SELECT ` + teamColumns + ` FROM teams WHERE division_id = $1 AND id = $2 AND NOT is_deleted`
	args := []any{
		divisionID, // $1 division_id
		teamID,     // $2 id
	}

	team, err := repo.QueryOne[Team](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTeamNotInDivision
	}
	if err != nil {
		return nil, fmt.Errorf("teams: get team %s in division %s: %w", teamID, divisionID, err)
	}
	return team, nil
}

// IsActiveTeamPlayer reports whether the player is on the team's active roster in any
// division.
func (r *repository) IsActiveTeamPlayer(ctx context.Context, teamID, playerID string) (bool, error) {
	const query = `
SELECT EXISTS (
    SELECT 1 FROM team_rosters
    WHERE team_id = $1 AND player_id = $2 AND left_at IS NULL
)`
	args := []any{
		teamID,   // $1 team_id
		playerID, // $2 player_id
	}

	var isActive bool
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&isActive); err != nil {
		return false, fmt.Errorf("teams: check player %s on team %s: %w", playerID, teamID, err)
	}
	return isActive, nil
}

// teamSortColumn maps an allowed sort field to its column and the type a cursor's text
// value is cast to. id always follows it, so rows with the same value keep one order and
// a page boundary never skips or repeats one. Keep in step with teamSortValue.
func teamSortColumn(field string) (column, columnType string) {
	switch field {
	case TeamSortByName:
		return "name", "text"
	case TeamSortByCreatedAt:
		return "created_at", "timestamptz"
	default:
		return "team_code", "text"
	}
}

// LockDivisionsByTeamIDs holds the teams' divisions against a schedule write, which locks the
// division FOR UPDATE, until the transaction ends. Call it with a txCtx, before
// ListPublishedScheduleTeamIDs: that later statement then sees a publish this one waited for.
func (r *repository) LockDivisionsByTeamIDs(ctx context.Context, teamIDs []string) error {
	const query = `
SELECT id FROM divisions
WHERE id IN (SELECT division_id FROM teams WHERE id = ANY($1::uuid[]))
ORDER BY id
FOR SHARE`
	args := []any{
		teamIDs,
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("teams: lock divisions of teams: %w", err)
	}
	return nil
}

// ListPublishedScheduleTeamIDs is which of the live teams have a match or a bye in a published
// schedule.
func (r *repository) ListPublishedScheduleTeamIDs(ctx context.Context, teamIDs []string) ([]string, error) {
	const query = `
SELECT teams.id::text
FROM teams
JOIN division_schedules ON division_schedules.division_id = teams.division_id
                       AND division_schedules.status = 'PUBLISHED'
WHERE teams.id = ANY($1::uuid[]) AND NOT teams.is_deleted
  AND EXISTS (
      SELECT 1 FROM team_matches
      WHERE team_matches.division_id = teams.division_id
        AND teams.id IN (team_matches.home_team_id, team_matches.away_team_id)
  )`
	args := []any{
		teamIDs,
	}

	ids, err := repo.QueryStrings(ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("teams: list teams in a published schedule: %w", err)
	}
	return ids, nil
}
