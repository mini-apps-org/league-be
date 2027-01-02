package schedules

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

// LockDivisionByID holds the division row until the transaction ends. Every schedule write
// takes it first, which serialises them; it also makes a team added to the division, and a
// division or team edit that the published schedule may refuse, wait.
func (r *repository) LockDivisionByID(ctx context.Context, divisionID string) error {
	const query = `SELECT id FROM divisions WHERE id = $1 AND NOT is_deleted FOR UPDATE`
	args := []any{
		divisionID,
	}

	var lockedID string
	err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrDivisionNotFound
	}
	if err != nil {
		return fmt.Errorf("schedules: lock division %s: %w", divisionID, err)
	}
	return nil
}

// UpsertDraftSchedule stores the draft's settings, adding 1 to the version of an earlier draft.
func (r *repository) UpsertDraftSchedule(ctx context.Context, schedule DivisionSchedule) error {
	const query = `
INSERT INTO division_schedules (division_id, status, first_play_date, night_count, play_day, start_time, team_venue_ids, seed)
VALUES ($1, 'DRAFT', $2, $3, $4, $5::text::time, $6, $7)
ON CONFLICT (division_id) DO UPDATE SET
    first_play_date = EXCLUDED.first_play_date,
    night_count     = EXCLUDED.night_count,
    play_day        = EXCLUDED.play_day,
    start_time      = EXCLUDED.start_time,
    team_venue_ids  = EXCLUDED.team_venue_ids,
    seed            = EXCLUDED.seed,
    version         = division_schedules.version + 1,
    updated_at      = now()
WHERE division_schedules.status = 'DRAFT'`
	args := []any{
		schedule.DivisionID,    // $1 division_id
		schedule.FirstPlayDate, // $2 first_play_date
		schedule.NightCount,    // $3 night_count
		schedule.PlayDay,       // $4 play_day
		schedule.StartTime,     // $5 start_time "HH:MM"
		schedule.TeamVenueIDs,  // $6 team_venue_ids
		schedule.Seed,          // $7 seed
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("schedules: upsert draft schedule of division %s: %w", schedule.DivisionID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSchedulePublished
	}
	return nil
}

func (r *repository) CreateScheduleWeeks(ctx context.Context, divisionID string, weeks []ScheduleWeek) error {
	const query = `
INSERT INTO schedule_weeks (division_id, kind, week_no, play_date, reason)
SELECT $1, week.kind, week.week_no, week.play_date, week.reason
FROM unnest($2::text[], $3::smallint[], $4::date[], $5::text[]) AS week (kind, week_no, play_date, reason)`
	var (
		kinds     = make([]string, 0, len(weeks))
		weekNos   = make([]*int16, 0, len(weeks))
		playDates = make([]time.Time, 0, len(weeks))
		reasons   = make([]*string, 0, len(weeks))
	)
	for _, week := range weeks {
		kinds = append(kinds, string(week.Kind))
		weekNos = append(weekNos, week.WeekNo)
		playDates = append(playDates, week.PlayDate)
		reasons = append(reasons, week.Reason)
	}
	args := []any{
		divisionID, // $1 division_id
		kinds,      // $2 kind
		weekNos,    // $3 week_no, NULL: a no-play night
		playDates,  // $4 play_date
		reasons,    // $5 reason, NULL: none
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: create weeks of division %s: %w", divisionID, err)
	}
	return nil
}

// matchArrays is one slice per written column.
func matchArrays(matches []ScheduleMatch) []any {
	var (
		statuses     = make([]string, 0, len(matches))
		weekNos      = make([]int16, 0, len(matches))
		homeTeamIDs  = make([]string, 0, len(matches))
		awayTeamIDs  = make([]*string, 0, len(matches))
		venueIDs     = make([]*string, 0, len(matches))
		scheduledAts = make([]time.Time, 0, len(matches))
		originalAts  = make([]*time.Time, 0, len(matches))
	)
	for _, match := range matches {
		statuses = append(statuses, string(match.Status))
		weekNos = append(weekNos, match.WeekNo)
		homeTeamIDs = append(homeTeamIDs, match.HomeTeamID)
		awayTeamIDs = append(awayTeamIDs, match.AwayTeamID)
		venueIDs = append(venueIDs, match.VenueID)
		scheduledAts = append(scheduledAts, match.ScheduledAt)
		originalAts = append(originalAts, match.OriginalScheduledAt)
	}
	return []any{
		statuses,     // $2 status
		weekNos,      // $3 week_no
		homeTeamIDs,  // $4 home_team_id
		awayTeamIDs,  // $5 away_team_id, NULL: a bye
		venueIDs,     // $6 venue_id, NULL: a bye, or a home team without one
		scheduledAts, // $7 scheduled_at
		originalAts,  // $8 original_scheduled_at, NULL: a draft or a bye
	}
}

// CreateScheduleMatches returns the new ids, in no order.
func (r *repository) CreateScheduleMatches(ctx context.Context, divisionID string, matches []ScheduleMatch) ([]string, error) {
	if len(matches) == 0 {
		return nil, nil
	}
	const query = `
INSERT INTO team_matches (division_id, status, week_no, home_team_id, away_team_id, venue_id, scheduled_at, original_scheduled_at)
SELECT $1, added.*
FROM unnest($2::text[], $3::smallint[], $4::uuid[], $5::uuid[], $6::uuid[], $7::timestamptz[], $8::timestamptz[]) AS added
RETURNING id`
	args := append([]any{
		divisionID, // $1 division_id
	}, matchArrays(matches)...)

	ids, err := repo.QueryStrings(ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: create matches of division %s: %w", divisionID, err)
	}
	return ids, nil
}

// DeleteDraftRows removes the draft's matches, byes and weeks, keeping its settings row.
func (r *repository) DeleteDraftRows(ctx context.Context, divisionID string) error {
	const query = `
WITH removed_weeks AS (
    DELETE FROM schedule_weeks
    WHERE division_id IN (SELECT division_id FROM division_schedules WHERE division_id = $1 AND status = 'DRAFT')
)
DELETE FROM team_matches WHERE division_id = $1 AND status = 'DRAFT'`
	args := []any{
		divisionID,
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: delete draft rows of division %s: %w", divisionID, err)
	}
	return nil
}

// DeleteSchedule removes a draft's settings row. Call it after DeleteDraftRows.
func (r *repository) DeleteSchedule(ctx context.Context, divisionID string) error {
	const query = `DELETE FROM division_schedules WHERE division_id = $1 AND status = 'DRAFT'`
	args := []any{
		divisionID,
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("schedules: delete schedule of division %s: %w", divisionID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSchedulePublished
	}
	return nil
}

// PublishSchedule turns the draft's matches and byes into the season, in one statement.
func (r *repository) PublishSchedule(ctx context.Context, divisionID, userID string) error {
	const query = `
WITH published AS (
    UPDATE division_schedules SET
        status       = 'PUBLISHED',
        version      = version + 1,
        published_at = now(),
        published_by = $2,
        updated_at   = now()
    WHERE division_id = $1 AND status = 'DRAFT'
    RETURNING division_id
)
UPDATE team_matches SET
    status                = CASE WHEN away_team_id IS NULL THEN 'BYE' ELSE 'SCHEDULED' END,
    original_scheduled_at = CASE WHEN away_team_id IS NULL THEN NULL ELSE scheduled_at END,
    updated_at            = now()
WHERE division_id IN (SELECT division_id FROM published) AND status = 'DRAFT'`
	args := []any{
		divisionID, // $1 division_id
		userID,     // $2 published_by
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: publish schedule of division %s: %w", divisionID, err)
	}
	return nil
}

func (r *repository) CreateScheduleChange(ctx context.Context, change scheduleChange) error {
	const query = `
INSERT INTO schedule_changes (division_id, team_match_id, action, before, after, reason, overridden_warnings, changed_by)
VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8)`
	args := []any{
		change.DivisionID,         // $1 division_id
		change.TeamMatchID,        // $2 team_match_id
		change.Action,             // $3 action
		jsonOrNull(change.Before), // $4 before
		jsonOrNull(change.After),  // $5 after
		change.Reason,             // $6 reason, '': none
		change.OverriddenWarnings, // $7 overridden_warnings
		change.ChangedBy,          // $8 changed_by
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: log %s of division %s: %w", change.Action, change.DivisionID, err)
	}
	return nil
}

// jsonOrNull stores a nil object as NULL; pgx would write a nil map as the JSON value null.
func jsonOrNull(object map[string]any) any {
	if object == nil {
		return nil
	}
	return object
}
