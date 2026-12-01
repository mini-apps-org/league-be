package roster

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
)

type AddRosterPlayerRequest struct {
	PlayerID string `json:"player_id" example:"2d9c4b1e-8f3a-4c57-b6d2-0e7a1f5c9b30"`
}

// TransferRosterPlayerRequest moves a player to TeamID; DivisionID defaults to the current one.
type TransferRosterPlayerRequest struct {
	TeamID     string `json:"team_id" example:"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44"`
	DivisionID string `json:"division_id,omitempty"`
}

type RosterPlayerResponse struct {
	RosterID      string    `json:"roster_id"`
	DivisionID    string    `json:"division_id"`
	TeamID        string    `json:"team_id"`
	PlayerID      string    `json:"player_id"`
	MemberID      string    `json:"member_id"`
	FullName      string    `json:"full_name"`
	SkillLevel    int16     `json:"skill_level"`
	IsPaid        bool      `json:"is_paid"`
	IsCaptain     bool      `json:"is_captain"`
	MatchesPlayed int32     `json:"matches_played"`
	MatchesWon    int32     `json:"matches_won"`
	TotalPoints   int32     `json:"total_points"`
	JoinedAt      time.Time `json:"joined_at"`
}

// RosterEventResponse is one roster change. player_* is null for CONFIRMED, changed_by_*
// once the account is deleted; related_team_id is the transfer's other team.
type RosterEventResponse struct {
	ID            string    `json:"id"`
	DivisionID    string    `json:"division_id"`
	TeamID        string    `json:"team_id"`
	EventType     string    `json:"event_type" enums:"ADDED,REMOVED,TRANSFERRED_IN,TRANSFERRED_OUT,CONFIRMED"`
	PlayerID      *string   `json:"player_id"`
	PlayerName    *string   `json:"player_name"`
	RelatedTeamID *string   `json:"related_team_id"`
	ChangedBy     *string   `json:"changed_by"`
	ChangedByName *string   `json:"changed_by_name"`
	CreatedAt     time.Time `json:"created_at"`
}

// RosterConfirmationResponse fields are null until a confirm and after any roster change.
type RosterConfirmationResponse struct {
	DivisionID        string     `json:"division_id"`
	TeamID            string     `json:"team_id"`
	RosterConfirmedAt *time.Time `json:"roster_confirmed_at"`
	RosterConfirmedBy *string    `json:"roster_confirmed_by"`
}

// Response mappers copy fields by name; TestResponsesCopyEveryField catches a missed rename.

func newRosterPlayerResponse(player RosterPlayer) RosterPlayerResponse {
	return common.CopyFieldsByName[RosterPlayerResponse](&player)
}

func newRosterEventResponse(event RosterEvent) RosterEventResponse {
	return common.CopyFieldsByName[RosterEventResponse](&event)
}

func newRosterConfirmationResponse(confirmation RosterConfirmation) RosterConfirmationResponse {
	return common.CopyFieldsByName[RosterConfirmationResponse](&confirmation)
}
