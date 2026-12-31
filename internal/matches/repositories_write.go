package matches

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// teamMatchDateReached is whether a team_matches row is dated today or earlier in its league.
const teamMatchDateReached = `(
      SELECT (team_matches.scheduled_at AT TIME ZONE leagues.timezone)::date <= (now() AT TIME ZONE leagues.timezone)::date
      FROM divisions
      JOIN league_sessions ON league_sessions.id = divisions.session_id
      JOIN leagues         ON leagues.id = league_sessions.league_id
      WHERE divisions.id = team_matches.division_id
  )`

// UpdateTeamMatchFirstPutUp saves the coin flip's outcome and starts the play day. It is saved
// once: the WHERE matches only a SCHEDULED play day, so two phones saving at once cannot both
// succeed, and nothing is read before the write. The date is checked there too, so a match that is
// being moved is held to its new date.
func (r *repository) UpdateTeamMatchFirstPutUp(ctx context.Context, id string, params UpdateTeamMatchFirstPutUpServiceParams) error {
	const query = `
UPDATE team_matches
SET first_put_up_side   = $2,
    first_put_up_set_by = $3,
    first_put_up_set_at = now(),
    status              = 'IN_PROGRESS',
    updated_at          = now()
WHERE id = $1
  AND status = 'SCHEDULED'
  AND ($4::boolean OR ` + teamMatchDateReached + `)
  AND NOT EXISTS (
      SELECT 1 FROM player_matches
      WHERE player_matches.team_match_id = $1
        AND (player_matches.home_player_id IS NOT NULL OR player_matches.away_player_id IS NOT NULL)
  )`
	args := []any{
		id,                     // $1 team match id
		params.FirstPutUpSide,  // $2 first_put_up_side
		params.FirstPutUpSetBy, // $3 first_put_up_set_by
		params.CanStartEarly,   // $4 whether the date may be ahead
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: update first put-up of team match %s: %w", id, err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}

	teamMatch, err := r.GetTeamMatchByID(ctx, id)
	if err != nil {
		return err
	}
	if teamMatch.Status != TeamMatchStatusScheduled || params.CanStartEarly {
		return ErrFirstPutUpAlreadySet
	}
	return r.scheduledTeamMatchError(ctx, id)
}

// scheduledTeamMatchError is why a SCHEDULED team match could not start.
func (r *repository) scheduledTeamMatchError(ctx context.Context, id string) error {
	const query = `SELECT ` + teamMatchDateReached + ` FROM team_matches WHERE id = $1`
	args := []any{
		id,
	}

	var isDateReached bool
	if err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&isDateReached); err != nil {
		return fmt.Errorf("matches: get date of team match %s: %w", id, err)
	}
	if !isDateReached {
		return ErrTeamMatchTooEarly
	}
	return ErrFirstPutUpAlreadySet
}

