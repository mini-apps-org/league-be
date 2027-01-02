package matches

import (
	"time"
)

// agreedScorecardBonusPoints is what each team earns when both scorecards agree on every match.
const agreedScorecardBonusPoints = 1

// TeamMatchSubmission is one team's scorecard of a play day: the player matches its
// scorekeepers sent, and whether its captain has submitted it.
type TeamMatchSubmission struct {
	TeamID      string     `db:"team_id"`
	SubmittedBy *string    `db:"submitted_by"` // nil until the captain submits
	SubmittedAt *time.Time `db:"submitted_at"`
	IsLocked    bool       `db:"is_locked"`
	// Filled by the service, in match order.
	PlayerMatches []SubmissionPlayerMatch `db:"-"`
}

func (s TeamMatchSubmission) isSubmitted() bool {
	return s.SubmittedAt != nil
}

// TeamMatchScorecards is both teams' scorecards of a play day, as far as the viewer may see them.
type TeamMatchScorecards struct {
	TeamMatch TeamMatch
	// Nil when that team has sent nothing yet, or the viewer may not see it yet.
	Home *TeamMatchSubmission
	Away *TeamMatchSubmission
	// The match numbers the two scorecards disagree on; nil until both are locked.
	DifferingMatchOrders []int
}

// TeamMatchBonusPoints is what each team earns for its scorecard on top of the player matches.
type TeamMatchBonusPoints struct {
	HomeBonusPoints int
	AwayBonusPoints int
}

// newTeamMatchBonusPoints gives each team the bonus when the two scorecards differ on no match.
func newTeamMatchBonusPoints(differingMatchOrders []int) TeamMatchBonusPoints {
	if len(differingMatchOrders) > 0 {
		return TeamMatchBonusPoints{}
	}
	return TeamMatchBonusPoints{HomeBonusPoints: agreedScorecardBonusPoints, AwayBonusPoints: agreedScorecardBonusPoints}
}

// ChosenSubmission is the League Operator's pick, at publish, of whose version of one player
// match is the official one.
type ChosenSubmission struct {
	MatchOrder int
	Side       MatchSide
}

// submissionScore is what two teams' versions of one player match must agree on: everything
// the scorekeeper sent, but not the row's id, who sent it or when. Racks are left out: they
// add up to the games, which are compared.
type submissionScore struct {
	Outcome         PlayerMatchOutcome
	LagWinnerSide   MatchSide // "" when not sent
	HomeGames       int16
	AwayGames       int16
	TotalInnings    int16
	HasTotalInnings bool
	HomeInnings     int16
	AwayInnings     int16
	HomeDefShots    int16
	AwayDefShots    int16
	HomeTimeouts    int16
	AwayTimeouts    int16
	HomePoints      int16
	AwayPoints      int16
}

func (m SubmissionPlayerMatch) score() submissionScore {
	score := submissionScore{
		Outcome:      m.Outcome,
		HomeGames:    m.HomeGames,
		AwayGames:    m.AwayGames,
		HomeInnings:  m.HomeInnings,
		AwayInnings:  m.AwayInnings,
		HomeDefShots: m.HomeDefShots,
		AwayDefShots: m.AwayDefShots,
		HomeTimeouts: m.HomeTimeouts,
		AwayTimeouts: m.AwayTimeouts,
		HomePoints:   m.HomePoints,
		AwayPoints:   m.AwayPoints,
	}
	if m.LagWinnerSide != nil {
		score.LagWinnerSide = *m.LagWinnerSide
	}
	if m.TotalInnings != nil {
		score.TotalInnings, score.HasTotalInnings = *m.TotalInnings, true
	}
	return score
}

