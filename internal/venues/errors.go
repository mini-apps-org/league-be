package venues

import (
	"errors"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

var ErrVenueNotFound = errors.New("venues: venue not found")

var venueErrorMappings = []handler.ErrorMapping{
	{Sentinel: ErrVenueNotFound, Code: handler.CodeNotFound, Message: "venue not found"},
}
