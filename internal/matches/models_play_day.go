package matches

import (
	"fmt"
	"slices"
	"time"
)

// PlayerMatchOutcome is how a player match ended: played to a race, or forfeited at put-up by
// the side in its name. The schema doesn't check it.
type PlayerMatchOutcome string

const (
	PlayerMatchOutcomePlayed      PlayerMatchOutcome = "PLAYED"
	PlayerMatchOutcomeForfeitHome PlayerMatchOutcome = "FORFEIT_HOME" // the home team forfeited
	PlayerMatchOutcomeForfeitAway PlayerMatchOutcome = "FORFEIT_AWAY" // the away team forfeited
)

// forfeitOutcome is the outcome of a match the side forfeits.
func forfeitOutcome(side MatchSide) PlayerMatchOutcome {
	if side == MatchSideHome {
		return PlayerMatchOutcomeForfeitHome
	}
	return PlayerMatchOutcomeForfeitAway
}

// forfeitPoints is what each team earns from a forfeited match: 2 to the team that fielded a
// player, 0 to the one that could not.
func forfeitPoints(forfeitingSide MatchSide) PlayerMatchPoints {
	if forfeitingSide == MatchSideHome {
		return PlayerMatchPoints{HomePoints: 0, AwayPoints: 2}
	}
	return PlayerMatchPoints{HomePoints: 2, AwayPoints: 0}
}

// rackOutcomes are the ways a rack ends, as the scorekeeper on the phone records them. The
// first three are won by the player shooting, the last three lost by them.
var rackOutcomes = []string{"MAKE_8", "BREAK_AND_RUN", "EIGHT_ON_BREAK", "EARLY_8", "SCRATCH_ON_8", "WRONG_POCKET_8"}

// RackResult is one rack of a team's result, in the order it was played.
type RackResult struct {
	RackNo       int       `db:"rack_no"`
	BreakerSide  MatchSide `db:"breaker_side"`
	WinnerSide   MatchSide `db:"winner_side"`
	Outcome      *string   `db:"outcome"`
	TotalInnings int       `db:"total_innings"`
	HomeInnings  int       `db:"home_innings"`
	AwayInnings  int       `db:"away_innings"`
	HomeDefShots int       `db:"home_def_shots"`
	AwayDefShots int       `db:"away_def_shots"`
}

type SubmitRackRequest struct {
	RackNo       int     `json:"rack_no" validate:"min=1" example:"1"`
	BreakerSide  string  `json:"breaker_side" validate:"required,oneof=HOME AWAY" example:"HOME" enums:"HOME,AWAY"`
	WinnerSide   string  `json:"winner_side" validate:"required,oneof=HOME AWAY" example:"AWAY" enums:"HOME,AWAY"`
	Outcome      *string `json:"outcome" validate:"omitempty,oneof=MAKE_8 BREAK_AND_RUN EIGHT_ON_BREAK EARLY_8 SCRATCH_ON_8 WRONG_POCKET_8" example:"MAKE_8" enums:"MAKE_8,BREAK_AND_RUN,EIGHT_ON_BREAK,EARLY_8,SCRATCH_ON_8,WRONG_POCKET_8"`
	TotalInnings int     `json:"total_innings" validate:"min=0" example:"3"`
	HomeInnings  int     `json:"home_innings" validate:"min=0" example:"2"`
	AwayInnings  int     `json:"away_innings" validate:"min=0" example:"2"`
	HomeDefShots int     `json:"home_def_shots" validate:"min=0" example:"0"`
	AwayDefShots int     `json:"away_def_shots" validate:"min=0" example:"1"`
}

func newRackResults(requests []SubmitRackRequest) []RackResult {
	racks := make([]RackResult, 0, len(requests))
	for _, request := range requests {
		racks = append(racks, RackResult{
			RackNo:       request.RackNo,
			BreakerSide:  MatchSide(request.BreakerSide),
			WinnerSide:   MatchSide(request.WinnerSide),
			Outcome:      request.Outcome,
			TotalInnings: request.TotalInnings,
			HomeInnings:  request.HomeInnings,
			AwayInnings:  request.AwayInnings,
			HomeDefShots: request.HomeDefShots,
			AwayDefShots: request.AwayDefShots,
		})
	}
	return racks
}

