package divisions

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// divisionSort is the only order the list offers; the cursor is tied to it.
var divisionSort = model.SortParams{Field: "name"}

type Division struct {
	ID               string         `db:"id"`
	SessionID        string         `db:"session_id"`
	SessionName      string         `db:"session_name"`
	Name             string         `db:"name"`
	Format           DivisionFormat `db:"format"`
	SkillLevelCap    int16          `db:"skill_level_cap"`
	RosterMinPlayers int16          `db:"roster_min_players"`
	RosterMaxPlayers int16          `db:"roster_max_players"`
	PlayDay          *int16         `db:"play_day"`
	StartTime        *string        `db:"start_time"` // "HH:MM", formatted by divisionColumns
	MaxTeams         *int16         `db:"max_teams"`
	Status           DivisionStatus `db:"status"`
	ByePoints        *int16         `db:"bye_points"`
	TeamCount        int64          `db:"team_count"`
	CreatedAt        time.Time      `db:"created_at"`
	UpdatedAt        time.Time      `db:"updated_at"`
}

type ListDivisionsServiceParams struct {
	SessionID string
	Page      model.CursorParams
}

// DivisionStatus is where a division is in its lifecycle. The schema doesn't check it.
type DivisionStatus string

// Division statuses, in lifecycle order. Changes between them are free for now.
const (
	DivisionStatusDraft     DivisionStatus = "DRAFT"
	DivisionStatusOpen      DivisionStatus = "OPEN" // taking teams
	DivisionStatusInPlay    DivisionStatus = "IN_PLAY"
	DivisionStatusCompleted DivisionStatus = "COMPLETED"
)

// DivisionFormat is the game a division plays. The schema doesn't check it.
type DivisionFormat string

const (
	DivisionFormat8Ball  DivisionFormat = "8-ball"
	DivisionFormat9Ball  DivisionFormat = "9-ball"
	DivisionFormat10Ball DivisionFormat = "10-ball"
)

// defaultByePoints is what a bye is worth in a new division of the format; nil when the rules
// don't say (10-ball).
func (f DivisionFormat) defaultByePoints() *int16 {
	switch f {
	case DivisionFormat8Ball:
		return common.Pointer[int16](8)
	case DivisionFormat9Ball:
		return common.Pointer[int16](60)
	default:
		return nil
	}
}

// maxByePoints is the most points a night can give in the format; 10-ball has no scoring rule yet.
func (f DivisionFormat) maxByePoints() int16 {
	if f == DivisionFormat8Ball {
		return 15
	}
	return 100
}

// CreateDivisionServiceParams creates a division in one session, for good. Status starts DRAFT.
type CreateDivisionServiceParams struct {
	SessionID        string
	Name             string
	Format           DivisionFormat
	PlayDay          *int16
	StartTime        *string // "HH:MM"
	MaxTeams         *int16
	RosterMinPlayers int16
	RosterMaxPlayers int16
	SkillLevelCap    int16
	ByePoints        *int16 // set by the service from Format
}

// UpdateDivisionServiceParams is a partial update: nil (or an unset Nullable) leaves a field
// unchanged. StartTime, MaxTeams and ByePoints can be cleared; PlayDay can't, a night is only changed.
type UpdateDivisionServiceParams struct {
	Name             *string
	Format           *DivisionFormat
	PlayDay          *int16
	StartTime        common.Nullable[string]
	MaxTeams         common.Nullable[int16]
	RosterMinPlayers *int16
	RosterMaxPlayers *int16
	SkillLevelCap    *int16
	Status           *DivisionStatus
	ByePoints        common.Nullable[int16]
}

// isEmpty is whether the update changes nothing. A field added to the struct belongs here too.
func (p UpdateDivisionServiceParams) isEmpty() bool {
	return p.Name == nil && p.Format == nil && p.PlayDay == nil && !p.StartTime.Set &&
		!p.MaxTeams.Set && p.RosterMinPlayers == nil && p.RosterMaxPlayers == nil &&
		p.SkillLevelCap == nil && p.Status == nil && !p.ByePoints.Set
}

// BulkDeleteDivisionsResult is the outcome of a best-effort bulk delete: every requested
// division is in exactly one of DeletedIDs and Failures.
type BulkDeleteDivisionsResult struct {
	DeletedIDs []string
	Failures   []BulkDeleteDivisionFailure
}

// BulkDeleteDivisionFailure is one division a bulk delete could not delete, and why.
type BulkDeleteDivisionFailure struct {
	DivisionID string
	Err        error
}

type BulkDeleteDivisionsRequest struct {
	IDs []string `json:"ids" validate:"required,dive,uuid" example:"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44"`
}

// BulkDeleteDivisionsResponse lists every requested division once: deleted, or failed with
// its error.
type BulkDeleteDivisionsResponse struct {
	DeletedIDs []string                            `json:"deleted_ids"`
	Failed     []BulkDeleteDivisionFailureResponse `json:"failed"`
}

type BulkDeleteDivisionFailureResponse struct {
	ID      string            `json:"id"`
	Code    handler.ErrorCode `json:"code" example:"409001"`
	Message string            `json:"message" example:"the division still has teams"`
}

