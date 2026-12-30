package matches

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

// ReplaceSubmissionRacks swaps the racks of one team's sent player match for racks: sending
// a result again replaces its racks with it.
func (r *repository) ReplaceSubmissionRacks(ctx context.Context, submissionPlayerMatchID string, racks []RackResult) error {
	const deleteQuery = `
DELETE FROM team_match_submission_player_matches_racks
WHERE team_match_submission_player_match_id = $1`
	deleteArgs := []any{
		submissionPlayerMatchID, // $1 team_match_submission_player_match_id
	}
	if _, err := r.conn(ctx).Exec(ctx, deleteQuery, deleteArgs...); err != nil {
		return fmt.Errorf("matches: delete racks of submission player match %s: %w", submissionPlayerMatchID, err)
	}

	const insertQuery = `
INSERT INTO team_match_submission_player_matches_racks (
    team_match_submission_player_match_id, rack_no, breaker_side, winner_side, outcome,
    total_innings, home_innings, away_innings, home_def_shots, away_def_shots)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	for _, rack := range racks {
		args := []any{
			submissionPlayerMatchID, // $1 team_match_submission_player_match_id
			rack.RackNo,             // $2 rack_no
			rack.BreakerSide,        // $3 breaker_side
			rack.WinnerSide,         // $4 winner_side
			rack.Outcome,            // $5 outcome
			rack.TotalInnings,       // $6 total_innings
			rack.HomeInnings,        // $7 home_innings
			rack.AwayInnings,        // $8 away_innings
			rack.HomeDefShots,       // $9 home_def_shots
			rack.AwayDefShots,       // $10 away_def_shots
		}
		if _, err := r.conn(ctx).Exec(ctx, insertQuery, args...); err != nil {
			return fmt.Errorf("matches: insert rack %d of submission player match %s: %w", rack.RackNo, submissionPlayerMatchID, err)
		}
	}
	return nil
}

// submissionPlayerMatchColumns is read FROM team_match_submissions JOIN
// team_match_submission_player_matches, in SubmissionPlayerMatch's fields.
const submissionPlayerMatchColumns = `team_match_submission_player_matches.id, team_match_submission_player_matches.match_order,
       team_match_submission_player_matches.outcome, team_match_submission_player_matches.lag_winner_side,
       team_match_submission_player_matches.home_games, team_match_submission_player_matches.away_games,
       team_match_submission_player_matches.total_innings,
       team_match_submission_player_matches.home_innings, team_match_submission_player_matches.away_innings,
       team_match_submission_player_matches.home_def_shots, team_match_submission_player_matches.away_def_shots,
       team_match_submission_player_matches.home_timeouts, team_match_submission_player_matches.away_timeouts,
       team_match_submission_player_matches.home_points, team_match_submission_player_matches.away_points,
       team_match_submission_player_matches.entered_by, team_match_submission_player_matches.updated_at`

// GetSubmissionPlayerMatch is the team's sent version of Match matchOrder with its racks.
// ErrSubmissionPlayerMatchNotFound while the team has not sent it.
func (r *repository) GetSubmissionPlayerMatch(ctx context.Context, teamMatchID, teamID string, matchOrder int) (*SubmissionPlayerMatch, error) {
	const query = `SELECT ` + submissionPlayerMatchColumns + `
FROM team_match_submissions
JOIN team_match_submission_player_matches
  ON team_match_submission_player_matches.team_match_submission_id = team_match_submissions.id
WHERE team_match_submissions.team_match_id = $1
  AND team_match_submissions.team_id = $2
  AND team_match_submission_player_matches.match_order = $3`
	args := []any{
		teamMatchID, // $1 team_match_id
		teamID,      // $2 team_id
		matchOrder,  // $3 match_order
	}

	submission, err := repo.QueryOne[SubmissionPlayerMatch](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSubmissionPlayerMatchNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("matches: get submission player match %d of team %s in team match %s: %w", matchOrder, teamID, teamMatchID, err)
	}

	const racksQuery = `
SELECT rack_no, breaker_side, winner_side, outcome, total_innings, home_innings, away_innings,
       home_def_shots, away_def_shots
FROM team_match_submission_player_matches_racks
WHERE team_match_submission_player_match_id = $1
ORDER BY rack_no`
	racksArgs := []any{
		submission.ID, // $1 team_match_submission_player_match_id
	}
	racks, err := repo.QueryAll[RackResult](ctx, r.conn(ctx), racksQuery, racksArgs...)
	if err != nil {
		return nil, fmt.Errorf("matches: list racks of submission player match %s: %w", submission.ID, err)
	}
	submission.Racks = racks
	return submission, nil
}

// ListSubmissionPointsByTeamID is the points in each player match the team has sent, by
// match order.
func (r *repository) ListSubmissionPointsByTeamID(ctx context.Context, teamMatchID, teamID string) (map[int]PlayerMatchPoints, error) {
	const query = `
SELECT team_match_submission_player_matches.match_order,
       team_match_submission_player_matches.home_points, team_match_submission_player_matches.away_points
FROM team_match_submissions
JOIN team_match_submission_player_matches
  ON team_match_submission_player_matches.team_match_submission_id = team_match_submissions.id
WHERE team_match_submissions.team_match_id = $1 AND team_match_submissions.team_id = $2`
	type sentPoints struct {
		MatchOrder int16 `db:"match_order"`
		HomePoints int16 `db:"home_points"`
		AwayPoints int16 `db:"away_points"`
	}

	args := []any{
		teamMatchID, // $1 team_match_id
		teamID,      // $2 team_id
	}
	rows, err := repo.QueryAll[sentPoints](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("matches: list submission points of team %s in team match %s: %w", teamID, teamMatchID, err)
	}
	points := make(map[int]PlayerMatchPoints, len(rows))
	for _, row := range rows {
		points[int(row.MatchOrder)] = PlayerMatchPoints{HomePoints: int(row.HomePoints), AwayPoints: int(row.AwayPoints)}
	}
	return points, nil
}

// ResetPlayerMatchByMatchOrder removes Match matchOrder so it can be put up again: its take-over
// requests, both teams' scorekeepers and the player match itself, then notes the reset on the
// team match. The caller checks that no team has sent a result, so no submission row points at
// it. A match that isn't put up is ErrPlayerMatchNotFound.
func (r *repository) ResetPlayerMatchByMatchOrder(ctx context.Context, teamMatchID string, matchOrder int, resetByTeamID string) error {
	queries := []struct {
		what  string
		query string
	}{
		{"take-over requests", `DELETE FROM team_match_takeover_requests WHERE team_match_id = $1 AND match_order = $2`},
		{"scorekeepers", `DELETE FROM team_match_scorekeepers WHERE team_match_id = $1 AND match_order = $2`},
	}
	deleteArgs := []any{
		teamMatchID, // $1 team_match_id
		matchOrder,  // $2 match_order
	}
	for _, step := range queries {
		if _, err := r.conn(ctx).Exec(ctx, step.query, deleteArgs...); err != nil {
			return fmt.Errorf("matches: delete %s of player match %d in team match %s: %w", step.what, matchOrder, teamMatchID, err)
		}
	}

	const deletePlayerMatchQuery = `DELETE FROM player_matches WHERE team_match_id = $1 AND match_order = $2`
	tag, err := r.conn(ctx).Exec(ctx, deletePlayerMatchQuery, deleteArgs...)
	if err != nil {
		return fmt.Errorf("matches: delete player match %d in team match %s: %w", matchOrder, teamMatchID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrPlayerMatchNotFound
	}

	const query = `
UPDATE team_matches
SET last_reset_match_order = $2,
    last_reset_team_id     = $3,
    last_reset_at          = now(),
    updated_at             = now()
WHERE id = $1`
	args := []any{
		teamMatchID,   // $1 team match id
		matchOrder,    // $2 last_reset_match_order
		resetByTeamID, // $3 last_reset_team_id
	}
	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("matches: note reset of player match %d in team match %s: %w", matchOrder, teamMatchID, err)
	}
	return nil
}

// CreateForfeitPlayerMatch saves Match params.MatchOrder as forfeited at put-up: only the
// winning side's player, with their skill level, and no races. The unique
// (team_match_id, match_order) key makes a second save fail.
func (r *repository) CreateForfeitPlayerMatch(ctx context.Context, teamMatchID string, params ForfeitPlayerMatchServiceParams) error {
	const query = `
INSERT INTO player_matches (team_match_id, match_order, first_put_up_side, status, outcome,
                            home_player_id, home_skill_level, away_player_id, away_skill_level)
SELECT $1, $2, $3, 'IN_PROGRESS', $4,
       CASE WHEN $5 = 'AWAY' THEN players.id END, CASE WHEN $5 = 'AWAY' THEN players.skill_level END,
       CASE WHEN $5 = 'HOME' THEN players.id END, CASE WHEN $5 = 'HOME' THEN players.skill_level END
FROM players
WHERE players.id = $6`
	args := []any{
		teamMatchID,                           // $1 team_match_id
		params.MatchOrder,                     // $2 match_order
		params.FirstPutUpSide,                 // $3 first_put_up_side
		forfeitOutcome(params.ForfeitingSide), // $4 outcome
		string(params.ForfeitingSide),         // $5 the side with no player
		params.WinnerPlayerID,                 // $6 the winning side's player
	}

	tag, err := r.conn(ctx).Exec(ctx, query, args...)
	if sentinel := handler.ConstraintError(err, playerMatchConstraintErrors); sentinel != nil {
		return sentinel
	}
	if err != nil {
		return fmt.Errorf("matches: create forfeit player match %d of team match %s: %w", params.MatchOrder, teamMatchID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("matches: create forfeit player match %d of team match %s: %w", params.MatchOrder, teamMatchID,
			errors.New("the winning player is missing"))
	}
	return nil
}

// UpsertReplayRequestServiceParams records whether PlayerID agrees to play Match MatchOrder as
// a replay player. RequestedBy is set by the service.
type UpsertReplayRequestServiceParams struct {
	MatchOrder  int
	PlayerID    string
	Status      ReplayRequestStatus
	RequestedBy string
}

// ListReplayRequestsByTeamMatchID is every replay answer of the play day with the player asked, in
// match order then oldest first.
func (r *repository) ListReplayRequestsByTeamMatchID(ctx context.Context, teamMatchID string) ([]ReplayRequest, error) {
	const query = `
SELECT team_match_replay_requests.id, team_match_replay_requests.match_order,
       team_match_replay_requests.player_id, players.full_name AS player_name,
       team_match_replay_requests.status, team_match_replay_requests.updated_at
FROM team_match_replay_requests
JOIN players ON players.id = team_match_replay_requests.player_id
WHERE team_match_replay_requests.team_match_id = $1
ORDER BY team_match_replay_requests.match_order, team_match_replay_requests.created_at`
	args := []any{
		teamMatchID, // $1 team_match_id
	}

	requests, err := repo.QueryAll[ReplayRequest](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("matches: list replay requests of team match %s: %w", teamMatchID, err)
	}
	return requests, nil
}

// UpsertReplayRequest records the player's answer for the match; answering again for the same
// player and match replaces it. Answers for other players or other matches are left alone.
func (r *repository) UpsertReplayRequest(ctx context.Context, teamMatchID string, params UpsertReplayRequestServiceParams) error {
	const query = `
INSERT INTO team_match_replay_requests (team_match_id, match_order, player_id, status, requested_by, answered_at)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (team_match_id, match_order, player_id) DO UPDATE SET
    status       = EXCLUDED.status,
    requested_by = EXCLUDED.requested_by,
    answered_at  = now(),
    updated_at   = now()`
	args := []any{
		teamMatchID,        // $1 team_match_id
		params.MatchOrder,  // $2 match_order
		params.PlayerID,    // $3 player_id
		params.Status,      // $4 status
		params.RequestedBy, // $5 requested_by
	}
	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("matches: upsert replay request of player %s for match %d in team match %s: %w",
			params.PlayerID, params.MatchOrder, teamMatchID, err)
	}
	return nil
}

// DeleteReplayRequestsByMatchOrder removes the requests of a match that is reset: it is put up
// again from scratch.
func (r *repository) DeleteReplayRequestsByMatchOrder(ctx context.Context, teamMatchID string, matchOrder int) error {
	const query = `
DELETE FROM team_match_replay_requests
WHERE team_match_id = $1 AND match_order = $2`
	args := []any{
		teamMatchID, // $1 team_match_id
		matchOrder,  // $2 match_order
	}
	if _, err := r.conn(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("matches: delete replay requests of match %d in team match %s: %w", matchOrder, teamMatchID, err)
	}
	return nil
}
