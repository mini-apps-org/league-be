// Package teams owns team CRUD and a team's entries into divisions. Who is on a team's
// roster is the roster package's.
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

// Team is permanent: one row and one team_code for life. It plays a season by entering
// a division (DivisionTeam).
type Team struct {
	ID              string    `db:"id"`
	TeamCode        string    `db:"team_code"`
	Name            string    `db:"name"`
	CaptainPlayerID *string   `db:"captain_player_id"`
	VenueID         *string   `db:"venue_id"`
	CreatedAt       time.Time `db:"created_at"`
	UpdatedAt       time.Time `db:"updated_at"`
}

type DivisionTeam struct {
	DivisionID string    `db:"division_id"`
	TeamID     string    `db:"team_id"`
	CreatedAt  time.Time `db:"created_at"`
}

// ListTeamsServiceParams filters are ANDed; an empty one is not applied.
type ListTeamsServiceParams struct {
	DivisionID string
	VenueID    string
	Query      string // matches name or team_code, case-insensitive
	Sort       model.SortParams
	Page       model.CursorParams
}

// CreateTeamServiceParams creates a team in its home division: teams.division_id is NOT
// NULL, and the team is entered into that division in the same transaction.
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
