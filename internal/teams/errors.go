package teams

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var (
	// Teams
	ErrTeamNotFound       = errors.New("teams: team not found")
	ErrTeamNotSoftDeleted = errors.New("teams: team not soft-deleted")
	ErrDuplicateTeamCode  = errors.New("teams: duplicate team code")
	ErrDivisionNotFound   = errors.New("teams: division not found")
	ErrVenueNotFound      = errors.New("teams: venue not found")
	ErrTeamHasMatches     = errors.New("teams: team has matches")
	ErrTeamNotInDivision  = errors.New("teams: team not in division")
	ErrSchedulePublished  = errors.New("teams: team is in a published schedule")

	// Players: the captain_player_id a team names must exist.
	ErrPlayerNotFound = errors.New("teams: player not found")
)

// teamErrorMappings serves each sentinel the repository returns.
var teamErrorMappings = []handler.ErrorMapping{
	// Teams
	{Sentinel: ErrTeamNotFound, Code: handler.CodeNotFound, Message: "team not found"},
	{Sentinel: ErrTeamNotInDivision, Code: handler.CodeNotFound, Message: "the team is not in this division"},
	{Sentinel: ErrDivisionNotFound, Code: handler.CodeValidationFailed, Message: "division_id does not match a division"},
	{Sentinel: ErrVenueNotFound, Code: handler.CodeValidationFailed, Message: "venue_id does not match a venue"},
	{Sentinel: ErrDuplicateTeamCode, Code: handler.CodeConflict, Message: "a team with that team_code already exists"},
	{Sentinel: ErrTeamNotSoftDeleted, Code: handler.CodeConflict, Message: "delete the team before deleting it permanently"},
	{Sentinel: ErrTeamHasMatches, Code: handler.CodeConflict, Message: "the team has scheduled or played matches"},
	{Sentinel: ErrSchedulePublished, Code: handler.CodeScheduleIsPublished, Message: "the team is in a published schedule; change it on the schedule page"},

	// Players
	{Sentinel: ErrPlayerNotFound, Code: handler.CodeNotFound, Message: "player not found"},
}
