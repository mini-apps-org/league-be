package schedules

import (
	"encoding/json"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
)

// UpdateMatchRequest: send only what changes, with the schedule's version.
type UpdateMatchRequest struct {
	Version        int32   `json:"version" validate:"required" example:"4"`
	ScheduledDate  *string `json:"scheduled_date" format:"date" example:"2027-03-04"`
	StartTime      *string `json:"start_time" example:"19:30"`
	VenueID        *string `json:"venue_id" validate:"omitempty,uuid" format:"uuid"`
	HomeTeamID     *string `json:"home_team_id" validate:"omitempty,uuid" format:"uuid"`
	AwayTeamID     *string `json:"away_team_id" validate:"omitempty,uuid" format:"uuid"`
	CaptainsAgreed bool    `json:"captains_agreed"`
	Reason         string  `json:"reason" example:"Venue flooded"` // 5 to 300 characters; required when there are warnings
}

// CreateMatchRequest: away_team_id null adds a bye.
type CreateMatchRequest struct {
	Version        int32   `json:"version" validate:"required" example:"4"`
	WeekNo         int     `json:"week_no" validate:"min=1,max=60" example:"5"`
	HomeTeamID     string  `json:"home_team_id" validate:"required,uuid" format:"uuid"`
	AwayTeamID     *string `json:"away_team_id" validate:"omitempty,uuid" format:"uuid"`
	ScheduledDate  *string `json:"scheduled_date" format:"date" example:"2027-03-04"` // the week's night when absent
	StartTime      *string `json:"start_time" example:"19:30"`                        // the schedule's when absent
	VenueID        *string `json:"venue_id" validate:"omitempty,uuid" format:"uuid"`  // the home team's when absent
	CaptainsAgreed bool    `json:"captains_agreed"`
	Reason         string  `json:"reason" example:"Make-up for the late team"`
}

type DeleteMatchRequest struct {
	Version int32  `json:"version" validate:"required" example:"4"`
	Reason  string `json:"reason" example:"Both teams withdrew from the night"` // required once published
}

// SeasonChangeRequest: REBUILD takes night_count and seed; TEAM_LEAVE and TEAM_JOIN take team_id,
// mode and, for a rebuild, seed; TEAM_VENUE takes team_id and venue_id.
type SeasonChangeRequest struct {
	Kind       string `json:"kind" validate:"required,oneof=REBUILD TEAM_LEAVE TEAM_JOIN TEAM_VENUE" example:"TEAM_LEAVE" enums:"REBUILD,TEAM_LEAVE,TEAM_JOIN,TEAM_VENUE"`
	TeamID     string `json:"team_id" validate:"required_unless=Kind REBUILD,omitempty,uuid" format:"uuid"`
	VenueID    string `json:"venue_id" validate:"required_if=Kind TEAM_VENUE,omitempty,uuid" format:"uuid"`
	Mode       string `json:"mode" validate:"omitempty,oneof=BYES FILL_BYES REBUILD" example:"BYES" enums:"BYES,FILL_BYES,REBUILD"`
	NightCount int    `json:"night_count" validate:"required_if=Kind REBUILD,omitempty,min=1,max=60" example:"16"`
	Seed       int64  `json:"seed" example:"1"`
}

type PreviewSeasonChangeRequest struct {
	Version int32               `json:"version" validate:"required" example:"5"`
	Change  SeasonChangeRequest `json:"change" validate:"required"`
}

type ApplySeasonChangeRequest struct {
	Version     int32               `json:"version" validate:"required" example:"5"`
	Change      SeasonChangeRequest `json:"change" validate:"required"`       // as previewed
	PreviewHash string              `json:"preview_hash" validate:"required"` // from the preview
	Reason      string              `json:"reason" example:"Team withdrew"`
}

func newSeasonChange(request SeasonChangeRequest) SeasonChange {
	return SeasonChange{
		Kind:       SeasonChangeKind(request.Kind),
		TeamID:     request.TeamID,
		VenueID:    request.VenueID,
		Mode:       SeasonChangeMode(request.Mode),
		NightCount: request.NightCount,
		Seed:       request.Seed,
	}
}

type ClashingPlayerResponse struct {
	ID       string `json:"id" format:"uuid"`
	FullName string `json:"full_name" example:"Le Minh Quan"`
}

// MatchChecksResponse: a block refuses the change, a warning needs a reason. swap is the week's
// other match or bye that would change with it, or null.
type MatchChecksResponse struct {
	Blocks          []string                 `json:"blocks" example:"TEAM_CLASH" enums:"TEAM_CLASH,DATE_IN_PAST,OUTSIDE_SESSION"`
	Warnings        []string                 `json:"warnings" example:"MAKEUP_WINDOW" enums:"MAKEUP_WINDOW,MAKEUP_LAST_WEEKS,MAKEUP_NOTICE,CAPTAINS_NOT_AGREED,PLAYER_CLASH,VENUE_OVER_CAPACITY"`
	ClashingPlayers []ClashingPlayerResponse `json:"clashing_players"` // behind PLAYER_CLASH
	Swap            *ChangedRowResponse      `json:"swap"`
}

type ChangedRowResponse struct {
	Before PreviewRowResponse `json:"before"`
	After  PreviewRowResponse `json:"after"`
}

// PreviewRowResponse is a match, or a bye when away_team is null.
type PreviewRowResponse struct {
	ID          *string                `json:"id" format:"uuid"` // null for a match that would be added
	WeekNo      int                    `json:"week_no" example:"8"`
	Status      string                 `json:"status" example:"SCHEDULED" enums:"DRAFT,SCHEDULED,BYE"`
	IsMakeup    bool                   `json:"is_makeup"`
	ScheduledAt time.Time              `json:"scheduled_at"`
	HomeTeam    ScheduleTeamResponse   `json:"home_team"`
	AwayTeam    *ScheduleTeamResponse  `json:"away_team"`
	Venue       *ScheduleVenueResponse `json:"venue"`
}

