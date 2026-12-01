package roster

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/teams"
)

var (
	ErrPlayerNotFound          = errors.New("roster: player not found")
	ErrRosterPlayerNotFound    = errors.New("roster: player not on active roster")
	ErrPlayerAlreadyInDivision = errors.New("roster: player already on an active roster in division")
	ErrRosterSessionClosed     = errors.New("roster: session of division is complete or cancelled")
)

// rosterErrorMappings serves each sentinel the repository and TeamReader return.
var rosterErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrPlayerNotFound, Code: handler.CodeNotFound, Message: "player not found"},
	{Sentinel: ErrRosterPlayerNotFound, Code: handler.CodeNotFound, Message: "player is not on this team's active roster in the division"},
	{Sentinel: ErrPlayerAlreadyInDivision, Code: handler.CodeConflict, Message: "the player is already on an active roster in this division"},
	{Sentinel: ErrRosterSessionClosed, Code: handler.CodeConflict, Message: "the session has ended; its rosters are read-only"},

	// Teams sentinels from TeamReader and writes on a missing team, served as teams does.
	{Sentinel: teams.ErrTeamNotFound, Code: handler.CodeNotFound, Message: "team not found"},
	{Sentinel: teams.ErrTeamNotInDivision, Code: handler.CodeNotFound, Message: "the team has not entered this division"},
}