// checkRackResults checks the lag winner and the racks sent with a result. Both may be left
// out by an older phone; when the racks are sent they are numbered 1, 2, … and each side won
// as many of them as its games.
func checkRackResults(result PlayerMatchResult) error {
	if result.LagWinner != nil && !slices.Contains(matchSides, *result.LagWinner) {
		return errInvalidPlayerMatchResult("lag_winner_side must be HOME or AWAY")
	}
	if len(result.RackResults) == 0 {
		return nil
	}

	wins := map[MatchSide]int{}
	for index, rack := range result.RackResults {
		switch {
		case rack.RackNo != index+1:
			return errInvalidPlayerMatchResult(fmt.Sprintf("racks must be numbered from 1 in order; rack %d is out of place", rack.RackNo))
		case !slices.Contains(matchSides, rack.BreakerSide) || !slices.Contains(matchSides, rack.WinnerSide):
			return errInvalidPlayerMatchResult(fmt.Sprintf("rack %d: breaker_side and winner_side must be HOME or AWAY", rack.RackNo))
		case rack.Outcome != nil && !slices.Contains(rackOutcomes, *rack.Outcome):
			return errInvalidPlayerMatchResult(fmt.Sprintf("rack %d: outcome must be one of %v", rack.RackNo, rackOutcomes))
		case rack.TotalInnings < 0 || rack.HomeInnings < 0 || rack.AwayInnings < 0 ||
			rack.HomeDefShots < 0 || rack.AwayDefShots < 0:
			return errInvalidPlayerMatchResult(fmt.Sprintf("rack %d: innings and defensive shots must not be negative", rack.RackNo))
		}
		wins[rack.WinnerSide]++
	}
	if wins[MatchSideHome] != result.HomeGames || wins[MatchSideAway] != result.AwayGames {
		return errInvalidPlayerMatchResult("each side must have won as many racks as its games")
	}
	return nil
}

// SubmissionPlayerMatch is one team's sent version of one player match, with its racks.
type SubmissionPlayerMatch struct {
	ID            string             `db:"id"`
	MatchOrder    int16              `db:"match_order"`
	Outcome       PlayerMatchOutcome `db:"outcome"`
	LagWinnerSide *MatchSide         `db:"lag_winner_side"`
	HomeGames     int16              `db:"home_games"`
	AwayGames     int16              `db:"away_games"`
	TotalInnings  *int16             `db:"total_innings"`
	HomeInnings   int16              `db:"home_innings"`
	AwayInnings   int16              `db:"away_innings"`
	HomeDefShots  int16              `db:"home_def_shots"`
	AwayDefShots  int16              `db:"away_def_shots"`
	HomeTimeouts  int16              `db:"home_timeouts"`
	AwayTimeouts  int16              `db:"away_timeouts"`
	HomePoints    int16              `db:"home_points"`
	AwayPoints    int16              `db:"away_points"`
	EnteredBy     *string            `db:"entered_by"`
	UpdatedAt     time.Time          `db:"updated_at"`
	Racks         []RackResult       `db:"-"`
}

type SubmissionRackResponse struct {
	RackNo       int     `json:"rack_no" example:"1"`
	BreakerSide  string  `json:"breaker_side" example:"HOME" enums:"HOME,AWAY"`
	WinnerSide   string  `json:"winner_side" example:"AWAY" enums:"HOME,AWAY"`
	Outcome      *string `json:"outcome" example:"MAKE_8"`
	TotalInnings int     `json:"total_innings" example:"3"`
	HomeInnings  int     `json:"home_innings" example:"2"`
	AwayInnings  int     `json:"away_innings" example:"2"`
	HomeDefShots int     `json:"home_def_shots" example:"0"`
	AwayDefShots int     `json:"away_def_shots" example:"1"`
}