// differingMatchOrders lists, ascending, each of Match 1 to 5 that one scorecard lacks or that
// the two scored differently.
func differingMatchOrders(home, away []SubmissionPlayerMatch) []int {
	byOrder := func(playerMatches []SubmissionPlayerMatch) map[int16]submissionScore {
		scoreByOrder := make(map[int16]submissionScore, len(playerMatches))
		for _, playerMatch := range playerMatches {
			scoreByOrder[playerMatch.MatchOrder] = playerMatch.score()
		}
		return scoreByOrder
	}
	homeByOrder, awayByOrder := byOrder(home), byOrder(away)

	differing := []int{}
	for order := int16(1); order <= playerMatchesPerTeamMatch; order++ {
		homeScore, hasHome := homeByOrder[order]
		awayScore, hasAway := awayByOrder[order]
		if !hasHome || !hasAway || homeScore != awayScore {
			differing = append(differing, int(order))
		}
	}
	return differing
}

type TeamMatchSubmissionResponse struct {
	TeamID      string     `json:"team_id" format:"uuid"`
	SubmittedBy *string    `json:"submitted_by"` // null until the captain submits
	SubmittedAt *time.Time `json:"submitted_at"`
	// True once both captains have submitted; then the scorecard can no longer change.
	IsLocked bool `json:"is_locked"`
	// The player matches this team's scorekeepers sent, in match order.
	PlayerMatches []SubmissionPlayerMatchResponse `json:"player_matches"`
}

type TeamMatchScorecardsResponse struct {
	TeamMatchID     string `json:"team_match_id" format:"uuid"`
	Status          string `json:"status" example:"PENDING_VERIFICATION" enums:"SCHEDULED,IN_PROGRESS,PENDING_VERIFICATION,PUBLISHED"`
	HomeBonusPoints int    `json:"home_bonus_points" example:"1"`
	AwayBonusPoints int    `json:"away_bonus_points" example:"1"`
	// Null when that team has sent nothing yet, or, before both captains have submitted, when it
	// is the other team's.
	HomeSubmission *TeamMatchSubmissionResponse `json:"home_submission"`
	AwaySubmission *TeamMatchSubmissionResponse `json:"away_submission"`
	// The match numbers the two scorecards disagree on; null until both are locked. The League
	// Operator picks a side for each of them when publishing.
	DifferingMatchOrders []int `json:"differing_match_orders" example:"2,4"`
}

func newTeamMatchSubmissionResponse(submission *TeamMatchSubmission) *TeamMatchSubmissionResponse {
	if submission == nil {
		return nil
	}
	response := &TeamMatchSubmissionResponse{
		TeamID:        submission.TeamID,
		SubmittedBy:   submission.SubmittedBy,
		SubmittedAt:   submission.SubmittedAt,
		IsLocked:      submission.IsLocked,
		PlayerMatches: make([]SubmissionPlayerMatchResponse, 0, len(submission.PlayerMatches)),
	}
	for _, playerMatch := range submission.PlayerMatches {
		response.PlayerMatches = append(response.PlayerMatches, newSubmissionPlayerMatchResponse(playerMatch))
	}
	return response
}

func newTeamMatchScorecardsResponse(scorecards TeamMatchScorecards) TeamMatchScorecardsResponse {
	return TeamMatchScorecardsResponse{
		TeamMatchID:          scorecards.TeamMatch.ID,
		Status:               string(scorecards.TeamMatch.Status),
		HomeBonusPoints:      int(scorecards.TeamMatch.HomeBonusPoints),
		AwayBonusPoints:      int(scorecards.TeamMatch.AwayBonusPoints),
		HomeSubmission:       newTeamMatchSubmissionResponse(scorecards.Home),
		AwaySubmission:       newTeamMatchSubmissionResponse(scorecards.Away),
		DifferingMatchOrders: scorecards.DifferingMatchOrders,
	}
}

type PublishTeamMatchRequest struct {
	// For each match the two scorecards differ on, the side whose version is published. A match
	// they agree on needs none.
	ChosenSubmissions []PublishChosenSubmissionRequest `json:"chosen_submissions" validate:"dive"`
}

type PublishChosenSubmissionRequest struct {
	MatchOrder int    `json:"match_order" validate:"min=1,max=5" example:"2"`
	Side       string `json:"side" validate:"required,oneof=HOME AWAY" example:"HOME" enums:"HOME,AWAY"`
}
