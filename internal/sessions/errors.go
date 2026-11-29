package sessions

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var (
	ErrSessionNotFound       = errors.New("sessions: league session not found")
	ErrSessionNotSoftDeleted = errors.New("sessions: league session not soft-deleted")
	ErrDuplicateSessionName  = errors.New("sessions: duplicate league session name")
	ErrInvalidSession        = errors.New("sessions: league session breaks a schema check")
	ErrSessionActiveConflict = errors.New("sessions: another league session became active concurrently")
	ErrSessionHasSharedTeams = errors.New("sessions: league session homes teams that play in another session")
	ErrNoDefaultLeague       = errors.New("sessions: not exactly one active league")
)

// sessionErrorMappings is how the service serves each sentinel the repository returns.
var sessionErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrSessionNotFound, Code: handler.CodeNotFound, Message: "league session not found"},
	{Sentinel: ErrSessionNotSoftDeleted, Code: handler.CodeConflict, Message: "delete the league session before deleting it permanently"},
	{Sentinel: ErrDuplicateSessionName, Code: handler.CodeConflict, Message: "a league session with that name already exists"},
	{Sentinel: ErrInvalidSession, Code: handler.CodeValidationFailed},
	{Sentinel: ErrSessionActiveConflict, Code: handler.CodeConflict, Message: "another league session was made active at the same time; try again"},
	{Sentinel: ErrSessionHasSharedTeams, Code: handler.CodeConflict, Message: "teams created in this session also play in another session; move or remove them first"},
	{Sentinel: ErrNoDefaultLeague, Code: handler.CodeInternal},
}
