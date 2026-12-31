package divisions

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

func (r *repository) ListDivisions(ctx context.Context, params ListDivisionsServiceParams) ([]Division, error) {
	var (
		filters = []string{"NOT divisions.is_deleted"}
		args    []any
	)
	if params.SessionID != "" {
		args = append(args, params.SessionID)
		filters = append(filters, fmt.Sprintf("divisions.session_id = $%d", len(args)))
	}
	if after := params.Page.After; after != nil {
		args = append(args, after.LastValue, after.LastID)
		filters = append(filters, fmt.Sprintf("(divisions.name, divisions.id) > ($%d::text, $%d::uuid)",
			len(args)-1, len(args)))
	}
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf("SELECT %s FROM %s WHERE %s ORDER BY divisions.name, divisions.id LIMIT $%d",
		divisionColumns, divisionTables, strings.Join(filters, " AND "), len(args))

	divisions, err := repo.QueryAll[Division](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("divisions: list divisions: %w", err)
	}
	return divisions, nil
}

func (r *repository) GetDivisionByID(ctx context.Context, id string) (*Division, error) {
	const query = `SELECT ` + divisionColumns + ` FROM ` + divisionTables + ` WHERE divisions.id = $1 AND NOT divisions.is_deleted`
	args := []any{
		id,
	}

	division, err := repo.QueryOne[Division](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDivisionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("divisions: get division %s: %w", id, err)
	}
	return division, nil
}

// HasMatchesByID is whether the division has any published fixture; its format is then fixed.
func (r *repository) HasMatchesByID(ctx context.Context, id string) (bool, error) {
	const query = `SELECT EXISTS (SELECT 1 FROM team_matches WHERE division_id = $1 AND status <> 'DRAFT')`
	args := []any{
		id,
	}

	var hasMatches bool
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&hasMatches); err != nil {
		return false, fmt.Errorf("divisions: check matches of division %s: %w", id, err)
	}
	return hasMatches, nil
}

func (r *repository) HasPublishedScheduleByID(ctx context.Context, id string) (bool, error) {
	const query = `SELECT EXISTS (SELECT 1 FROM division_schedules WHERE division_id = $1 AND status = 'PUBLISHED')`
	args := []any{
		id,
	}

	var hasPublishedSchedule bool
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&hasPublishedSchedule); err != nil {
		return false, fmt.Errorf("divisions: check published schedule of division %s: %w", id, err)
	}
	return hasPublishedSchedule, nil
}

// HasClashPlayersByPlayDay is whether any of the division's active players is also on an
// active team of another division of the same session that plays on playDay: moving the
// division to that night would put them in two places at once.
func (r *repository) HasClashPlayersByPlayDay(ctx context.Context, id string, playDay int16) (bool, error) {
	const query = `
SELECT EXISTS (
    SELECT 1
    FROM divisions this
    JOIN team_rosters mine      ON mine.division_id = this.id AND mine.left_at IS NULL
    JOIN teams my_team          ON my_team.id = mine.team_id AND NOT my_team.is_deleted
    JOIN team_rosters theirs    ON theirs.player_id = mine.player_id AND theirs.left_at IS NULL
                               AND theirs.division_id <> this.id
    JOIN teams their_team       ON their_team.id = theirs.team_id AND NOT their_team.is_deleted
    JOIN divisions other        ON other.id = theirs.division_id
                               AND other.session_id = this.session_id
                               AND other.play_day = $2
                               AND NOT other.is_deleted
    WHERE this.id = $1
)`
	args := []any{
		id,      // $1 division id
		playDay, // $2 the night asked for
	}

	var hasClashPlayers bool
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&hasClashPlayers); err != nil {
		return false, fmt.Errorf("divisions: check clash players by play day of division %s: %w", id, err)
	}
	return hasClashPlayers, nil
}
