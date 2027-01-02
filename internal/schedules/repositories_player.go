package schedules

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

func (r *repository) GetActiveSession(ctx context.Context) (*ActiveSession, error) {
	const query = `
SELECT league_sessions.id, league_sessions.name, leagues.timezone
FROM league_sessions
JOIN leagues ON leagues.id = league_sessions.league_id
WHERE league_sessions.is_active AND NOT league_sessions.is_deleted
ORDER BY leagues.created_at
LIMIT 1`

	session, err := repo.QueryOne[ActiveSession](ctx, r.conn(ctx), query)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoActiveSession
	}
	if err != nil {
		return nil, fmt.Errorf("schedules: get active session: %w", err)
	}
	return session, nil
}

// ListPlayerTeamsByUserID is the teams whose active roster holds the account's player.
func (r *repository) ListPlayerTeamsByUserID(ctx context.Context, sessionID, userID string) ([]PlayerTeam, error) {
	const query = `
SELECT teams.id, teams.team_code AS code, teams.name,
       divisions.id AS division_id, divisions.name AS division_name,
       EXISTS (
           SELECT 1 FROM division_schedules
           WHERE division_schedules.division_id = divisions.id AND division_schedules.status = 'PUBLISHED'
       ) AS is_schedule_published
FROM players
JOIN team_rosters ON team_rosters.player_id = players.id AND team_rosters.left_at IS NULL
JOIN teams        ON teams.id = team_rosters.team_id AND NOT teams.is_deleted
JOIN divisions    ON divisions.id = teams.division_id AND NOT divisions.is_deleted
WHERE players.user_id = $2 AND NOT players.is_deleted AND divisions.session_id = $1
ORDER BY divisions.name, teams.team_code`
	args := []any{
		sessionID, // $1 session_id
		userID,    // $2 players.user_id
	}

	teams, err := repo.QueryAll[PlayerTeam](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list teams of user: %w", err)
	}
	return teams, nil
}

// GetNextMatchByTeamIDs is the teams' earliest match of today or later that isn't over; one in
// progress comes first. A match stays the next one until its day ends.
func (r *repository) GetNextMatchByTeamIDs(ctx context.Context, teamIDs []string, today time.Time, timezone string) (*NextMatch, error) {
	const query = `SELECT ` + scheduleMatchColumns + `,
    team_matches.division_id,
    CASE WHEN team_matches.home_team_id = ANY($1::uuid[])
         THEN team_matches.home_team_id ELSE team_matches.away_team_id END AS player_team_id
FROM ` + scheduleMatchTables + `
WHERE team_matches.status IN ('SCHEDULED', 'IN_PROGRESS')
  AND (team_matches.home_team_id = ANY($1::uuid[]) OR team_matches.away_team_id = ANY($1::uuid[]))
  AND (team_matches.scheduled_at AT TIME ZONE $3)::date >= $2::date
ORDER BY team_matches.status = 'IN_PROGRESS' DESC, team_matches.scheduled_at, team_matches.id
LIMIT 1`
	args := []any{
		teamIDs,  // $1 team ids
		today,    // $2 today in the league
		timezone, // $3 leagues.timezone
	}

	match, err := repo.QueryOne[NextMatch](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoNextMatch
	}
	if err != nil {
		return nil, fmt.Errorf("schedules: get next match: %w", err)
	}
	return match, nil
}

// ListTeamWeeks is what each team does on its published league nights in the period. A match
// moved to another date still counts for its own week.
func (r *repository) ListTeamWeeks(ctx context.Context, teamIDs []string, firstDate, lastDate time.Time) ([]TeamWeek, error) {
	const query = `
SELECT teams.id AS team_id, schedule_weeks.week_no, schedule_weeks.play_date, schedule_weeks.reason,
       CASE WHEN schedule_weeks.kind = 'NO_PLAY' THEN 'NO_PLAY'
            WHEN team_matches.status = 'BYE' THEN 'BYE'
            ELSE 'MATCH' END AS kind
FROM teams
JOIN division_schedules ON division_schedules.division_id = teams.division_id
                       AND division_schedules.status = 'PUBLISHED'
JOIN schedule_weeks     ON schedule_weeks.division_id = teams.division_id
                       AND schedule_weeks.play_date BETWEEN $2 AND $3
LEFT JOIN team_matches  ON team_matches.division_id = teams.division_id
                       AND team_matches.week_no = schedule_weeks.week_no
                       AND teams.id IN (team_matches.home_team_id, team_matches.away_team_id)
WHERE teams.id = ANY($1::uuid[])
  AND (schedule_weeks.kind = 'NO_PLAY' OR team_matches.id IS NOT NULL)
ORDER BY schedule_weeks.play_date, teams.id`
	args := []any{
		teamIDs,   // $1 team ids
		firstDate, // $2 first day, inclusive
		lastDate,  // $3 last day, inclusive
	}

	weeks, err := repo.QueryAll[TeamWeek](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list team weeks: %w", err)
	}
	return weeks, nil
}