// SeasonChangePreviewResponse: send preview_hash back to apply it. Weeks up to kept_through_week
// keep their pairings; 0 keeps none.
type SeasonChangePreviewResponse struct {
	KeptThroughWeek int                     `json:"kept_through_week" example:"6"`
	NightCount      int                     `json:"night_count" example:"16"`
	Calendar        []ScheduleWeekResponse  `json:"calendar"`
	Added           []PreviewRowResponse    `json:"added"`
	Changed         []ChangedRowResponse    `json:"changed"`
	Removed         []PreviewRowResponse    `json:"removed"`
	Issues          []ScheduleIssueResponse `json:"issues"`        // of the season after the change; TEAM_CLASH can't be applied
	AllowedModes    []string                `json:"allowed_modes"` // for TEAM_LEAVE and TEAM_JOIN
	PreviewHash     string                  `json:"preview_hash"`
}

// ScheduleChangeResponse: before and after hold only what changed, with names, so they still read
// after a team or match is gone.
type ScheduleChangeResponse struct {
	ID                 string          `json:"id" format:"uuid"`
	Action             string          `json:"action" example:"MATCH_UPDATE" enums:"PUBLISH,MATCH_UPDATE,MATCH_ADD,MATCH_DELETE,REBUILD,TEAM_LEAVE,TEAM_JOIN,TEAM_VENUE"`
	TeamMatchID        *string         `json:"team_match_id" format:"uuid"` // the match may be gone
	WeekNo             *int            `json:"week_no" example:"5"`
	Before             json.RawMessage `json:"before" swaggertype:"object"`
	After              json.RawMessage `json:"after" swaggertype:"object"`
	Reason             *string         `json:"reason" example:"Venue flooded"`
	OverriddenWarnings []string        `json:"overridden_warnings" example:"MAKEUP_WINDOW"`
	ChangedBy          *string         `json:"changed_by"`
	ChangedByName      *string         `json:"changed_by_name" example:"Dev Admin"`
	CreatedAt          time.Time       `json:"created_at"`
}

func newPreviewRowResponse(match ScheduleMatch, location *time.Location) PreviewRowResponse {
	response := PreviewRowResponse{
		WeekNo:      int(match.WeekNo),
		Status:      string(match.Status),
		IsMakeup:    match.isMakeup(location),
		ScheduledAt: match.ScheduledAt,
		HomeTeam:    newHomeTeamResponse(match),
		Venue:       newScheduleVenueResponse(match),
	}
	if match.ID != "" {
		response.ID = &match.ID
	}
	if !match.isBye() {
		away := newAwayTeamResponse(match)
		response.AwayTeam = &away
	}
	return response
}

func newChangedRowResponse(change matchChange, location *time.Location) ChangedRowResponse {
	return ChangedRowResponse{
		Before: newPreviewRowResponse(*change.Before, location),
		After:  newPreviewRowResponse(*change.After, location),
	}
}

func newMatchChecksResponse(checks MatchEditChecks, location *time.Location) MatchChecksResponse {
	response := MatchChecksResponse{
		Blocks:          toStrings(checks.Blocks),
		Warnings:        toStrings(checks.Warnings),
		ClashingPlayers: make([]ClashingPlayerResponse, 0, len(checks.ClashingPlayers)),
	}
	for _, player := range checks.ClashingPlayers {
		response.ClashingPlayers = append(response.ClashingPlayers, ClashingPlayerResponse(player))
	}
	if checks.Swap != nil {
		swap := newChangedRowResponse(*checks.Swap, location)
		response.Swap = &swap
	}
	return response
}

func newSeasonChangePreviewResponse(preview SeasonChangePreview) SeasonChangePreviewResponse {
	response := SeasonChangePreviewResponse{
		KeptThroughWeek: preview.Plan.KeptWeekNo,
		NightCount:      preview.Plan.NightCount,
		Calendar:        newScheduleWeekResponses(preview.Plan.Weeks),
		Added:           []PreviewRowResponse{},
		Changed:         []ChangedRowResponse{},
		Removed:         []PreviewRowResponse{},
		Issues:          newScheduleIssueResponses(preview.Issues),
		AllowedModes:    toStrings(preview.Plan.AllowedModes),
		PreviewHash:     preview.Hash,
	}
	for _, change := range preview.Plan.Changes {
		switch {
		case change.Before == nil:
			response.Added = append(response.Added, newPreviewRowResponse(*change.After, preview.Location))
		case change.After == nil:
			response.Removed = append(response.Removed, newPreviewRowResponse(*change.Before, preview.Location))
		default:
			response.Changed = append(response.Changed, newChangedRowResponse(change, preview.Location))
		}
	}
	return response
}

func newScheduleChangeResponse(change ScheduleChange) ScheduleChangeResponse {
	return ScheduleChangeResponse{
		ID:                 change.ID,
		Action:             change.Action,
		TeamMatchID:        change.TeamMatchID,
		WeekNo:             common.OptionalInt(change.WeekNo),
		Before:             change.Before,
		After:              change.After,
		Reason:             change.Reason,
		OverriddenWarnings: change.OverriddenWarnings,
		ChangedBy:          change.ChangedBy,
		ChangedByName:      change.ChangedByName,
		CreatedAt:          change.CreatedAt,
	}
}

func toStrings[T ~string](values []T) []string {
	converted := make([]string, 0, len(values))
	for _, value := range values {
		converted = append(converted, string(value))
	}
	return converted
}