type SubmissionPlayerMatchResponse struct {
	MatchOrder    int                      `json:"match_order" example:"1"`
	Outcome       string                   `json:"outcome" example:"PLAYED" enums:"PLAYED,FORFEIT_HOME,FORFEIT_AWAY"`
	LagWinnerSide *string                  `json:"lag_winner_side" enums:"HOME,AWAY"`
	HomeGames     int                      `json:"home_games" example:"2"`
	AwayGames     int                      `json:"away_games" example:"5"`
	TotalInnings  *int                     `json:"total_innings" example:"14"`
	HomeInnings   int                      `json:"home_innings" example:"8"`
	AwayInnings   int                      `json:"away_innings" example:"7"`
	HomeDefShots  int                      `json:"home_def_shots" example:"1"`
	AwayDefShots  int                      `json:"away_def_shots" example:"0"`
	HomeTimeouts  int                      `json:"home_timeouts" example:"1"`
	AwayTimeouts  int                      `json:"away_timeouts" example:"0"`
	HomePoints    int                      `json:"home_points" example:"0"`
	AwayPoints    int                      `json:"away_points" example:"2"`
	Racks         []SubmissionRackResponse `json:"racks"`
	UpdatedAt     time.Time                `json:"updated_at"`
}

func newSubmissionPlayerMatchResponse(submission SubmissionPlayerMatch) SubmissionPlayerMatchResponse {
	response := SubmissionPlayerMatchResponse{
		MatchOrder:   int(submission.MatchOrder),
		Outcome:      string(submission.Outcome),
		HomeGames:    int(submission.HomeGames),
		AwayGames:    int(submission.AwayGames),
		HomeInnings:  int(submission.HomeInnings),
		AwayInnings:  int(submission.AwayInnings),
		HomeDefShots: int(submission.HomeDefShots),
		AwayDefShots: int(submission.AwayDefShots),
		HomeTimeouts: int(submission.HomeTimeouts),
		AwayTimeouts: int(submission.AwayTimeouts),
		HomePoints:   int(submission.HomePoints),
		AwayPoints:   int(submission.AwayPoints),
		Racks:        make([]SubmissionRackResponse, 0, len(submission.Racks)),
		UpdatedAt:    submission.UpdatedAt,
	}
	if submission.LagWinnerSide != nil {
		side := string(*submission.LagWinnerSide)
		response.LagWinnerSide = &side
	}
	if submission.TotalInnings != nil {
		innings := int(*submission.TotalInnings)
		response.TotalInnings = &innings
	}
	for _, rack := range submission.Racks {
		response.Racks = append(response.Racks, SubmissionRackResponse{
			RackNo:       rack.RackNo,
			BreakerSide:  string(rack.BreakerSide),
			WinnerSide:   string(rack.WinnerSide),
			Outcome:      rack.Outcome,
			TotalInnings: rack.TotalInnings,
			HomeInnings:  rack.HomeInnings,
			AwayInnings:  rack.AwayInnings,
			HomeDefShots: rack.HomeDefShots,
			AwayDefShots: rack.AwayDefShots,
		})
	}
	return response
}

// canForfeit is whether a team with these players can't field anyone for the match being put
// up: no player who has not played fits under the cap, and every player who already played and
// fits has declined to replay it. Nobody can be made to play twice, but a team may not forfeit
// while someone who would agree has not been asked.
func canForfeit(players []PutUpRosterPlayer, skillLevelUsed, skillLevelCap int, declinedPlayerIDs []string) bool {
	if !newPutUpCandidates(players, skillLevelUsed, skillLevelCap).IsShortOfPlayers {
		return false
	}
	return !slices.ContainsFunc(players, func(player PutUpRosterPlayer) bool {
		fits := skillLevelUsed+int(player.SkillLevel) <= skillLevelCap
		return player.hasPlayed() && fits && !slices.Contains(declinedPlayerIDs, player.PlayerID)
	})
}

