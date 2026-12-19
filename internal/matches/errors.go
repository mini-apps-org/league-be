package matches

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var (
	ErrTeamMatchNotFound    = errors.New("matches: team match not found")
	ErrFirstPutUpAlreadySet = errors.New("matches: first put-up already set")
	ErrNotOnTeamMatchRoster = errors.New("matches: not on either roster of the team match")
	ErrUserNotFound         = errors.New("matches: user not found")

	ErrPlayerMatchNotFound     = errors.New("matches: player match not found")
	ErrPutUpNotOpen            = errors.New("matches: put-up is not open")
	ErrPutUpLockHeld           = errors.New("matches: put-up lock held by another user")
	ErrPutUpLockNotHeld        = errors.New("matches: put-up lock not held")
	ErrPlayerMatchAlreadyPutUp = errors.New("matches: player match already put up")
	ErrPutUpOutOfOrder         = errors.New("matches: earlier player match not put up")
	ErrPreviousResultsMissing  = errors.New("matches: earlier player match not submitted by either team")
	ErrPlayerMatchNotPutUp     = errors.New("matches: player match has no races")
	ErrSubmissionLocked        = errors.New("matches: team submission locked")

	ErrScorekeeperHeld         = errors.New("matches: scorekeeper held by another user")
	ErrScorekeeperNotHeld      = errors.New("matches: player match has no scorekeeper")
	ErrScorekeeperVersionStale = errors.New("matches: scorekeeper version stale")
	ErrTakeoverPending         = errors.New("matches: take-over request already pending")
	ErrTakeoverNotPending      = errors.New("matches: take-over request no longer pending")
	ErrTakeoverNotReleased     = errors.New("matches: take-over request not released")
	ErrTakeoverRequestNotFound = errors.New("matches: take-over request not found")
)

// matchErrorMappings serves each sentinel the repository returns.
var matchErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrTeamMatchNotFound, Code: handler.CodeNotFound, Message: "team match not found"},
	{Sentinel: ErrNotOnTeamMatchRoster, Code: handler.CodePermissionDenied, Message: "only a player of either team can do this; you are on neither roster of this team match"},
	{Sentinel: ErrUserNotFound, Code: handler.CodeNotFound, Message: "user not found"},
	{Sentinel: ErrPlayerMatchNotFound, Code: handler.CodeNotFound, Message: "player match not found"},
	{Sentinel: ErrPutUpNotOpen, Code: handler.CodeConflict, Message: "put-up opens once the first put-up is saved, while the team match is IN_PROGRESS"},
	{Sentinel: ErrPutUpLockHeld, Code: handler.CodeConflict, Message: "another phone is putting up; wait until it confirms or its lock runs out"},
	{Sentinel: ErrPutUpLockNotHeld, Code: handler.CodeConflict, Message: "claim the put-up lock before confirming; yours is missing or has run out"},
	{Sentinel: ErrPlayerMatchAlreadyPutUp, Code: handler.CodeConflict, Message: "this player match is already put up"},
	{Sentinel: ErrPutUpOutOfOrder, Code: handler.CodeConflict, Message: "put up the earlier player matches first"},
	{Sentinel: ErrPreviousResultsMissing, Code: handler.CodeConflict, Message: "a team must submit the earlier player matches' results before the next put-up"},
	{Sentinel: ErrPlayerMatchNotPutUp, Code: handler.CodeConflict, Message: "this player match has no races to score against"},
	{Sentinel: ErrSubmissionLocked, Code: handler.CodeConflict, Message: "your team's submission is locked; it can no longer change"},
	{Sentinel: ErrScorekeeperHeld, Code: handler.CodeScorekeeperHeld},
	{Sentinel: ErrScorekeeperNotHeld, Code: handler.CodeScorekeeperNotHeld},
	{Sentinel: ErrScorekeeperVersionStale, Code: handler.CodeScorekeeperVersionStale},
	{Sentinel: ErrTakeoverPending, Code: handler.CodeTakeoverPending},
	{Sentinel: ErrTakeoverNotPending, Code: handler.CodeTakeoverNotPending},
	{Sentinel: ErrTakeoverNotReleased, Code: handler.CodeTakeoverNotPending, Message: "the scorekeeper has not released this match yet"},
	{Sentinel: ErrTakeoverRequestNotFound, Code: handler.CodeNotFound, Message: "take-over request not found"},
	{Sentinel: ErrFirstPutUpAlreadySet, Code: handler.CodeConflict, Message: "the first put-up is already saved, or the team match is no longer SCHEDULED"},
}
