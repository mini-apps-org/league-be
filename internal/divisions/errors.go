package divisions

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var (
	ErrDivisionNotFound        = errors.New("divisions: division not found")
	ErrDivisionNotSoftDeleted  = errors.New("divisions: division not soft-deleted")
	ErrSessionNotFound         = errors.New("divisions: session not found")
	ErrDuplicateDivisionName   = errors.New("divisions: duplicate division name")
	ErrRosterRange             = errors.New("divisions: roster min above max")
	ErrStartTimeWithoutPlayDay = errors.New("divisions: start time without play day")
	ErrDivisionHasTeams        = errors.New("divisions: division has teams")
	ErrDivisionHasResults      = errors.New("divisions: division has results")
	ErrSchedulePublished       = errors.New("divisions: schedule is published")
)

// divisionErrorMappings serves each sentinel the repository returns.
var divisionErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrDivisionNotFound, Code: handler.CodeNotFound, Message: "division not found"},
	{Sentinel: ErrDivisionNotSoftDeleted, Code: handler.CodeConflict, Message: "delete the division before deleting it permanently"},
	{Sentinel: ErrSessionNotFound, Code: handler.CodeValidationFailed, Message: "session_id does not match a session"},
	{Sentinel: ErrDuplicateDivisionName, Code: handler.CodeConflict, Message: "a division with that name already exists in the session"},
	{Sentinel: ErrRosterRange, Code: handler.CodeValidationFailed, Message: "roster_min_players must be at most roster_max_players"},
	{Sentinel: ErrStartTimeWithoutPlayDay, Code: handler.CodeValidationFailed, Message: "start_time needs a play_day"},
	{Sentinel: ErrDivisionHasTeams, Code: handler.CodeConflict, Message: "the division still has teams"},
	{Sentinel: ErrDivisionHasResults, Code: handler.CodeConflict, Message: "the division has matches or stats, so it can't be deleted permanently"},
	{Sentinel: ErrSchedulePublished, Code: handler.CodeScheduleIsPublished, Message: "the schedule is published, so play_day and start_time can't change"},
}