// ReplayRequestStatus is where one replay request is. The schema doesn't check it.
type ReplayRequestStatus string

// The put-up phone records the answer when it asks, so a request is never left waiting.
const (
	ReplayRequestStatusAgreed   ReplayRequestStatus = "AGREED"
	ReplayRequestStatusDeclined ReplayRequestStatus = "DECLINED"
)

// ReplayRequest is a player who already played this play day, asked to play Match MatchOrder too,
// and their answer.
type ReplayRequest struct {
	ID         string              `db:"id"`
	MatchOrder int16               `db:"match_order"`
	PlayerID   string              `db:"player_id"`
	PlayerName string              `db:"player_name"`
	Status     ReplayRequestStatus `db:"status"`
	UpdatedAt  time.Time           `db:"updated_at"`
}

// findReplayRequest is the request asking playerID to play Match matchOrder, or nil.
func findReplayRequest(requests []ReplayRequest, matchOrder int, playerID string) *ReplayRequest {
	index := slices.IndexFunc(requests, func(request ReplayRequest) bool {
		return int(request.MatchOrder) == matchOrder && request.PlayerID == playerID
	})
	if index < 0 {
		return nil
	}
	return &requests[index]
}

// isReplayAgreed is whether the player agreed to play Match matchOrder as a replay player.
func isReplayAgreed(requests []ReplayRequest, matchOrder int, playerID string) bool {
	request := findReplayRequest(requests, matchOrder, playerID)
	return request != nil && request.Status == ReplayRequestStatusAgreed
}

// declinedReplayPlayerIDs are the players who declined to replay Match matchOrder.
func declinedReplayPlayerIDs(requests []ReplayRequest, matchOrder int) []string {
	declined := []string{}
	for _, request := range requests {
		if int(request.MatchOrder) == matchOrder && request.Status == ReplayRequestStatusDeclined {
			declined = append(declined, request.PlayerID)
		}
	}
	return declined
}

type ReplayRequestResponse struct {
	ID         string    `json:"id" format:"uuid"`
	PlayerID   string    `json:"player_id" format:"uuid"`
	PlayerName string    `json:"player_name" example:"Nguyen Van Tuan"`
	MatchOrder int       `json:"match_order" example:"5"`
	Status     string    `json:"status" example:"AGREED" enums:"AGREED,DECLINED"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func newReplayRequestResponse(request ReplayRequest) ReplayRequestResponse {
	return ReplayRequestResponse{
		ID:         request.ID,
		PlayerID:   request.PlayerID,
		PlayerName: request.PlayerName,
		MatchOrder: int(request.MatchOrder),
		Status:     string(request.Status),
		UpdatedAt:  request.UpdatedAt,
	}
}

type LastResetResponse struct {
	MatchOrder int       `json:"match_order" example:"1"`
	Side       *string   `json:"side" enums:"HOME,AWAY"` // the team that reset it
	ResetAt    time.Time `json:"reset_at"`
}

type UpsertReplayRequestRequest struct {
	PlayerID string `json:"player_id" validate:"required,uuid" format:"uuid"`
	// true when the player agrees to play twice, false when they decline. Required.
	IsAgreed *bool `json:"is_agreed" validate:"required" example:"true"`
}

// ForfeitPlayerMatchServiceParams logs Match MatchOrder as forfeited by ForfeitingSide at
// put-up, with the other side's put-up player credited with the win.
type ForfeitPlayerMatchServiceParams struct {
	MatchOrder     int
	ForfeitingSide MatchSide
	WinnerPlayerID string
	FirstPutUpSide MatchSide // set by the service from the put-up order
}

type ForfeitPlayerMatchRequest struct {
	ForfeitingSide string `json:"forfeiting_side" validate:"required,oneof=HOME AWAY" example:"AWAY" enums:"HOME,AWAY"`
	// The other side's put-up player, credited with the win.
	WinnerPlayerID string `json:"winner_player_id" validate:"required,uuid" format:"uuid"`
}
