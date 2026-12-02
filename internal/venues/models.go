package venues

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// venueSort is the only order the list offers; the cursor is tied to it.
var venueSort = model.SortParams{Field: "name"}

type Venue struct {
	ID        string    `db:"id"`
	LeagueID  *string   `db:"league_id"`
	Name      string    `db:"name"`
	Address   *string   `db:"address"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

type ListVenuesServiceParams struct {
	Page model.CursorParams
}

type VenueResponse struct {
	ID        string    `json:"id" format:"uuid"`
	LeagueID  *string   `json:"league_id" format:"uuid"`
	Name      string    `json:"name" example:"Corner Pocket"`
	Address   *string   `json:"address" example:"12 Main St"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func newVenueResponse(venue Venue) VenueResponse {
	return VenueResponse{
		ID:        venue.ID,
		LeagueID:  venue.LeagueID,
		Name:      venue.Name,
		Address:   venue.Address,
		CreatedAt: venue.CreatedAt,
		UpdatedAt: venue.UpdatedAt,
	}
}