// CreatePlayerMatch saves the put-up Confirm: both players with their skill levels and the
// races from race_chart, as one IN_PROGRESS row. The unique (team_match_id, match_order) key
// makes a second Confirm of the same match fail.
func (r *repository) CreatePlayerMatch(ctx context.Context, teamMatchID string, params PutUpPlayerMatchServiceParams) error {
	const query = `
INSERT INTO player_matches (team_match_id, match_order, first_put_up_side, status,
                            home_player_id, home_skill_level, home_race,
                            away_player_id, away_skill_level, away_race)
SELECT $1, $2, $3, 'IN_PROGRESS',
       home_player.id, home_player.skill_level, race_chart.race_a,
       away_player.id, away_player.skill_level, race_chart.race_b
FROM players home_player
JOIN players away_player ON away_player.id = $5
JOIN race_chart          ON race_chart.skill_level_a = home_player.skill_level
                        AND race_chart.skill_level_b = away_player.skill_level
WHERE home_player.id = $4`
	args := []any{
		teamMatchID,           // $1 team_match_id
		params.MatchOrder,     // $2 match_order
		params.FirstPutUpSide, // $3 first_put_up_side
		params.HomePlayerID,   // $4 home_player_id
		params.AwayPlayerID,   // $5 away_player_id
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if sentinel := handler.ConstraintError(err, playerMatchConstraintErrors); sentinel != nil {
		return sentinel
	}
	if err != nil {
		return fmt.Errorf("matches: create player match %d of team match %s: %w", params.MatchOrder, teamMatchID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("matches: create player match %d of team match %s: %w", params.MatchOrder, teamMatchID,
			errors.New("a player or the race chart row is missing"))
	}
	return nil
}

// UpdateTeamMatchPutUpLock claims the put-up lease for userID, or renews it when userID holds
// it already. A lease past put_up_locked_until is free. ErrPutUpLockHeld when someone else
// holds a live one, or the play day is not IN_PROGRESS.
func (r *repository) UpdateTeamMatchPutUpLock(ctx context.Context, id, userID string) error {
	const query = `
UPDATE team_matches
SET put_up_locked_by    = $2,
    put_up_locked_until = now() + $3 * interval '1 second'
WHERE id = $1
  AND status = 'IN_PROGRESS'
  AND (put_up_locked_by IS NULL OR put_up_locked_by = $2 OR put_up_locked_until <= now())`
	args := []any{
		id,                               // $1 team match id
		userID,                           // $2 put_up_locked_by
		int(putUpLockDuration.Seconds()), // $3 lease length in seconds
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: update put-up lock of team match %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrPutUpLockHeld
	}
	return nil
}

// DeleteTeamMatchPutUpLock releases the lease if userID holds it; otherwise it does nothing.
func (r *repository) DeleteTeamMatchPutUpLock(ctx context.Context, id, userID string) error {
	const query = `
UPDATE team_matches
SET put_up_locked_by    = NULL,
    put_up_locked_until = NULL
WHERE id = $1 AND put_up_locked_by = $2`
	args := []any{
		id,     // $1 team match id
		userID, // $2 put_up_locked_by
	}

	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("matches: delete put-up lock of team match %s: %w", id, err)
	}
	return nil
}

// UpsertSubmissionPlayerMatch writes one team's result of one player match into that team's
// submission, creating the submission on its first match. The players, skill levels and races
// are copied from the put-up; sending the same match again replaces it. ErrSubmissionLocked
// once the submission is locked. Returns the id of the submission's player match row.
func (r *repository) UpsertSubmissionPlayerMatch(ctx context.Context, teamMatchID string, params SubmitPlayerMatchResultServiceParams) (string, error) {
	outcome := params.Outcome
	if outcome == "" {
		outcome = PlayerMatchOutcomePlayed
	}

	const query = `
WITH submission AS (
    INSERT INTO team_match_submissions (team_match_id, team_id)
    VALUES ($1, $2)
    -- DO UPDATE, not DO NOTHING, so RETURNING gives the existing row too.
    ON CONFLICT (team_match_id, team_id) DO UPDATE SET team_id = EXCLUDED.team_id
    RETURNING id, is_locked
)
INSERT INTO team_match_submission_player_matches (
    team_match_submission_id, match_order, outcome, lag_winner_side,
    home_player_id, away_player_id, home_skill_level, away_skill_level, home_race, away_race,
    home_games, away_games, total_innings, home_innings, away_innings, home_def_shots, away_def_shots,
    home_points, away_points, entered_by, home_timeouts, away_timeouts)
SELECT submission.id, player_matches.match_order, $14, $15,
       player_matches.home_player_id, player_matches.away_player_id,
       player_matches.home_skill_level, player_matches.away_skill_level,
       player_matches.home_race, player_matches.away_race,
       $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $16, $17
FROM submission
JOIN player_matches ON player_matches.team_match_id = $1 AND player_matches.match_order = $3
WHERE NOT submission.is_locked
ON CONFLICT (team_match_submission_id, match_order) DO UPDATE SET
    outcome         = EXCLUDED.outcome,
    lag_winner_side = EXCLUDED.lag_winner_side,
    home_games     = EXCLUDED.home_games,
    away_games     = EXCLUDED.away_games,
    total_innings  = EXCLUDED.total_innings,
    home_innings   = EXCLUDED.home_innings,
    away_innings   = EXCLUDED.away_innings,
    home_def_shots = EXCLUDED.home_def_shots,
    away_def_shots = EXCLUDED.away_def_shots,
    home_timeouts  = EXCLUDED.home_timeouts,
    away_timeouts  = EXCLUDED.away_timeouts,
    home_points    = EXCLUDED.home_points,
    away_points    = EXCLUDED.away_points,
    entered_by     = EXCLUDED.entered_by,
    updated_at     = now()
RETURNING id`
	args := []any{
		teamMatchID,                // $1 team_match_id
		params.TeamID,              // $2 team_id
		params.MatchOrder,          // $3 match_order
		params.Result.HomeGames,    // $4 home_games
		params.Result.AwayGames,    // $5 away_games
		params.Result.TotalInnings, // $6 total_innings
		params.Result.HomeInnings,  // $7 home_innings
		params.Result.AwayInnings,  // $8 away_innings
		params.Result.HomeDefShots, // $9 home_def_shots
		params.Result.AwayDefShots, // $10 away_def_shots
		params.Points.HomePoints,   // $11 home_points
		params.Points.AwayPoints,   // $12 away_points
		params.EnteredBy,           // $13 entered_by
		outcome,                    // $14 outcome
		params.Result.LagWinner,    // $15 lag_winner_side
		params.Result.HomeTimeouts, // $16 home_timeouts
		params.Result.AwayTimeouts, // $17 away_timeouts
	}

	var id string
	err := r.conn(ctx).QueryRow(ctx, query, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrSubmissionLocked
	}
	if err != nil {
		return "", fmt.Errorf("matches: upsert submission player match %d of team %s in team match %s: %w",
			params.MatchOrder, params.TeamID, teamMatchID, err)
	}
	return id, nil
}
