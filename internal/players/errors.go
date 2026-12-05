package players

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var (
	ErrPlayerNotFound       = errors.New("players: player not found")
	ErrPlayerNotSoftDeleted = errors.New("players: player not soft-deleted")
	ErrPlayerHasHistory     = errors.New("players: player has history")
	ErrMemberIDExhausted    = errors.New("players: member ids exhausted for the month")
)

// playerErrorMappings serves each sentinel the repository returns.
var playerErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrPlayerNotFound, Code: handler.CodeNotFound, Message: "player not found"},
	{Sentinel: ErrPlayerNotSoftDeleted, Code: handler.CodeConflict, Message: "delete the player before deleting them permanently"},
	{Sentinel: ErrPlayerHasHistory, Code: handler.CodeConflict, Message: "the player has roster, match or skill level history and cannot be removed"},
	{Sentinel: ErrMemberIDExhausted, Code: handler.CodeConflict, Message: "no member ids are left this month"},
}
