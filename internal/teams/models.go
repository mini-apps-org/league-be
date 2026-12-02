// Package teams owns team CRUD. Who is on a team's roster is the roster package's.
package teams

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// Fields a team list can be sorted by: ?sort=name, or ?sort=-name for descending.
const (
	TeamSortByTeamCode  = "team_code"
	TeamSortByName      = "name"
	TeamSortByCreatedAt = "created_at"
)

var teamSortFields = []string{TeamSortByTeamCode, TeamSortByName, TeamSortByCreatedAt}

// Team belongs to one division for good; next season is a new team, which may reuse team_code.
type Team struct {
	ID              string    `db:"id"`
	DivisionID      string    `db:"division_id"`
	TeamCode        string    `db:"team_code"`
	Name            string    `db:"name"`
	CaptainPlayerID *string   `db:"captain_player_id"`
	VenueID         *string   `db:"venue_id"`
	CreatedAt       time.Time `db:"created_at"`
	UpdatedAt       time.Time `db:"updated_at"`
}

// ListTeamsServiceParams filters are ANDed; an empty one is not applied.
type ListTeamsServiceParams struct {
	DivisionID string
	VenueID    string
	Query      string // matches name or team_code, case-insensitive
	Sort       model.SortParams
	Page       model.CursorParams
}

// CreateTeamServiceParams creates a team in the one division it belongs to.
type CreateTeamServiceParams struct {
	DivisionID string
	TeamCode   string
	Name       string
	VenueID    *string
}

// UpdateTeamServiceParams is a partial update: nil leaves a field unchanged.
type UpdateTeamServiceParams struct {
	TeamCode        *string
	Name            *string
	CaptainPlayerID *string
	VenueID         *string
}

// BulkDeleteTeamsResult is the outcome of a best-effort bulk delete: every requested team
// is in exactly one of DeletedIDs and Failures.
type BulkDeleteTeamsResult struct {
	DeletedIDs []string
	Failures   []BulkDeleteTeamFailure
}

// BulkDeleteTeamFailure is one team a bulk delete could not delete. Err is what the single
// delete would have returned for it.
type BulkDeleteTeamFailure struct {
	TeamID string
	Err    error
}
