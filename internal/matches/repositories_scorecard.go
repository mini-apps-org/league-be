package matches

import (
	"context"
	"fmt"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

// ListSubmissionsByTeamMatchID is each team's submission of the team match, home team first;
// a team appears once its scorekeeper has sent a player match. At most two rows.
func (r *repository) ListSubmissionsByTeamMatchID(ctx context.Context, teamMatchID string) ([]TeamMatchSubmission, error) {
	const query = `
SELECT team_match_submissions.team_id, team_match_submissions.submitted_by,
       team_match_submissions.submitted_at, team_match_submissions.is_locked
FROM team_match_submissions
JOIN team_matches ON team_matches.id = team_match_submissions.team_match_id
WHERE team_match_submissions.team_match_id = $1
ORDER BY team_match_submissions.team_id = team_matches.home_team_id DESC`
	args := []any{
		teamMatchID,
	}

	submissions, err := repo.QueryAll[TeamMatchSubmission](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("matches: list submissions of team match %s: %w", teamMatchID, err)
	}
	return submissions, nil
}

// ListSubmissionPlayerMatchesByTeamID is every player match the team has sent to its
// submission of the team match, in match order, without racks. At most five rows.
func (r *repository) ListSubmissionPlayerMatchesByTeamID(ctx context.Context, teamMatchID, teamID string) ([]SubmissionPlayerMatch, error) {
	const query = `SELECT ` + submissionPlayerMatchColumns + `
FROM team_match_submissions
JOIN team_match_submission_player_matches
  ON team_match_submission_player_matches.team_match_submission_id = team_match_submissions.id
WHERE team_match_submissions.team_match_id = $1 AND team_match_submissions.team_id = $2
ORDER BY team_match_submission_player_matches.match_order`
	args := []any{
		teamMatchID, // $1 team_match_id
		teamID,      // $2 team_id
	}

	playerMatches, err := repo.QueryAll[SubmissionPlayerMatch](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("matches: list submission player matches of team %s in team match %s: %w", teamID, teamMatchID, err)
	}
	return playerMatches, nil
}

// UpdateSubmissionSubmittedAt records the captain's submit of the team's scorecard; submitting
// again moves it to now. ErrSubmissionLocked once both captains have submitted.
func (r *repository) UpdateSubmissionSubmittedAt(ctx context.Context, teamMatchID, teamID, userID string) error {
	const query = `
UPDATE team_match_submissions
SET submitted_by = $3,
    submitted_at = now()
WHERE team_match_id = $1 AND team_id = $2 AND NOT is_locked`
	args := []any{
		teamMatchID, // $1 team_match_id
		teamID,      // $2 team_id
		userID,      // $3 submitted_by
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: update submitted at of team %s in team match %s: %w", teamID, teamMatchID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSubmissionLocked
	}
	return nil
}

// UpdateTeamMatchVerification locks both submissions, saves each team's bonus and moves the
// play day from IN_PROGRESS to PENDING_VERIFICATION, in one statement. The team totals wait for
// the publish (UpdateTeamMatchPublished). ErrSubmissionNotOpen when the play day is no longer
// IN_PROGRESS; call it inside a transaction, so the locks roll back then.
func (r *repository) UpdateTeamMatchVerification(ctx context.Context, id string, bonus TeamMatchBonusPoints) error {
	const query = `
WITH locked_submissions AS (
    UPDATE team_match_submissions SET is_locked = true WHERE team_match_id = $1
)
UPDATE team_matches
SET status            = 'PENDING_VERIFICATION',
    home_bonus_points = $2,
    away_bonus_points = $3,
    updated_at        = now()
WHERE id = $1 AND status = 'IN_PROGRESS'`
	args := []any{
		id,                    // $1 team match id
		bonus.HomeBonusPoints, // $2 home_bonus_points
		bonus.AwayBonusPoints, // $3 away_bonus_points
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: update verification of team match %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSubmissionNotOpen
	}
	return nil
}

// UpdatePlayerMatchesPublished copies, for each match order, the chosen team's submitted
// version into player_matches and marks it PUBLISHED; UpdateTeamMatchPublished then sums the
// team totals from them. ErrSubmissionIncomplete when a chosen team's submission lacks one
// of the matches.
func (r *repository) UpdatePlayerMatchesPublished(ctx context.Context, teamMatchID string, chosenTeamIDs map[int]string) error {
	const query = `
UPDATE player_matches
SET outcome         = submitted.outcome,
    lag_winner_side = submitted.lag_winner_side,
    home_games      = submitted.home_games,
    away_games      = submitted.away_games,
    total_innings   = submitted.total_innings,
    home_innings    = submitted.home_innings,
    away_innings    = submitted.away_innings,
    home_def_shots  = submitted.home_def_shots,
    away_def_shots  = submitted.away_def_shots,
    home_timeouts   = submitted.home_timeouts,
    away_timeouts   = submitted.away_timeouts,
    home_points     = submitted.home_points,
    away_points     = submitted.away_points,
    entered_by      = submitted.entered_by,
    status          = 'PUBLISHED',
    updated_at      = now()
FROM unnest($2::smallint[], $3::uuid[]) AS chosen (match_order, team_id)
JOIN team_match_submissions
  ON team_match_submissions.team_match_id = $1 AND team_match_submissions.team_id = chosen.team_id
JOIN team_match_submission_player_matches submitted
  ON submitted.team_match_submission_id = team_match_submissions.id
 AND submitted.match_order = chosen.match_order
WHERE player_matches.team_match_id = $1 AND player_matches.match_order = chosen.match_order`

	matchOrders := make([]int16, 0, len(chosenTeamIDs))
	for order := range chosenTeamIDs {
		matchOrders = append(matchOrders, int16(order))
	}
	slices.Sort(matchOrders)
	teamIDs := make([]string, 0, len(matchOrders))
	for _, order := range matchOrders {
		teamIDs = append(teamIDs, chosenTeamIDs[int(order)])
	}
	args := []any{
		teamMatchID, // $1 team_match_id
		matchOrders, // $2 chosen match orders
		teamIDs,     // $3 chosen team per match order, in the same order
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: update published player matches of team match %s: %w", teamMatchID, err)
	}
	if tag.RowsAffected() != int64(len(matchOrders)) {
		return ErrSubmissionIncomplete
	}
	return nil
}

// UpdateTeamMatchPublished moves the play day from PENDING_VERIFICATION to PUBLISHED, stamps
// published_at and sets each team's total: its published player matches' points plus its bonus,
// summed in the same statement. Call it after UpdatePlayerMatchesPublished, in the transaction
// that holds the team match's lock, so the sum reads the copied points and nothing writes
// between. ErrPublishNotOpen when the play day is not PENDING_VERIFICATION.
func (r *repository) UpdateTeamMatchPublished(ctx context.Context, id string) error {
	const query = `
UPDATE team_matches
SET status       = 'PUBLISHED',
    published_at = now(),
    home_points  = totals.home_points + team_matches.home_bonus_points,
    away_points  = totals.away_points + team_matches.away_bonus_points,
    updated_at   = now()
FROM (
    SELECT COALESCE(SUM(home_points), 0) AS home_points,
           COALESCE(SUM(away_points), 0) AS away_points
    FROM player_matches
    WHERE team_match_id = $1
) AS totals
WHERE team_matches.id = $1 AND team_matches.status = 'PENDING_VERIFICATION'`
	args := []any{
		id,
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("matches: update published team match %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrPublishNotOpen
	}
	return nil
}
