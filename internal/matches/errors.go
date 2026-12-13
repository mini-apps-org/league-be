package matches

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var (
	ErrTeamMatchNotFound    = errors.New("matches: team match not found")
	ErrFirstPutUpAlreadySet = errors.New("matches: first put-up already set")
)

// matchErrorMappings serves each sentinel the repository returns.
var matchErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrTeamMatchNotFound, Code: handler.CodeNotFound, Message: "team match not found"},
	{Sentinel: ErrFirstPutUpAlreadySet, Code: handler.CodeConflict, Message: "the first put-up is already saved, or the team match is no longer SCHEDULED"},
}
