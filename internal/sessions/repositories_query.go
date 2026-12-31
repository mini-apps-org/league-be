package sessions

// Reads: the default league, gets, lists and counts of sessions, and a session's weeks.
// ListSessions and CountSessions share sessionListFilters, so a page and its total
// apply the same filters. Every read hides soft-deleted sessions.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

// GetDefaultLeagueID resolves the one ACTIVE league the MVP runs. LIMIT 2 is enough to
// tell "exactly one" from "more than one".
func (r *repository) GetDefaultLeagueID(ctx context.Context) (string, error) {
	const query = `SELECT id FROM leagues WHERE status = $1 ORDER BY id LIMIT 2`
	args := []any{
		string(config.LeagueStatusActive),
	}

	ids, err := repo.QueryStrings(ctx, r.conn(ctx), query, args...)
	if err != nil {
		return "", fmt.Errorf("sessions: get default league: %w", err)
	}
	if len(ids) != 1 {
		return "", fmt.Errorf("%w: found %d", ErrNoDefaultLeague, len(ids))
	}
	return ids[0], nil
}

func (r *repository) ListSessions(ctx context.Context, leagueID string, params ListSessionsServiceParams) ([]Session, error) {
	filters, args := sessionListFilters(leagueID, params)

	column, columnType := sessionSortColumn(params.Sort.Field)
	if after := params.Page.After; after != nil {
		args = append(args, after.LastValue, after.LastID)
		var (
			operator             = params.Sort.KeysetOperator() // ">" ascending, "<" descending
			lastValuePlaceholder = len(args) - 1                // $n of after.LastValue
			lastIDPlaceholder    = len(args)                    // $n of after.LastID
		)
		// Rows after the cursor's row in this sort, e.g. (ls.starts_on, ls.id) < ($1::date, $2::uuid).
		keysetFilter := fmt.Sprintf("(%s, ls.id) %s ($%d::%s, $%d::uuid)",
			column, operator, lastValuePlaceholder, columnType, lastIDPlaceholder)
		filters = append(filters, keysetFilter)
	}
	// Limit+1 is a lookahead: its presence tells the service a next page exists.
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf("SELECT %s FROM league_sessions ls WHERE %s ORDER BY %s %s, ls.id %s LIMIT $%d",
		sessionColumns, strings.Join(filters, " AND "),
		column, params.Sort.Direction(), params.Sort.Direction(), len(args))

	sessions, err := repo.QueryAll[Session](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("sessions: list league sessions: %w", err)
	}
	return sessions, nil
}

// CountSessions counts the sessions ListSessions pages through: the same filters, without
// the cursor's keyset predicate or the limit.
func (r *repository) CountSessions(ctx context.Context, leagueID string, params ListSessionsServiceParams) (int64, error) {
	filters, args := sessionListFilters(leagueID, params)
	query := fmt.Sprintf("SELECT count(*) FROM league_sessions ls WHERE %s", strings.Join(filters, " AND "))

	total, err := repo.QueryCount(ctx, r.conn(ctx), query, args...)
	if err != nil {
		return 0, fmt.Errorf("sessions: count league sessions: %w", err)
	}
	return total, nil
}

func sessionListFilters(leagueID string, params ListSessionsServiceParams) (filters []string, args []any) {
	filters = []string{"NOT ls.is_deleted"}
	add := func(clause string, value any) {
		args = append(args, value)
		filters = append(filters, fmt.Sprintf(clause, len(args)))
	}

	add("ls.league_id = $%d", leagueID)
	if params.Query != "" {
		add(`ls.name ILIKE '%%' || $%d || '%%'`, common.EscapeLike(params.Query))
	}
	if params.SessionType != "" {
		add("ls.session_type = $%d", string(params.SessionType))
	}
	if params.SessionYear != 0 {
		add("ls.session_year = $%d", params.SessionYear)
	}
	if params.Status != "" {
		add("ls.status = $%d", string(params.Status))
	}
	return filters, args
}

func (r *repository) GetSessionByIDAndLeagueID(ctx context.Context, leagueID, sessionID string) (*Session, error) {
	return getSession(ctx, r.conn(ctx), leagueID, sessionID)
}

func getSession(ctx context.Context, conn db.Querier, leagueID, sessionID string) (*Session, error) {
	const query = `SELECT ` + sessionColumns + `
FROM league_sessions ls
WHERE ls.league_id = $1 AND ls.id = $2 AND NOT ls.is_deleted`
	args := []any{
		leagueID,  // $1 league_id
		sessionID, // $2 id
	}

	rows, err := conn.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sessions: get league session %s: %w", sessionID, err)
	}
	session, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[Session])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("sessions: get league session %s: %w", sessionID, err)
	}
	return &session, nil
}

// ListSessionWeeksByIDAndLeagueID checks the session first, so a missing session is a 404 rather
// than an empty list.
func (r *repository) ListSessionWeeksByIDAndLeagueID(ctx context.Context, leagueID, sessionID string) ([]SessionWeek, error) {
	const existsQuery = `
SELECT EXISTS (SELECT 1 FROM league_sessions WHERE league_id = $1 AND id = $2 AND NOT is_deleted)`
	existsArgs := []any{
		leagueID,  // $1 league_id
		sessionID, // $2 id
	}

	var exists bool
	if err := r.conn(ctx).QueryRow(ctx, existsQuery, existsArgs...).Scan(&exists); err != nil {
		return nil, fmt.Errorf("sessions: check league session %s: %w", sessionID, err)
	}
	if !exists {
		return nil, ErrSessionNotFound
	}

	// Bounded by the session's week numbers, a few dozen at most.
	const weeksQuery = `
SELECT
    tm.week_no                                    AS week_no,
    count(*)                                      AS match_count,
    count(*) FILTER (WHERE tm.status = 'PUBLISHED') AS submitted_count,
    min(tm.scheduled_at)                          AS first_scheduled_at
FROM team_matches tm
JOIN divisions d ON d.id = tm.division_id
WHERE d.session_id = $1 AND NOT d.is_deleted AND tm.status NOT IN ('DRAFT', 'BYE')
GROUP BY tm.week_no
ORDER BY tm.week_no`
	weeksArgs := []any{
		sessionID,
	}

	weeks, err := repo.QueryAll[SessionWeek](ctx, r.conn(ctx), weeksQuery, weeksArgs...)
	if err != nil {
		return nil, fmt.Errorf("sessions: list league session %s weeks: %w", sessionID, err)
	}
	return weeks, nil
}

// sessionSortColumn maps an allowed sort field to its column and the type a cursor's
// text value is cast to. ls.id always follows it, so rows with the same value keep one
// order and a page boundary never skips or repeats one. Keep in step with
// sessionSortValue.
func sessionSortColumn(field string) (column, columnType string) {
	switch field {
	case SessionSortByName:
		return "ls.name", "text"
	case SessionSortBySessionYear:
		return "ls.session_year", "smallint"
	default:
		return "ls.starts_on", "date"
	}
}
