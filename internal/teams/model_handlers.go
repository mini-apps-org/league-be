package teams

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

type CreateTeamRequest struct {
	DivisionID string  `json:"division_id" validate:"required,uuid" example:"7b1f0a52-2c6e-4d0a-9a3e-1f0c2b9d4e11"`
	TeamCode   string  `json:"team_code" validate:"required" example:"41503"`
	Name       string  `json:"name" validate:"required" example:"Cue Masters"`
	VenueID    *string `json:"venue_id,omitempty" validate:"omitempty,uuid"`
}

type UpdateTeamRequest struct {
	TeamCode        *string `json:"team_code,omitempty" example:"41503"`
	Name            *string `json:"name,omitempty" example:"Cue Masters"`
	CaptainPlayerID *string `json:"captain_player_id,omitempty" validate:"omitempty,uuid"`
	VenueID         *string `json:"venue_id,omitempty" validate:"omitempty,uuid"`
}

type TeamResponse struct {
	ID              string    `json:"id"`
	DivisionID      string    `json:"division_id"`
	TeamCode        string    `json:"team_code"`
	Name            string    `json:"name"`
	CaptainPlayerID *string   `json:"captain_player_id"`
	VenueID         *string   `json:"venue_id"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// The newXResponse mappers copy fields by name; TestResponsesCopyEveryField fails if a
// rename leaves a response field unfilled.

type BulkDeleteTeamsRequest struct {
	IDs []string `json:"ids" validate:"required,dive,uuid" example:"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44"`
}

// BulkDeleteTeamsResponse lists every requested team once: deleted, or failed with the
// error the single delete would have returned.
type BulkDeleteTeamsResponse struct {
	DeletedIDs []string                        `json:"deleted_ids"`
	Failed     []BulkDeleteTeamFailureResponse `json:"failed"`
}

type BulkDeleteTeamFailureResponse struct {
	ID      string            `json:"id"`
	Code    handler.ErrorCode `json:"code" example:"404001"`
	Message string            `json:"message" example:"team not found"`
}

// newBulkDeleteTeamsResponse serves each failure as its public code and message;
// handler.AsAPIError turns an unclassified error into 500001 without its cause.
func newBulkDeleteTeamsResponse(result BulkDeleteTeamsResult) BulkDeleteTeamsResponse {
	failed := make([]BulkDeleteTeamFailureResponse, 0, len(result.Failures))
	for _, failure := range result.Failures {
		apiErr := handler.AsAPIError(failure.Err)
		failed = append(failed, BulkDeleteTeamFailureResponse{
			ID:      failure.TeamID,
			Code:    apiErr.Code,
			Message: apiErr.Message,
		})
	}
	return BulkDeleteTeamsResponse{DeletedIDs: result.DeletedIDs, Failed: failed}
}

func newTeamResponse(team Team) TeamResponse {
	return common.CopyFieldsByName[TeamResponse](&team)
}
