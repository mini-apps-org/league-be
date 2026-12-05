package teams

import (
	"strings"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

type CreateTeamRequest struct {
	DivisionID string  `json:"division_id" validate:"required,uuid" format:"uuid" example:"7b1f0a52-2c6e-4d0a-9a3e-1f0c2b9d4e11"`
	TeamCode   string  `json:"team_code" validate:"required,team_code" example:"41503"`
	Name       string  `json:"name" validate:"required,max=100" example:"Cue Masters"`
	VenueID    *string `json:"venue_id,omitempty" validate:"omitnil,uuid" format:"uuid"`
}

func (req *CreateTeamRequest) Normalise() {
	req.TeamCode = normaliseTeamCode(req.TeamCode)
	req.Name = strings.TrimSpace(req.Name)
}

type UpdateTeamRequest struct {
	TeamCode        *string `json:"team_code,omitempty" validate:"omitnil,team_code" example:"41503"`
	Name            *string `json:"name,omitempty" validate:"omitnil,min=1,max=100" example:"Cue Masters"`
	CaptainPlayerID *string `json:"captain_player_id,omitempty" validate:"omitnil,uuid" format:"uuid"`
	VenueID         *string `json:"venue_id,omitempty" validate:"omitnil,uuid" format:"uuid"`
}

func (req *UpdateTeamRequest) Normalise() {
	if req.TeamCode != nil {
		teamCode := normaliseTeamCode(*req.TeamCode)
		req.TeamCode = &teamCode
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		req.Name = &name
	}
}

// normaliseTeamCode accepts a code typed in lower case; the stored form is upper case.
func normaliseTeamCode(teamCode string) string {
	return strings.ToUpper(strings.TrimSpace(teamCode))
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

// BulkDeleteTeamsRequest counts repeated ids against the 100; the service deletes each once.
type BulkDeleteTeamsRequest struct {
	IDs []string `json:"ids" validate:"required,min=1,max=100,dive,uuid" example:"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44"`
}

// Normalise writes each id in canonical form, the form the delete statements return, so
// a repeat in another case is one id. An id that does not parse is left for the uuid tag.
func (req *BulkDeleteTeamsRequest) Normalise() {
	for i, id := range req.IDs {
		if canonical, err := common.NormaliseUUID(id); err == nil {
			req.IDs[i] = canonical
		}
	}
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
