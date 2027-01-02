package matches

import (
	"fmt"
	"slices"
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// playerMatchesPerTeamMatch is the number of player matches in one team play day.
const playerMatchesPerTeamMatch = 5

// putUpLockDuration is how long a claim of the put-up lease lasts; the phone renews it well
// within this while the put-up screen is open.
const putUpLockDuration = 60 * time.Second

// TeamMatchStatus is where a team play day is in its lifecycle. The schema doesn't check it.
type TeamMatchStatus string

const (
	TeamMatchStatusScheduled           TeamMatchStatus = "SCHEDULED"
	TeamMatchStatusInProgress          TeamMatchStatus = "IN_PROGRESS" // the first put-up is saved
	TeamMatchStatusPendingVerification TeamMatchStatus = "PENDING_VERIFICATION"
	TeamMatchStatusPublished           TeamMatchStatus = "PUBLISHED"
)

// MatchSide is one of the two teams of a team play day.
type MatchSide string

const (
	MatchSideHome MatchSide = "HOME"
	MatchSideAway MatchSide = "AWAY"
)

var matchSides = []MatchSide{MatchSideHome, MatchSideAway}

// PlayerMatchStatus is where one player match is. The put-up Confirm creates the row with
// both players, so it starts IN_PROGRESS. The schema doesn't check it.
type PlayerMatchStatus string

const (
	PlayerMatchStatusInProgress PlayerMatchStatus = "IN_PROGRESS"
	PlayerMatchStatusPublished  PlayerMatchStatus = "PUBLISHED"
)

// getSideByTeam is the side of the team in this play day, or nil for no team.
func (m TeamMatch) getSideByTeam(teamID *string) *string {
	if teamID == nil {
		return nil
	}
	side := string(MatchSideAway)
	if *teamID == m.HomeTeamID {
		side = string(MatchSideHome)
	}
	return &side
}

// getTeamIDBySide is the team playing the side in this play day.
func (m TeamMatch) getTeamIDBySide(side MatchSide) string {
	if side == MatchSideHome {
		return m.HomeTeamID
	}
	return m.AwayTeamID
}

// otherMatchSide is the side that is not side.
func otherMatchSide(side MatchSide) MatchSide {
	if side == MatchSideHome {
		return MatchSideAway
	}
	return MatchSideHome
}

type TeamMatch struct {
	ID              string          `db:"id"`
	DivisionID      string          `db:"division_id"`
	WeekNo          int16           `db:"week_no"`
	HomeTeamID      string          `db:"home_team_id"`
	HomeTeamName    string          `db:"home_team_name"`
	AwayTeamID      string          `db:"away_team_id"`
	AwayTeamName    string          `db:"away_team_name"`
	VenueID         *string         `db:"venue_id"`
	ScheduledAt     time.Time       `db:"scheduled_at"`
	Status          TeamMatchStatus `db:"status"`
	FirstPutUpSide  *MatchSide      `db:"first_put_up_side"`
	FirstPutUpSetBy *string         `db:"first_put_up_set_by"`
	FirstPutUpSetAt *time.Time      `db:"first_put_up_set_at"`
	// The put-up lease, read as NULL once it has run out.
	PutUpLockedBy     *string    `db:"put_up_locked_by"`
	PutUpLockedByName *string    `db:"put_up_locked_by_name"`
	PutUpLockedUntil  *time.Time `db:"put_up_locked_until"`
	// The division's 23-Rule: the most one team's put-ups on a play day may add up to.
	SkillLevelCap int16 `db:"skill_level_cap"`
	// The last player match reset back to put-up, and by which team.
	LastResetMatchOrder *int16     `db:"last_reset_match_order"`
	LastResetTeamID     *string    `db:"last_reset_team_id"`
	LastResetAt         *time.Time `db:"last_reset_at"`
	// The official team points, bonus included, summed from the player matches at publish; 0
	// until PUBLISHED. The bonus is +1 each when both scorecards agree, written when the second
	// captain submits.
	HomePoints      int16      `db:"home_points"`
	AwayPoints      int16      `db:"away_points"`
	HomeBonusPoints int16      `db:"home_bonus_points"`
	AwayBonusPoints int16      `db:"away_bonus_points"`
	PublishedAt     *time.Time `db:"published_at"`
	CreatedAt       time.Time  `db:"created_at"`
	UpdatedAt       time.Time  `db:"updated_at"`
}

// isPutUpLockedBy is whether userID holds a live put-up lease on the team match.
func (m TeamMatch) isPutUpLockedBy(userID string) bool {
	return m.PutUpLockedBy != nil && *m.PutUpLockedBy == userID
}

// PlayerMatch is one player against one player of a team play day. Rows from before the put-up
// flow may lack a player, so the player columns are nullable.
type PlayerMatch struct {
	ID             string             `db:"id"`
	TeamMatchID    string             `db:"team_match_id"`
	MatchOrder     int16              `db:"match_order"`
	FirstPutUpSide MatchSide          `db:"first_put_up_side"`
	Status         PlayerMatchStatus  `db:"status"`
	Outcome        PlayerMatchOutcome `db:"outcome"`
	HomePlayerID   *string            `db:"home_player_id"`
	HomePlayerName *string            `db:"home_player_name"`
	HomeSkillLevel *int16             `db:"home_skill_level"`
	HomeRace       *int16             `db:"home_race"`
	AwayPlayerID   *string            `db:"away_player_id"`
	AwayPlayerName *string            `db:"away_player_name"`
	AwaySkillLevel *int16             `db:"away_skill_level"`
	AwayRace       *int16             `db:"away_race"`
	// Whether each team has sent its result for this match to its submission.
	IsHomeResultSubmitted bool `db:"is_home_result_submitted"`
	IsAwayResultSubmitted bool `db:"is_away_result_submitted"`
	// The official result, written at publish.
	HomeGames     int16      `db:"home_games"`
	AwayGames     int16      `db:"away_games"`
	TotalInnings  *int16     `db:"total_innings"`
	HomePoints    int16      `db:"home_points"`
	AwayPoints    int16      `db:"away_points"`
	LagWinnerSide *MatchSide `db:"lag_winner_side"`
	UpdatedAt     time.Time  `db:"updated_at"`
	// The points in the caller's team's sent result; nil until it is sent. Set by the service.
	ViewerTeamPoints *PlayerMatchPoints `db:"-"`
}

// isSubmittedByEitherTeam is whether at least one team has sent its result for this match.
func (m PlayerMatch) isSubmittedByEitherTeam() bool {
	return m.IsHomeResultSubmitted || m.IsAwayResultSubmitted
}

// PlayerMatchResult is one team's finished result of one player match, as its scorekeeper
// entered it.
type PlayerMatchResult struct {
	HomeGames    int
	AwayGames    int
	TotalInnings int
	HomeInnings  int
	AwayInnings  int
	HomeDefShots int
	AwayDefShots int
	HomeTimeouts int
	AwayTimeouts int
	// Left out by an older phone. Named apart from the request's fields, which are copied by
	// name.
	LagWinner   *MatchSide
	RackResults []RackResult
}

// PlayerMatchPoints is what each team earns from one finished player match.
type PlayerMatchPoints struct {
	HomePoints int
	AwayPoints int
}

// SubmitPlayerMatchResultServiceParams writes one team's result of Match MatchOrder into
// that team's submission.
type SubmitPlayerMatchResultServiceParams struct {
	TeamID     string
	MatchOrder int
	Outcome    PlayerMatchOutcome
	Result     PlayerMatchResult
	Points     PlayerMatchPoints
	EnteredBy  string
}

type SubmitPlayerMatchResultRequest struct {
	HomeGames    int `json:"home_games" validate:"min=0" example:"2"`
	AwayGames    int `json:"away_games" validate:"min=0" example:"5"`
	TotalInnings int `json:"total_innings" validate:"min=0" example:"14"`
	HomeInnings  int `json:"home_innings" validate:"min=0" example:"8"`
	AwayInnings  int `json:"away_innings" validate:"min=0" example:"7"`
	HomeDefShots int `json:"home_def_shots" validate:"min=0" example:"1"`
	AwayDefShots int `json:"away_def_shots" validate:"min=0" example:"0"`
	// Time-outs each player used in the whole match; 0 when an older phone leaves them out.
	HomeTimeouts int `json:"home_timeouts" validate:"min=0" example:"1"`
	AwayTimeouts int `json:"away_timeouts" validate:"min=0" example:"0"`
	// The version the phone scores with, from the claim or the take-over. Required.
	ScorekeeperVersion *int `json:"scorekeeper_version" validate:"required" example:"1"`
	// Who won the lag, and the racks in the order they were played. Both optional; sent racks
	// must add up to the games.
	LagWinnerSide *string             `json:"lag_winner_side" validate:"omitempty,oneof=HOME AWAY" example:"HOME" enums:"HOME,AWAY"`
	Racks         []SubmitRackRequest `json:"racks" validate:"dive"`
}

// scorePlayerMatchResult checks a result against the races put up for the match and gives
// its points: exactly one player reaches their race, the other stays below theirs. The winner
// takes 3-0 on a shutout, 2-1 when the loser reached the hill (race - 1), and 2-0 otherwise,
// as rules.ts in league-fe previews it.
func scorePlayerMatchResult(playerMatch PlayerMatch, result PlayerMatchResult) (PlayerMatchPoints, error) {
	if playerMatch.HomeRace == nil || playerMatch.AwayRace == nil {
		return PlayerMatchPoints{}, ErrPlayerMatchNotPutUp
	}
	homeRace, awayRace := int(*playerMatch.HomeRace), int(*playerMatch.AwayRace)

	switch {
	case result.HomeGames < 0 || result.AwayGames < 0 || result.TotalInnings < 0 ||
		result.HomeInnings < 0 || result.AwayInnings < 0 ||
		result.HomeDefShots < 0 || result.AwayDefShots < 0 ||
		result.HomeTimeouts < 0 || result.AwayTimeouts < 0:
		return PlayerMatchPoints{}, errInvalidPlayerMatchResult("games, innings, defensive shots and time-outs must not be negative")
	case result.HomeGames > homeRace || result.AwayGames > awayRace:
		return PlayerMatchPoints{}, errInvalidPlayerMatchResult(
			fmt.Sprintf("games must not pass the races, %d for home and %d for away", homeRace, awayRace))
	case (result.HomeGames == homeRace) == (result.AwayGames == awayRace):
		return PlayerMatchPoints{}, errInvalidPlayerMatchResult("exactly one player must reach their race")
	}

	isHomeWinner := result.HomeGames == homeRace
	loserGames, loserRace := result.AwayGames, awayRace
	if !isHomeWinner {
		loserGames, loserRace = result.HomeGames, homeRace
	}

	winnerPoints, loserPoints := 2, 0
	switch {
	case loserGames == 0:
		winnerPoints = 3
	case loserGames >= loserRace-1:
		loserPoints = 1
	}

	if isHomeWinner {
		return PlayerMatchPoints{HomePoints: winnerPoints, AwayPoints: loserPoints}, nil
	}
	return PlayerMatchPoints{HomePoints: loserPoints, AwayPoints: winnerPoints}, nil
}

// TeamMatchDetail is a team play day with the player matches put up so far, in match order,
// and the side of the team whose active roster holds the caller's player.
type TeamMatchDetail struct {
	TeamMatch
	PlayerMatches []PlayerMatch
	ViewerSide    *MatchSide // nil when the caller is on neither roster
	// The play day's replay answers, by match order.
	ReplayRequests []ReplayRequest
}

// PutUpPlayerMatchServiceParams creates one player match from the put-up Confirm: both
// players at once, picked on the phone that holds the put-up lease.
type PutUpPlayerMatchServiceParams struct {
	MatchOrder     int
	FirstPutUpSide MatchSide // set by the service from the put-up order
	HomePlayerID   string
	AwayPlayerID   string
}

type PutUpPlayerMatchRequest struct {
	HomePlayerID string `json:"home_player_id" validate:"required,uuid" format:"uuid"`
	AwayPlayerID string `json:"away_player_id" validate:"required,uuid" format:"uuid"`
}

// PutUpOrder is the side that puts up first in each of Match 1 to 5: the coin flip's choice
// in Match 1, then alternating. Nil until the first put-up is saved.
func (m TeamMatch) PutUpOrder() []MatchSide {
	if m.FirstPutUpSide == nil {
		return nil
	}
	order := make([]MatchSide, playerMatchesPerTeamMatch)
	for i := range order {
		if i%2 == 0 {
			order[i] = *m.FirstPutUpSide
		} else {
			order[i] = otherMatchSide(*m.FirstPutUpSide)
		}
	}
	return order
}

// UpdateTeamMatchFirstPutUpServiceParams saves the coin flip's outcome: who puts up first in
// Match 1, and the account that saved it.
type UpdateTeamMatchFirstPutUpServiceParams struct {
	FirstPutUpSide  MatchSide
	FirstPutUpSetBy string
	CanStartEarly   bool // before the match's date in the league
}

type UpdateTeamMatchFirstPutUpRequest struct {
	FirstPutUpSide string `json:"first_put_up_side" validate:"required,oneof=HOME AWAY" example:"HOME" enums:"HOME,AWAY"`
}

type TeamMatchResponse struct {
	ID              string     `json:"id" format:"uuid"`
	DivisionID      string     `json:"division_id" format:"uuid"`
	WeekNo          int        `json:"week_no" example:"10"`
	HomeTeamID      string     `json:"home_team_id" format:"uuid"`
	HomeTeamName    string     `json:"home_team_name" example:"Corner Pocket Crew"`
	AwayTeamID      string     `json:"away_team_id" format:"uuid"`
	AwayTeamName    string     `json:"away_team_name" example:"Eight Ball Bandits"`
	VenueID         *string    `json:"venue_id" format:"uuid"`
	ScheduledAt     time.Time  `json:"scheduled_at"`
	Status          string     `json:"status" example:"IN_PROGRESS" enums:"SCHEDULED,IN_PROGRESS,PENDING_VERIFICATION,PUBLISHED"`
	FirstPutUpSide  *string    `json:"first_put_up_side" example:"HOME" enums:"HOME,AWAY"` // null until the coin flip is saved
	FirstPutUpSetBy *string    `json:"first_put_up_set_by"`
	FirstPutUpSetAt *time.Time `json:"first_put_up_set_at"`
	// The side that puts up first in Match 1 to 5; null until the coin flip is saved.
	PutUpOrder []string `json:"put_up_order" example:"HOME,AWAY,HOME,AWAY,HOME"`
	// Who holds the put-up lease and until when; all three null when nobody does. Every other
	// phone shows the put-up as locked meanwhile.
	PutUpLockedBy     *string    `json:"put_up_locked_by"`
	PutUpLockedByName *string    `json:"put_up_locked_by_name" example:"Thomas Dinh"`
	PutUpLockedUntil  *time.Time `json:"put_up_locked_until"`
	// The player matches put up so far, in match order.
	PlayerMatches []PlayerMatchResponse `json:"player_matches"`
	// The caller's team in this play day: the side whose active roster holds their player. Null
	// when they are on neither roster.
	ViewerSide *string `json:"viewer_side" enums:"HOME,AWAY"`
	// The last player match reset back to put-up; null when none was.
	LastReset *LastResetResponse `json:"last_reset"`
	// Players who already played, asked to play a match again, with their answers, by match.
	ReplayRequests []ReplayRequestResponse `json:"replay_requests"`
	// When the League Operator published the result, and the official team points; both
	// null until the team match is PUBLISHED.
	PublishedAt *time.Time               `json:"published_at"`
	Result      *TeamMatchResultResponse `json:"result"`
	CreatedAt   time.Time                `json:"created_at"`
	UpdatedAt   time.Time                `json:"updated_at"`
}

// TeamMatchResultResponse is the official team points of a published night: the player
// matches' points (subtotal) plus the team's scorecard bonus (total).
type TeamMatchResultResponse struct {
	HomeSubtotal int `json:"home_subtotal" example:"9"`
	AwaySubtotal int `json:"away_subtotal" example:"6"`
	HomeBonus    int `json:"home_bonus" example:"1"`
	AwayBonus    int `json:"away_bonus" example:"1"`
	HomeTotal    int `json:"home_total" example:"10"`
	AwayTotal    int `json:"away_total" example:"7"`
}

type PlayerMatchResponse struct {
	ID             string `json:"id" format:"uuid"`
	MatchOrder     int    `json:"match_order" example:"1"`
	FirstPutUpSide string `json:"first_put_up_side" example:"HOME" enums:"HOME,AWAY"`
	Status         string `json:"status" example:"IN_PROGRESS" enums:"IN_PROGRESS,PUBLISHED"`
	// PLAYED, or FORFEIT_HOME / FORFEIT_AWAY: that team could not field a player, and the
	// forfeiting side's player is null.
	Outcome        string  `json:"outcome" example:"PLAYED" enums:"PLAYED,FORFEIT_HOME,FORFEIT_AWAY"`
	HomePlayerID   *string `json:"home_player_id" format:"uuid"`
	HomePlayerName *string `json:"home_player_name" example:"Pablo Gonzalez Moreno"`
	HomeSkillLevel *int16  `json:"home_skill_level" example:"4"`
	HomeRace       *int16  `json:"home_race" example:"3"`
	AwayPlayerID   *string `json:"away_player_id" format:"uuid"`
	AwayPlayerName *string `json:"away_player_name" example:"Thomas Dinh"`
	AwaySkillLevel *int16  `json:"away_skill_level" example:"6"`
	AwayRace       *int16  `json:"away_race" example:"5"`
	// Whether each team has sent its result for this match.
	IsHomeResultSubmitted bool `json:"is_home_result_submitted"`
	IsAwayResultSubmitted bool `json:"is_away_result_submitted"`
	// The points in the caller's team's sent result; null until it is sent, and on a response
	// that is not the team match.
	ViewerTeamPoints *PlayerMatchPointsResponse `json:"viewer_team_points"`
	// The official result, the same for every caller; null until this player match is
	// PUBLISHED.
	OfficialResult *PlayerMatchOfficialResultResponse `json:"official_result"`
	UpdatedAt      time.Time                          `json:"updated_at"`
}

// PlayerMatchOfficialResultResponse is the agreed result of one player match, copied at
// publish. Points are without the bonus, which is the team's (see TeamMatchResultResponse).
type PlayerMatchOfficialResultResponse struct {
	HomeGames     int     `json:"home_games" example:"4"`
	AwayGames     int     `json:"away_games" example:"4"`
	HomePoints    int     `json:"home_points" example:"2"`
	AwayPoints    int     `json:"away_points" example:"1"`
	TotalInnings  *int    `json:"total_innings" example:"16"`
	LagWinnerSide *string `json:"lag_winner_side" example:"HOME" enums:"HOME,AWAY"`
}

type PlayerMatchPointsResponse struct {
	HomePoints int `json:"home_points" example:"2"`
	AwayPoints int `json:"away_points" example:"0"`
}

func newPlayerMatchResponse(playerMatch PlayerMatch) PlayerMatchResponse {
	response := PlayerMatchResponse{
		ID:                    playerMatch.ID,
		MatchOrder:            int(playerMatch.MatchOrder),
		FirstPutUpSide:        string(playerMatch.FirstPutUpSide),
		Status:                string(playerMatch.Status),
		Outcome:               string(playerMatch.Outcome),
		HomePlayerID:          playerMatch.HomePlayerID,
		HomePlayerName:        playerMatch.HomePlayerName,
		HomeSkillLevel:        playerMatch.HomeSkillLevel,
		HomeRace:              playerMatch.HomeRace,
		AwayPlayerID:          playerMatch.AwayPlayerID,
		AwayPlayerName:        playerMatch.AwayPlayerName,
		AwaySkillLevel:        playerMatch.AwaySkillLevel,
		AwayRace:              playerMatch.AwayRace,
		IsHomeResultSubmitted: playerMatch.IsHomeResultSubmitted,
		IsAwayResultSubmitted: playerMatch.IsAwayResultSubmitted,
		UpdatedAt:             playerMatch.UpdatedAt,
	}
	if playerMatch.ViewerTeamPoints != nil {
		response.ViewerTeamPoints = &PlayerMatchPointsResponse{
			HomePoints: playerMatch.ViewerTeamPoints.HomePoints,
			AwayPoints: playerMatch.ViewerTeamPoints.AwayPoints,
		}
	}
	if playerMatch.Status == PlayerMatchStatusPublished {
		response.OfficialResult = newPlayerMatchOfficialResultResponse(playerMatch)
	}
	return response
}

func newPlayerMatchOfficialResultResponse(playerMatch PlayerMatch) *PlayerMatchOfficialResultResponse {
	response := &PlayerMatchOfficialResultResponse{
		HomeGames:  int(playerMatch.HomeGames),
		AwayGames:  int(playerMatch.AwayGames),
		HomePoints: int(playerMatch.HomePoints),
		AwayPoints: int(playerMatch.AwayPoints),
	}
	if playerMatch.TotalInnings != nil {
		totalInnings := int(*playerMatch.TotalInnings)
		response.TotalInnings = &totalInnings
	}
	if playerMatch.LagWinnerSide != nil {
		side := string(*playerMatch.LagWinnerSide)
		response.LagWinnerSide = &side
	}
	return response
}

// newTeamMatchResultResponse splits the team points, which include the bonus, back into
// subtotal and bonus.
func newTeamMatchResultResponse(teamMatch TeamMatch) *TeamMatchResultResponse {
	return &TeamMatchResultResponse{
		HomeSubtotal: int(teamMatch.HomePoints - teamMatch.HomeBonusPoints),
		AwaySubtotal: int(teamMatch.AwayPoints - teamMatch.AwayBonusPoints),
		HomeBonus:    int(teamMatch.HomeBonusPoints),
		AwayBonus:    int(teamMatch.AwayBonusPoints),
		HomeTotal:    int(teamMatch.HomePoints),
		AwayTotal:    int(teamMatch.AwayPoints),
	}
}

func newTeamMatchResponse(detail TeamMatchDetail) TeamMatchResponse {
	teamMatch := detail.TeamMatch
	response := TeamMatchResponse{
		ID:                teamMatch.ID,
		DivisionID:        teamMatch.DivisionID,
		WeekNo:            int(teamMatch.WeekNo),
		HomeTeamID:        teamMatch.HomeTeamID,
		HomeTeamName:      teamMatch.HomeTeamName,
		AwayTeamID:        teamMatch.AwayTeamID,
		AwayTeamName:      teamMatch.AwayTeamName,
		VenueID:           teamMatch.VenueID,
		ScheduledAt:       teamMatch.ScheduledAt,
		Status:            string(teamMatch.Status),
		FirstPutUpSetBy:   teamMatch.FirstPutUpSetBy,
		FirstPutUpSetAt:   teamMatch.FirstPutUpSetAt,
		PutUpLockedBy:     teamMatch.PutUpLockedBy,
		PutUpLockedByName: teamMatch.PutUpLockedByName,
		PutUpLockedUntil:  teamMatch.PutUpLockedUntil,
		PlayerMatches:     make([]PlayerMatchResponse, 0, len(detail.PlayerMatches)),
		ReplayRequests:    make([]ReplayRequestResponse, 0, len(detail.ReplayRequests)),
		CreatedAt:         teamMatch.CreatedAt,
		UpdatedAt:         teamMatch.UpdatedAt,
	}
	for _, playerMatch := range detail.PlayerMatches {
		response.PlayerMatches = append(response.PlayerMatches, newPlayerMatchResponse(playerMatch))
	}
	if teamMatch.Status == TeamMatchStatusPublished {
		response.PublishedAt = teamMatch.PublishedAt
		response.Result = newTeamMatchResultResponse(teamMatch)
	}
	if detail.ViewerSide != nil {
		side := string(*detail.ViewerSide)
		response.ViewerSide = &side
	}
	if teamMatch.FirstPutUpSide != nil {
		side := string(*teamMatch.FirstPutUpSide)
		response.FirstPutUpSide = &side
	}
	if teamMatch.LastResetMatchOrder != nil && teamMatch.LastResetAt != nil {
		response.LastReset = &LastResetResponse{
			MatchOrder: int(*teamMatch.LastResetMatchOrder),
			Side:       teamMatch.getSideByTeam(teamMatch.LastResetTeamID),
			ResetAt:    *teamMatch.LastResetAt,
		}
	}
	for _, request := range detail.ReplayRequests {
		response.ReplayRequests = append(response.ReplayRequests, newReplayRequestResponse(request))
	}

	if order := teamMatch.PutUpOrder(); order != nil {
		response.PutUpOrder = make([]string, 0, len(order))
		for _, side := range order {
			response.PutUpOrder = append(response.PutUpOrder, string(side))
		}
	}
	return response
}

// PutUpRosterPlayer is one active roster player of a team in a team match, with the player
// matches of that play day the team already put them up for.
type PutUpRosterPlayer struct {
	PlayerID          string  `db:"player_id"`
	MemberID          string  `db:"member_id"`
	FullName          string  `db:"full_name"`
	SkillLevel        int16   `db:"skill_level"`
	PlayedMatchOrders []int16 `db:"played_match_orders"`
}

func (p PutUpRosterPlayer) hasPlayed() bool {
	return len(p.PlayedMatchOrders) > 0
}

type PutUpCandidates struct {
	IsShortOfPlayers bool
	SkillLevelUsed   int
	SkillLevelCap    int
	Candidates       []PutUpRosterPlayer
}

// newPutUpCandidates returns the team's active roster for its next put-up, given the skill
// levels it has already put up this play day and the division's cap. The team is short of players
// when no player who has not played this play day can be put up within the cap.
func newPutUpCandidates(players []PutUpRosterPlayer, skillLevelUsed, skillLevelCap int) PutUpCandidates {
	isShortOfPlayers := !slices.ContainsFunc(players, func(player PutUpRosterPlayer) bool {
		return !player.hasPlayed() && skillLevelUsed+int(player.SkillLevel) <= skillLevelCap
	})
	return PutUpCandidates{
		IsShortOfPlayers: isShortOfPlayers,
		SkillLevelUsed:   skillLevelUsed,
		SkillLevelCap:    skillLevelCap,
		Candidates:       players,
	}
}

type PutUpCandidateResponse struct {
	PlayerID   string `json:"player_id" format:"uuid"`
	MemberID   string `json:"member_id" example:"10234"`
	FullName   string `json:"full_name" example:"Nguyen Van A"`
	SkillLevel int    `json:"skill_level" example:"5"`
	// The player matches this play day this team already put the player up for, ascending; empty
	// when they have not played.
	PlayedMatchOrders []int `json:"played_match_orders" example:"1,3"`
}

type PutUpCandidatesResponse struct {
	// No player who has not played this play day can be put up within the cap, so one who has may
	// play twice, or the team forfeits the match.
	IsShortOfPlayers bool `json:"is_short_of_players"`
	// The skill levels the team has put up this play day, and the division's cap on them: a player
	// whose skill level takes the sum past the cap cannot be put up.
	SkillLevelUsed int                      `json:"skill_level_used" example:"16"`
	SkillLevelCap  int                      `json:"skill_level_cap" example:"23"`
	Candidates     []PutUpCandidateResponse `json:"candidates"`
}

func newPutUpCandidatesResponse(putUpCandidates PutUpCandidates) PutUpCandidatesResponse {
	response := PutUpCandidatesResponse{
		IsShortOfPlayers: putUpCandidates.IsShortOfPlayers,
		SkillLevelUsed:   putUpCandidates.SkillLevelUsed,
		SkillLevelCap:    putUpCandidates.SkillLevelCap,
		Candidates:       make([]PutUpCandidateResponse, 0, len(putUpCandidates.Candidates)),
	}
	for _, candidate := range putUpCandidates.Candidates {
		playedMatchOrders := make([]int, 0, len(candidate.PlayedMatchOrders))
		for _, order := range candidate.PlayedMatchOrders {
			playedMatchOrders = append(playedMatchOrders, int(order))
		}
		response.Candidates = append(response.Candidates, PutUpCandidateResponse{
			PlayerID:          candidate.PlayerID,
			MemberID:          candidate.MemberID,
			FullName:          candidate.FullName,
			SkillLevel:        int(candidate.SkillLevel),
			PlayedMatchOrders: playedMatchOrders,
		})
	}
	return response
}

// errInvalidPlayerMatchResult is a 400 naming what is wrong with a sent result.
func errInvalidPlayerMatchResult(message string) error {
	return handler.ErrorWithMessage(handler.CodeValidationFailed, message, nil)
}
