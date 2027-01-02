package schedules

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var (
	ErrDivisionNotFound     = errors.New("schedules: division not found")
	ErrSessionNotFound      = errors.New("schedules: session not found")
	ErrScheduleNotFound     = errors.New("schedules: schedule not found")
	ErrSchedulePublished    = errors.New("schedules: schedule already published")
	ErrScheduleVersionStale = errors.New("schedules: schedule version stale")
	ErrScheduleHasIssues    = errors.New("schedules: schedule has blocking issues")
	ErrScheduleNotPublished = errors.New("schedules: schedule not published")
	ErrMatchNotFound        = errors.New("schedules: match not found")
	ErrMatchLocked          = errors.New("schedules: match has started")
	ErrTeamHasMatch         = errors.New("schedules: team already has a match")
	ErrReasonRequired       = errors.New("schedules: reason required")
	ErrRebuildRequired      = errors.New("schedules: byes can't absorb the change")
	ErrPreviewStale         = errors.New("schedules: preview out of date")
	ErrNoActiveSession      = errors.New("schedules: no active session")
	ErrNoNextMatch          = errors.New("schedules: no next match")
)

// scheduleErrorMappings serves each sentinel. ErrNoActiveSession and ErrNoNextMatch are not
// here: the service turns them into empty fields.
var scheduleErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrDivisionNotFound, Code: handler.CodeNotFound, Message: "division not found"},
	{Sentinel: ErrSessionNotFound, Code: handler.CodeNotFound, Message: "session not found"},
	{Sentinel: ErrScheduleNotFound, Code: handler.CodeNotFound, Message: "the division is not scheduled"},
	{Sentinel: ErrSchedulePublished, Code: handler.CodeConflict, Message: "the schedule is already published"},
	{Sentinel: ErrScheduleVersionStale, Code: handler.CodeScheduleVersionStale, Message: "someone else changed this schedule; reload it and try again"},
	{Sentinel: ErrScheduleHasIssues, Code: handler.CodeScheduleHasIssues, Message: "fix the blocking issues before publishing"},
	{Sentinel: ErrScheduleNotPublished, Code: handler.CodeConflict, Message: "the schedule is still a draft; regenerate it instead"},
	{Sentinel: ErrMatchNotFound, Code: handler.CodeNotFound, Message: "match not found in this schedule"},
	{Sentinel: ErrMatchLocked, Code: handler.CodeScheduleMatchLocked},
	{Sentinel: ErrTeamHasMatch, Code: handler.CodeScheduleTeamClash, Message: "one of the teams already has a match that date or week"},
	{Sentinel: ErrReasonRequired, Code: handler.CodeScheduleReasonRequired, Message: "a reason is required"},
	{Sentinel: ErrRebuildRequired, Code: handler.CodeScheduleRebuildRequired, Message: "a week would have two byes, or has no bye to fill; rebuild the later weeks instead"},
	{Sentinel: ErrPreviewStale, Code: handler.CodeSchedulePreviewStale},
}
