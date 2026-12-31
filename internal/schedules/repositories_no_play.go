package schedules

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

const sessionPeriodQuery = `SELECT starts_on, ends_on FROM league_sessions WHERE id = $1 AND NOT is_deleted`

func (r *repository) GetSessionPeriodByID(ctx context.Context, sessionID string) (*SessionPeriod, error) {
	return r.querySessionPeriod(ctx, sessionPeriodQuery, sessionID)
}

// LockSessionByID holds the session row until the transaction ends, so two replacements of its
// no-play list can't mix.
func (r *repository) LockSessionByID(ctx context.Context, sessionID string) (*SessionPeriod, error) {
	return r.querySessionPeriod(ctx, sessionPeriodQuery+` FOR UPDATE`, sessionID)
}

func (r *repository) querySessionPeriod(ctx context.Context, query, sessionID string) (*SessionPeriod, error) {
	args := []any{
		sessionID,
	}

	period, err := repo.QueryOne[SessionPeriod](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("schedules: get session %s: %w", sessionID, err)
	}
	return period, nil
}

func (r *repository) ListSessionNoPlayDates(ctx context.Context, sessionID string) ([]SessionNoPlayDate, error) {
	const query = `
SELECT play_date, reason
FROM session_no_play_dates
WHERE session_id = $1
ORDER BY play_date`
	args := []any{
		sessionID,
	}

	dates, err := repo.QueryAll[SessionNoPlayDate](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list no-play dates of session %s: %w", sessionID, err)
	}
	return dates, nil
}

// ReplaceSessionNoPlayDates keeps created_by and created_at of a date that stays.
func (r *repository) ReplaceSessionNoPlayDates(ctx context.Context, sessionID, userID string, dates []SessionNoPlayDate) error {
	const query = `
WITH removed AS (
    DELETE FROM session_no_play_dates WHERE session_id = $1 AND play_date <> ALL($3::date[])
)
INSERT INTO session_no_play_dates (session_id, created_by, play_date, reason)
SELECT $1, $2, entry.play_date, entry.reason
FROM unnest($3::date[], $4::text[]) AS entry (play_date, reason)
ON CONFLICT (session_id, play_date) DO UPDATE SET reason = EXCLUDED.reason`
	playDates := make([]time.Time, 0, len(dates))
	reasons := make([]string, 0, len(dates))
	for _, date := range dates {
		playDates = append(playDates, date.PlayDate)
		reasons = append(reasons, date.Reason)
	}
	args := []any{
		sessionID, // $1 session_id
		userID,    // $2 created_by
		playDates, // $3 play_date
		reasons,   // $4 reason
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: replace no-play dates of session %s: %w", sessionID, err)
	}
	return nil
}

// ListAffectedDivisions is the session's divisions that play on the weekday of a changed date
// and have no entry of their own for it.
func (r *repository) ListAffectedDivisions(ctx context.Context, sessionID string, changedDates []time.Time) ([]AffectedDivision, error) {
	const query = `
SELECT divisions.id, divisions.name,
       COALESCE(division_schedules.status, 'NONE')           AS schedule_state,
       array_agg(changed.play_date ORDER BY changed.play_date) AS play_dates
FROM unnest($2::date[]) AS changed (play_date)
JOIN divisions ON divisions.session_id = $1 AND NOT divisions.is_deleted
              AND divisions.play_day = EXTRACT(ISODOW FROM changed.play_date)
LEFT JOIN division_schedules ON division_schedules.division_id = divisions.id
WHERE NOT EXISTS (
    SELECT 1 FROM division_no_play_dates
    WHERE division_no_play_dates.division_id = divisions.id
      AND division_no_play_dates.play_date = changed.play_date
)
GROUP BY divisions.id, division_schedules.status
ORDER BY divisions.name, divisions.id`
	args := []any{
		sessionID,    // $1 session_id
		changedDates, // $2 dates added or removed
	}

	divisions, err := repo.QueryAll[AffectedDivision](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list divisions affected in session %s: %w", sessionID, err)
	}
	return divisions, nil
}

// ListDivisionNoPlayDates merges the session's dates on the division's play day with the
// division's own entries, one line per date.
func (r *repository) ListDivisionNoPlayDates(ctx context.Context, divisionID string) ([]DivisionNoPlayDate, error) {
	const query = `
SELECT
    COALESCE(session_dates.play_date, division_dates.play_date)                      AS play_date,
    COALESCE(session_dates.reason, division_dates.reason)                            AS reason,
    CASE WHEN session_dates.play_date IS NULL THEN 'DIVISION' ELSE 'SESSION' END     AS source,
    COALESCE(division_dates.is_play_allowed, false)                                  AS is_play_allowed
FROM (
    SELECT session_no_play_dates.play_date, session_no_play_dates.reason
    FROM session_no_play_dates
    JOIN divisions ON divisions.session_id = session_no_play_dates.session_id
    WHERE divisions.id = $1
      AND (divisions.play_day IS NULL
           OR divisions.play_day = EXTRACT(ISODOW FROM session_no_play_dates.play_date))
) AS session_dates
FULL JOIN (
    SELECT play_date, reason, is_play_allowed FROM division_no_play_dates WHERE division_id = $1
) AS division_dates ON division_dates.play_date = session_dates.play_date
ORDER BY play_date`
	args := []any{
		divisionID,
	}

	dates, err := repo.QueryAll[DivisionNoPlayDate](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list no-play dates of division %s: %w", divisionID, err)
	}
	return dates, nil
}

// ReplaceDivisionNoPlayDates replaces the division's own entries, not the session's dates.
func (r *repository) ReplaceDivisionNoPlayDates(ctx context.Context, divisionID, userID string, dates []DivisionNoPlayDate) error {
	const query = `
WITH removed AS (
    DELETE FROM division_no_play_dates WHERE division_id = $1 AND play_date <> ALL($3::date[])
)
INSERT INTO division_no_play_dates (division_id, created_by, play_date, reason, is_play_allowed)
SELECT $1, $2, entry.play_date, entry.reason, entry.is_play_allowed
FROM unnest($3::date[], $4::text[], $5::boolean[]) AS entry (play_date, reason, is_play_allowed)
ON CONFLICT (division_id, play_date) DO UPDATE SET
    reason          = EXCLUDED.reason,
    is_play_allowed = EXCLUDED.is_play_allowed`
	var (
		playDates      = make([]time.Time, 0, len(dates))
		reasons        = make([]*string, 0, len(dates))
		arePlayAllowed = make([]bool, 0, len(dates))
	)
	for _, date := range dates {
		playDates = append(playDates, date.PlayDate)
		reasons = append(reasons, date.Reason)
		arePlayAllowed = append(arePlayAllowed, date.IsPlayAllowed)
	}
	args := []any{
		divisionID,     // $1 division_id
		userID,         // $2 created_by
		playDates,      // $3 play_date
		reasons,        // $4 reason, NULL: none given
		arePlayAllowed, // $5 is_play_allowed
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: replace no-play dates of division %s: %w", divisionID, err)
	}
	return nil
}
