package schedules

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

func (r *repository) GetSchedulingDivisionByID(ctx context.Context, divisionID string) (*SchedulingDivision, error) {
	const query = `SELECT ` + schedulingDivisionColumns + ` FROM ` + schedulingDivisionTables + `
WHERE divisions.id = $1 AND NOT divisions.is_deleted`
	args := []any{
		divisionID,
	}

	division, err := repo.QueryOne[SchedulingDivision](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDivisionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("schedules: get division %s: %w", divisionID, err)
	}
	return division, nil
}

// ListSchedulingDivisionsBySessionID is bounded by a session's divisions, a dozen or so.
func (r *repository) ListSchedulingDivisionsBySessionID(ctx context.Context, sessionID string) ([]SchedulingDivision, error) {
	const query = `SELECT ` + schedulingDivisionColumns + ` FROM ` + schedulingDivisionTables + `
WHERE divisions.session_id = $1 AND NOT divisions.is_deleted
ORDER BY divisions.name, divisions.id`
	args := []any{
		sessionID,
	}

	divisions, err := repo.QueryAll[SchedulingDivision](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list divisions of session %s: %w", sessionID, err)
	}
	return divisions, nil
}

func (r *repository) ListActiveTeamsByDivisionID(ctx context.Context, divisionID string) ([]ScheduleTeam, error) {
	const query = `
SELECT teams.id, teams.venue_id, venues.matches_per_night AS venue_matches_per_night
FROM teams
LEFT JOIN venues ON venues.id = teams.venue_id
WHERE teams.division_id = $1 AND teams.status = 'ACTIVE' AND NOT teams.is_deleted
ORDER BY teams.team_code`
	args := []any{
		divisionID,
	}

	teams, err := repo.QueryAll[ScheduleTeam](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list active teams of division %s: %w", divisionID, err)
	}
	return teams, nil
}

func (r *repository) GetScheduleByDivisionID(ctx context.Context, divisionID string) (*DivisionSchedule, error) {
	const query = `
SELECT division_id, status, first_play_date, night_count, play_day,
       to_char(start_time, 'HH24:MI') AS start_time, team_venue_ids, seed, version, published_at
FROM division_schedules
WHERE division_id = $1`
	args := []any{
		divisionID,
	}

	schedule, err := repo.QueryOne[DivisionSchedule](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrScheduleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("schedules: get schedule of division %s: %w", divisionID, err)
	}
	return schedule, nil
}

func (r *repository) ListScheduleWeeksByDivisionID(ctx context.Context, divisionID string) ([]ScheduleWeek, error) {
	const query = `
SELECT kind, week_no, play_date, reason
FROM schedule_weeks
WHERE division_id = $1
ORDER BY play_date`
	args := []any{
		divisionID,
	}

	weeks, err := repo.QueryAll[ScheduleWeek](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list weeks of division %s: %w", divisionID, err)
	}
	return weeks, nil
}

// ListScheduleMatchesByDivisionID is a whole season, at most a few hundred rows, in week order.
// It returns drafts too: a caller serving players checks the schedule is published first.
func (r *repository) ListScheduleMatchesByDivisionID(ctx context.Context, divisionID string) ([]ScheduleMatch, error) {
	const query = `SELECT ` + scheduleMatchColumns + ` FROM ` + scheduleMatchTables + `
WHERE team_matches.division_id = $1
ORDER BY team_matches.week_no, team_matches.away_team_id IS NULL, team_matches.scheduled_at,
         home_team.team_code, team_matches.id`
	args := []any{
		divisionID,
	}

	matches, err := repo.QueryAll[ScheduleMatch](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list matches of division %s: %w", divisionID, err)
	}
	return matches, nil
}

// ListVenueOverloadsByDivisionID is each night this division plays at a venue that has more
// matches than it takes, counting every division and drafts.
func (r *repository) ListVenueOverloadsByDivisionID(ctx context.Context, divisionID string) ([]VenueLoad, error) {
	const query = `
WITH match_nights AS (
    SELECT team_matches.division_id, team_matches.week_no, team_matches.venue_id,
           (team_matches.scheduled_at AT TIME ZONE leagues.timezone)::date AS play_date
    FROM team_matches
    JOIN ` + schedulingDivisionTables + `
      ON divisions.id = team_matches.division_id AND NOT divisions.is_deleted
    WHERE team_matches.away_team_id IS NOT NULL
      AND team_matches.venue_id IN (SELECT venue_id FROM team_matches WHERE division_id = $1)
)
SELECT venues.id AS venue_id, match_nights.play_date, venues.matches_per_night,
       min(match_nights.week_no) FILTER (WHERE match_nights.division_id = $1) AS week_no,
       count(*) AS match_count
FROM match_nights
JOIN venues ON venues.id = match_nights.venue_id AND venues.matches_per_night IS NOT NULL
GROUP BY venues.id, match_nights.play_date, venues.matches_per_night
HAVING count(*) > venues.matches_per_night AND bool_or(match_nights.division_id = $1)
ORDER BY match_nights.play_date, venues.id`
	args := []any{
		divisionID,
	}

	loads, err := repo.QueryAll[VenueLoad](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list venue overloads of division %s: %w", divisionID, err)
	}
	return loads, nil
}
