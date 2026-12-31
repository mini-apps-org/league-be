package matches

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var (
	ErrTeamMatchNotFound    = errors.New("matches: team match not found")
	ErrFirstPutUpAlreadySet = errors.New("matches: first put-up already set")
	ErrTeamMatchTooEarly    = errors.New("matches: team match dated later than today")
	ErrNotOnTeamMatchRoster = errors.New("matches: not on either roster of the team match")

	ErrPlayerMatchNotFound     = errors.New("matches: player match not found")
	ErrPutUpNotOpen            = errors.New("matches: put-up is not open")
	ErrPutUpLockHeld           = errors.New("matches: put-up lock held by another user")
	ErrPutUpLockNotHeld        = errors.New("matches: put-up lock not held")
	ErrPlayerMatchAlreadyPutUp = errors.New("matches: player match already put up")
	ErrPutUpOutOfOrder         = errors.New("matches: earlier player match not put up")
	ErrPlayerMatchNotPutUp     = errors.New("matches: player match has no races")
	ErrSubmissionLocked        = errors.New("matches: team submission locked")
	ErrSubmissionNotOpen       = errors.New("matches: team match not taking submissions")
	ErrSubmissionIncomplete    = errors.New("matches: team submission missing player matches")
	ErrPublishNotOpen          = errors.New("matches: team match not pending verification")

	ErrScorekeeperHeld         = errors.New("matches: scorekeeper held by another user")
	ErrScorekeeperNotHeld      = errors.New("matches: player match has no scorekeeper")
	ErrScorekeeperVersionStale = errors.New("matches: scorekeeper version stale")
	ErrTakeoverPending         = errors.New("matches: take-over request already pending")
	ErrTakeoverNotPending      = errors.New("matches: take-over request no longer pending")
	ErrTakeoverNotReleased     = errors.New("matches: take-over request not released")
	ErrTakeoverRequestNotFound = errors.New("matches: take-over request not found")

	ErrSubmissionPlayerMatchNotFound = errors.New("matches: team has not sent this player match")
	ErrForfeitNotAllowed             = errors.New("matches: team still has a player who has not played")
	ErrPlayerMatchHasResult          = errors.New("matches: a team has sent this player match's result")
	ErrResetNotAllowed               = errors.New("matches: only the match's scorekeeper can reset it")
	ErrReplayNotAgreed               = errors.New("matches: replay player has not agreed")
	ErrReplayNotNeeded               = errors.New("matches: player has not played, or the team is not short of players")
)

// matchErrorMappings serves each sentinel the repository returns.
var matchErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrTeamMatchNotFound, Code: handler.CodeNotFound, Message: "team match not found"},
	{Sentinel: ErrNotOnTeamMatchRoster, Code: handler.CodePermissionDenied, Message: "only a player of either team can do this; you are on neither roster of this team match"},
	{Sentinel: ErrPlayerMatchNotFound, Code: handler.CodeNotFound, Message: "player match not found"},
	{Sentinel: ErrPutUpNotOpen, Code: handler.CodeConflict, Message: "put-up opens once the first put-up is saved, while the team match is IN_PROGRESS"},
	{Sentinel: ErrPutUpLockHeld, Code: handler.CodePutUpLockHeld},
	{Sentinel: ErrPutUpLockNotHeld, Code: handler.CodePutUpLockNotHeld},
	{Sentinel: ErrPlayerMatchAlreadyPutUp, Code: handler.CodeConflict, Message: "this player match is already put up"},
	{Sentinel: ErrPutUpOutOfOrder, Code: handler.CodeConflict, Message: "put up the earlier player matches first"},
	{Sentinel: ErrPlayerMatchNotPutUp, Code: handler.CodeConflict, Message: "this player match has no races to score against"},
	{Sentinel: ErrSubmissionLocked, Code: handler.CodeSubmissionLocked},
	{Sentinel: ErrSubmissionNotOpen, Code: handler.CodeConflict, Message: "scorecards are submitted while the team match is IN_PROGRESS; both are already in"},
	{Sentinel: ErrSubmissionIncomplete, Code: handler.CodeConflict, Message: "send the results of all 5 player matches before submitting the scorecard"},
	{Sentinel: ErrPublishNotOpen, Code: handler.CodeConflict, Message: "a team match is published once both captains have submitted, while it is PENDING_VERIFICATION"},
	{Sentinel: ErrScorekeeperHeld, Code: handler.CodeScorekeeperHeld},
	{Sentinel: ErrScorekeeperNotHeld, Code: handler.CodeScorekeeperNotHeld},
	{Sentinel: ErrScorekeeperVersionStale, Code: handler.CodeScorekeeperVersionStale},
	{Sentinel: ErrTakeoverPending, Code: handler.CodeTakeoverPending},
	{Sentinel: ErrTakeoverNotPending, Code: handler.CodeTakeoverNotPending},
	{Sentinel: ErrTakeoverNotReleased, Code: handler.CodeTakeoverNotPending, Message: "the scorekeeper has not released this match yet"},
	{Sentinel: ErrTakeoverRequestNotFound, Code: handler.CodeNotFound, Message: "take-over request not found"},
	{Sentinel: ErrSubmissionPlayerMatchNotFound, Code: handler.CodeNotFound, Message: "your team has not sent this match's result"},
	{Sentinel: ErrForfeitNotAllowed, Code: handler.CodeForfeitNotAllowed},
	{Sentinel: ErrPlayerMatchHasResult, Code: handler.CodePlayerMatchHasResult},
	{Sentinel: ErrResetNotAllowed, Code: handler.CodePermissionDenied, Message: "only the scorekeeper of this match can reset it"},
	{Sentinel: ErrReplayNotAgreed, Code: handler.CodeReplayNotAgreed},
	{Sentinel: ErrReplayNotNeeded, Code: handler.CodeConflict, Message: "only a player who already played, on a team short of players, can be asked to replay"},
	{Sentinel: ErrTeamMatchTooEarly, Code: handler.CodeTeamMatchTooEarly},
	{Sentinel: ErrFirstPutUpAlreadySet, Code: handler.CodeConflict, Message: "the first put-up is already saved, or the team match is no longer SCHEDULED"},
}