// newBulkDeleteDivisionsResponse serves each failure as its public code and message;
// handler.AsAPIError turns an unclassified error into 500001 without its cause.
func newBulkDeleteDivisionsResponse(result BulkDeleteDivisionsResult) BulkDeleteDivisionsResponse {
	failed := make([]BulkDeleteDivisionFailureResponse, 0, len(result.Failures))
	for _, failure := range result.Failures {
		apiErr := handler.AsAPIError(failure.Err)
		failed = append(failed, BulkDeleteDivisionFailureResponse{
			ID:      failure.DivisionID,
			Code:    apiErr.Code,
			Message: apiErr.Message,
		})
	}
	return BulkDeleteDivisionsResponse{DeletedIDs: result.DeletedIDs, Failed: failed}
}

type CreateDivisionRequest struct {
	SessionID        string  `json:"session_id" validate:"required,uuid" format:"uuid"`
	Name             string  `json:"name" validate:"required" example:"415 · Tuesday 8-Ball"`
	Format           string  `json:"format" validate:"required,oneof=8-ball 9-ball 10-ball" example:"8-ball" enums:"8-ball,9-ball,10-ball"`
	PlayDay          *int16  `json:"play_day" validate:"omitempty,min=1,max=7" example:"2" minimum:"1" maximum:"7"` // ISO weekday, 1 = Monday
	StartTime        *string `json:"start_time" example:"19:30"`                                                    // league-local HH:MM; needs play_day
	MaxTeams         *int16  `json:"max_teams" validate:"omitempty,min=1" example:"12"`                             // null: no limit
	RosterMinPlayers int16   `json:"roster_min_players" validate:"min=1" example:"5"`
	RosterMaxPlayers int16   `json:"roster_max_players" validate:"min=1" example:"8"`
	SkillLevelCap    int16   `json:"skill_level_cap" validate:"min=1" example:"23"`
}

// UpdateDivisionRequest: send only what changes. start_time, max_teams and bye_points accept null to
// clear.
type UpdateDivisionRequest struct {
	Name             *string                 `json:"name,omitempty" example:"415 · Tuesday 8-Ball"`
	Format           *string                 `json:"format,omitempty" validate:"omitempty,oneof=8-ball 9-ball 10-ball" example:"8-ball" enums:"8-ball,9-ball,10-ball"`
	PlayDay          *int16                  `json:"play_day,omitempty" validate:"omitempty,min=1,max=7" example:"2" minimum:"1" maximum:"7"`
	StartTime        common.Nullable[string] `json:"start_time" swaggertype:"string" example:"19:30"`
	MaxTeams         common.Nullable[int16]  `json:"max_teams" swaggertype:"integer" example:"12"`
	RosterMinPlayers *int16                  `json:"roster_min_players,omitempty" validate:"omitempty,min=1" example:"5"`
	RosterMaxPlayers *int16                  `json:"roster_max_players,omitempty" validate:"omitempty,min=1" example:"8"`
	SkillLevelCap    *int16                  `json:"skill_level_cap,omitempty" validate:"omitempty,min=1" example:"23"`
	Status           *string                 `json:"status,omitempty" validate:"omitempty,oneof=DRAFT OPEN IN_PLAY COMPLETED" example:"OPEN" enums:"DRAFT,OPEN,IN_PLAY,COMPLETED"`
	ByePoints        common.Nullable[int16]  `json:"bye_points" swaggertype:"integer" example:"8"`
}

type DivisionResponse struct {
	ID               string    `json:"id" format:"uuid"`
	SessionID        string    `json:"session_id" format:"uuid"`
	SessionName      string    `json:"session_name" example:"Fall 2026"`
	Name             string    `json:"name" example:"415 · Tuesday 8-Ball"`
	Format           string    `json:"format" example:"8-ball"`
	SkillLevelCap    int       `json:"skill_level_cap" example:"23"`
	RosterMinPlayers int       `json:"roster_min_players" example:"5"`
	RosterMaxPlayers int       `json:"roster_max_players" example:"8"`
	PlayDay          *int      `json:"play_day" example:"2" minimum:"1" maximum:"7"` // ISO weekday, 1 = Monday; null until set
	StartTime        *string   `json:"start_time" example:"19:30"`                   // league-local HH:MM; null until set
	MaxTeams         *int      `json:"max_teams" example:"12"`                       // null: no limit set
	Status           string    `json:"status" example:"IN_PLAY" enums:"DRAFT,OPEN,IN_PLAY,COMPLETED"`
	ByePoints        *int      `json:"bye_points" example:"8"`  // what a team gets for a bye; null: not decided
	TeamCount        int       `json:"team_count" example:"10"` // teams not deleted
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func newDivisionResponse(division Division) DivisionResponse {
	return DivisionResponse{
		ID:               division.ID,
		SessionID:        division.SessionID,
		SessionName:      division.SessionName,
		Name:             division.Name,
		Format:           string(division.Format),
		SkillLevelCap:    int(division.SkillLevelCap),
		RosterMinPlayers: int(division.RosterMinPlayers),
		RosterMaxPlayers: int(division.RosterMaxPlayers),
		PlayDay:          common.OptionalInt(division.PlayDay),
		StartTime:        division.StartTime,
		MaxTeams:         common.OptionalInt(division.MaxTeams),
		Status:           string(division.Status),
		ByePoints:        common.OptionalInt(division.ByePoints),
		TeamCount:        int(division.TeamCount),
		CreatedAt:        division.CreatedAt,
		UpdatedAt:        division.UpdatedAt,
	}
}
