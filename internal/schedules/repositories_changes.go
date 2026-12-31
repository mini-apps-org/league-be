package schedules

import (
	"context"
	"fmt"
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

// LockMatchesByDivisionID holds the matches that can still change until the transaction ends, so
// a night that starts meanwhile waits.
func (r *repository) LockMatchesByDivisionID(ctx context.Context, divisionID string) error {
	const query = `
SELECT id FROM team_matches
WHERE division_id = $1 AND status IN ('DRAFT', 'SCHEDULED', 'BYE')
ORDER BY id
FOR UPDATE`
	args := []any{
		divisionID,
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: lock matches of division %s: %w", divisionID, err)
	}
	return nil
}

func (r *repository) ListSeasonTeamsByDivisionID(ctx context.Context, divisionID string) ([]SeasonTeam, error) {
	const query = `
SELECT teams.id, teams.team_code AS code, teams.name, teams.status, teams.venue_id,
       venues.name AS venue_name, venues.address AS venue_address,
       venues.matches_per_night AS venue_matches_per_night
FROM teams
LEFT JOIN venues ON venues.id = teams.venue_id
WHERE teams.division_id = $1 AND NOT teams.is_deleted
ORDER BY teams.team_code`
	args := []any{
		divisionID,
	}

	teams, err := repo.QueryAll[SeasonTeam](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list season teams of division %s: %w", divisionID, err)
	}
	return teams, nil
}

func (r *repository) ListScheduleVenuesByIDs(ctx context.Context, venueIDs []string) ([]ScheduleVenue, error) {
	const query = `SELECT id, name, address, matches_per_night FROM venues WHERE id = ANY($1::uuid[])`
	args := []any{
		venueIDs,
	}

	venues, err := repo.QueryAll[ScheduleVenue](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list venues: %w", err)
	}
	return venues, nil
}

// ListOtherVenueNights counts the matches of every other division at the venues, drafts included.
func (r *repository) ListOtherVenueNights(ctx context.Context, divisionID string, venueIDs []string) ([]VenueNight, error) {
	const query = `
SELECT team_matches.venue_id, (team_matches.scheduled_at AT TIME ZONE leagues.timezone)::date AS play_date,
       count(*) AS match_count
FROM team_matches
JOIN ` + schedulingDivisionTables + `
  ON divisions.id = team_matches.division_id AND NOT divisions.is_deleted
WHERE team_matches.division_id <> $1 AND team_matches.venue_id = ANY($2::uuid[]) AND team_matches.away_team_id IS NOT NULL
GROUP BY team_matches.venue_id, 2`
	args := []any{
		divisionID, // $1 division_id
		venueIDs,   // $2 venue ids
	}

	nights, err := repo.QueryAll[VenueNight](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list other venue nights of division %s: %w", divisionID, err)
	}
	return nights, nil
}

// ListClashingPlayers is the players on the teams' active rosters whose other team has a
// published match on playDate.
func (r *repository) ListClashingPlayers(ctx context.Context, teamIDs []string, playDate time.Time) ([]ClashingPlayer, error) {
	const query = `
SELECT DISTINCT players.id, players.full_name
FROM team_rosters
JOIN players ON players.id = team_rosters.player_id AND NOT players.is_deleted
JOIN team_rosters other_rosters
  ON other_rosters.player_id = players.id AND other_rosters.left_at IS NULL
 AND other_rosters.team_id <> ALL($1::uuid[])
JOIN team_matches
  ON other_rosters.team_id IN (team_matches.home_team_id, team_matches.away_team_id)
 AND team_matches.status NOT IN ('DRAFT', 'BYE')
JOIN ` + schedulingDivisionTables + `
  ON divisions.id = team_matches.division_id AND NOT divisions.is_deleted
WHERE team_rosters.team_id = ANY($1::uuid[]) AND team_rosters.left_at IS NULL
  AND (team_matches.scheduled_at AT TIME ZONE leagues.timezone)::date = $2
ORDER BY players.full_name, players.id`
	args := []any{
		teamIDs,  // $1 the match's two teams
		playDate, // $2 date in the league
	}

	players, err := repo.QueryAll[ClashingPlayer](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list clashing players: %w", err)
	}
	return players, nil
}

func (r *repository) ListScheduleChangesByDivisionID(ctx context.Context, params ListScheduleChangesServiceParams) ([]ScheduleChange, error) {
	args := []any{
		params.DivisionID, // $1 division_id
	}
	keysetFilter := ""
	if after := params.Page.After; after != nil {
		args = append(args,
			after.LastValue, // $2 created_at of the cursor's row
			after.LastID,    // $3 id of the cursor's row
		)
		keysetFilter = "\n  AND (schedule_changes.created_at, schedule_changes.id) < ($2::timestamptz, $3::uuid)"
	}
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf(`
SELECT schedule_changes.id, schedule_changes.team_match_id, schedule_changes.action,
       schedule_changes.before, schedule_changes.after, schedule_changes.reason,
       schedule_changes.overridden_warnings, schedule_changes.changed_by,
       users.name AS changed_by_name, schedule_changes.created_at,
       COALESCE(team_matches.week_no, (schedule_changes.after ->> 'week_no')::smallint,
                (schedule_changes.before ->> 'week_no')::smallint) AS week_no
FROM schedule_changes
LEFT JOIN users        ON users.id = schedule_changes.changed_by
LEFT JOIN team_matches ON team_matches.id = schedule_changes.team_match_id
WHERE schedule_changes.division_id = $1%s
ORDER BY schedule_changes.created_at DESC, schedule_changes.id DESC
LIMIT $%d`, keysetFilter, len(args))

	changes, err := repo.QueryAll[ScheduleChange](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("schedules: list changes of division %s: %w", params.DivisionID, err)
	}
	return changes, nil
}

// UpdateScheduleByDivisionID stores what a change to the season may set, and adds 1 to the
// version.
func (r *repository) UpdateScheduleByDivisionID(ctx context.Context, schedule DivisionSchedule) error {
	const query = `
UPDATE division_schedules SET
    night_count = $2,
    seed        = $3,
    version     = version + 1,
    updated_at  = now()
WHERE division_id = $1 AND version = $4`
	args := []any{
		schedule.DivisionID, // $1 division_id
		schedule.NightCount, // $2 night_count
		schedule.Seed,       // $3 seed
		schedule.Version,    // $4 the version the change was made from
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("schedules: update schedule of division %s: %w", schedule.DivisionID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrScheduleVersionStale
	}
	return nil
}

// UpdateScheduleMatches fails with ErrMatchLocked when one of them has started.
func (r *repository) UpdateScheduleMatches(ctx context.Context, divisionID string, matches []ScheduleMatch) error {
	if len(matches) == 0 {
		return nil
	}
	const query = `
UPDATE team_matches SET
    status                = changed.status,
    week_no               = changed.week_no,
    home_team_id          = changed.home_team_id,
    away_team_id          = changed.away_team_id,
    venue_id              = changed.venue_id,
    scheduled_at          = changed.scheduled_at,
    original_scheduled_at = changed.original_scheduled_at,
    updated_at            = now()
FROM unnest($2::text[], $3::smallint[], $4::uuid[], $5::uuid[], $6::uuid[], $7::timestamptz[], $8::timestamptz[], $9::uuid[])
    AS changed (status, week_no, home_team_id, away_team_id, venue_id, scheduled_at, original_scheduled_at, id)
WHERE team_matches.id = changed.id AND team_matches.division_id = $1
  AND team_matches.status IN ('DRAFT', 'SCHEDULED', 'BYE')`
	ids := make([]string, 0, len(matches))
	for _, match := range matches {
		ids = append(ids, match.ID)
	}
	args := append([]any{
		divisionID, // $1 division_id
	}, matchArrays(matches)...)
	args = append(args, ids) // $9 id

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("schedules: update matches of division %s: %w", divisionID, err)
	}
	if tag.RowsAffected() != int64(len(matches)) {
		return ErrMatchLocked
	}
	return nil
}

// DeleteScheduleMatchesByIDs fails with ErrMatchLocked when one of them has started.
func (r *repository) DeleteScheduleMatchesByIDs(ctx context.Context, divisionID string, matchIDs []string) error {
	if len(matchIDs) == 0 {
		return nil
	}
	const query = `
DELETE FROM team_matches
WHERE division_id = $1 AND id = ANY($2::uuid[]) AND status IN ('DRAFT', 'SCHEDULED', 'BYE')`
	args := []any{
		divisionID, // $1 division_id
		matchIDs,   // $2 ids
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("schedules: delete matches of division %s: %w", divisionID, err)
	}
	if tag.RowsAffected() != int64(len(matchIDs)) {
		return ErrMatchLocked
	}
	return nil
}

func (r *repository) DeleteScheduleWeeksAfter(ctx context.Context, divisionID string, playDate time.Time) error {
	const query = `DELETE FROM schedule_weeks WHERE division_id = $1 AND play_date > $2`
	args := []any{
		divisionID,
		playDate,
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: delete later weeks of division %s: %w", divisionID, err)
	}
	return nil
}

func (r *repository) UpdateTeamStatus(ctx context.Context, divisionID, teamID string, status TeamStatus) error {
	const query = `UPDATE teams SET status = $3, updated_at = now() WHERE id = $2 AND division_id = $1 AND NOT is_deleted`
	args := []any{
		divisionID, // $1 division_id
		teamID,     // $2 team id
		status,     // $3 status
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: update status of team %s: %w", teamID, err)
	}
	return nil
}

func (r *repository) UpdateTeamVenue(ctx context.Context, divisionID, teamID, venueID string) error {
	const query = `UPDATE teams SET venue_id = $3, updated_at = now() WHERE id = $2 AND division_id = $1 AND NOT is_deleted`
	args := []any{
		divisionID, // $1 division_id
		teamID,     // $2 team id
		venueID,    // $3 venue_id
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("schedules: update venue of team %s: %w", teamID, err)
	}
	return nil
}
