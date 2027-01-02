package schedules

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
)

// scheduleStateNone is the state served for a division without a schedule row.
const scheduleStateNone = "NONE"

// GenerateScheduleRequest: version is null for a first draft, and the draft's version after that.
type GenerateScheduleRequest struct {
	Version       *int32 `json:"version" example:"3"`
	FirstPlayDate string `json:"first_play_date" validate:"required" format:"date" example:"2027-01-12"`
	NightCount    int    `json:"night_count" validate:"min=1,max=60" example:"16" minimum:"1" maximum:"60"`
	Seed          int64  `json:"seed" example:"1"` // another seed gives another schedule
}

type PublishScheduleRequest struct {
	Version int32 `json:"version" validate:"required" example:"3"`
}

type ReplaceSessionNoPlayDatesRequest struct {
	Dates []SessionNoPlayDateRequest `json:"dates" validate:"required,max=100,dive"`
}

type SessionNoPlayDateRequest struct {
	PlayDate string `json:"play_date" validate:"required" format:"date" example:"2027-02-09"`
	Reason   string `json:"reason" validate:"required" example:"Tết"`
}

type ReplaceDivisionNoPlayDatesRequest struct {
	Dates []DivisionNoPlayDateRequest `json:"dates" validate:"required,max=100,dive"`
}

// DivisionNoPlayDateRequest: is_play_allowed true plays on a date the session is closed; false
// closes an extra night, and then reason is required.
type DivisionNoPlayDateRequest struct {
	PlayDate      string `json:"play_date" validate:"required" format:"date" example:"2027-02-09"`
	Reason        string `json:"reason" validate:"required_unless=IsPlayAllowed true" example:"Venue closed"`
	IsPlayAllowed bool   `json:"is_play_allowed" example:"false"`
}

type SessionScheduleResponse struct {
	DivisionID    string  `json:"division_id" format:"uuid"`
	DivisionName  string  `json:"division_name" example:"415 · Tuesday 8-Ball"`
	Format        string  `json:"format" example:"8-ball"`
	PlayDay       *int    `json:"play_day" example:"2" minimum:"1" maximum:"7"` // ISO weekday; null until set
	StartTime     *string `json:"start_time" example:"19:30"`
	TeamCount     int     `json:"team_count" example:"10"` // active teams
	State         string  `json:"state" example:"DRAFT" enums:"NONE,DRAFT,PUBLISHED"`
	Version       *int32  `json:"version" example:"3"`
	FirstPlayDate *string `json:"first_play_date" format:"date" example:"2027-01-12"`
	NightCount    *int    `json:"night_count" example:"16"`
	BlockingCount int     `json:"blocking_count" example:"2"`
	WarningCount  int     `json:"warning_count" example:"1"`
}

// DivisionScheduleResponse: state NONE has null settings and empty lists.
type DivisionScheduleResponse struct {
	DivisionID    string                  `json:"division_id" format:"uuid"`
	State         string                  `json:"state" example:"DRAFT" enums:"NONE,DRAFT,PUBLISHED"`
	Version       *int32                  `json:"version" example:"3"` // send it back with the next write
	FirstPlayDate *string                 `json:"first_play_date" format:"date" example:"2027-01-12"`
	NightCount    *int                    `json:"night_count" example:"16"`
	Seed          *int64                  `json:"seed" example:"1"`
	PublishedAt   *time.Time              `json:"published_at"`
	Timezone      string                  `json:"timezone" example:"Asia/Ho_Chi_Minh"`
	TeamCount     int                     `json:"team_count" example:"10"` // active teams
	Calendar      []ScheduleWeekResponse  `json:"calendar"`
	Matches       []AdminMatchResponse    `json:"matches"`
	Byes          []ScheduleByeResponse   `json:"byes"`
	Issues        []ScheduleIssueResponse `json:"issues"`
}

type ScheduleWeekResponse struct {
	Kind     string  `json:"kind" example:"REGULAR" enums:"REGULAR,NO_PLAY"`
	WeekNo   *int    `json:"week_no" example:"5"` // null for NO_PLAY
	PlayDate string  `json:"play_date" format:"date" example:"2027-02-02"`
	Reason   *string `json:"reason" example:"Tết"`
}

type ScheduleTeamResponse struct {
	ID   string `json:"id" format:"uuid"`
	Code string `json:"code" example:"41501"`
	Name string `json:"name" example:"Corner Pocket Crew"`
}

type ScheduleVenueResponse struct {
	ID      string  `json:"id" format:"uuid"`
	Name    string  `json:"name" example:"The Rack Room"`
	Address *string `json:"address" example:"12 Nguyen Hue, District 1"`
}

type AdminMatchResponse struct {
	ID                  string                 `json:"id" format:"uuid"`
	WeekNo              int                    `json:"week_no" example:"5"`
	Status              string                 `json:"status" example:"DRAFT" enums:"DRAFT,SCHEDULED,IN_PROGRESS,PENDING_VERIFICATION,PUBLISHED"`
	IsLocked            bool                   `json:"is_locked"` // the night has started: no more changes
	IsMakeup            bool                   `json:"is_makeup"` // moved to another date after publishing
	ScheduledAt         time.Time              `json:"scheduled_at"`
	OriginalScheduledAt *time.Time             `json:"original_scheduled_at"`
	HomeTeam            ScheduleTeamResponse   `json:"home_team"`
	AwayTeam            ScheduleTeamResponse   `json:"away_team"`
	Venue               *ScheduleVenueResponse `json:"venue"`
}

type ScheduleByeResponse struct {
	ID     string               `json:"id" format:"uuid"`
	WeekNo int                  `json:"week_no" example:"5"`
	Team   ScheduleTeamResponse `json:"team"`
}

type ScheduleIssueResponse struct {
	Code     string   `json:"code" example:"VENUE_MISSING" enums:"TEAM_TWICE,TEAM_CLASH,TEAM_MISSING,TWO_BYES,VENUE_MISSING,OUTSIDE_SESSION,SETTINGS_CHANGED,NO_PLAY_CHANGED,VENUE_OVER_CAPACITY,LONG_RUN,HOME_AWAY_UNEVEN"`
	Severity string   `json:"severity" example:"BLOCKING" enums:"BLOCKING,WARNING"`
	WeekNo   *int     `json:"week_no" example:"4"`
	TeamIDs  []string `json:"team_ids"`
	MatchID  *string  `json:"match_id" format:"uuid"`
	VenueID  *string  `json:"venue_id" format:"uuid"`
	PlayDate *string  `json:"play_date" format:"date" example:"2027-02-02"`
}

type SessionNoPlayDateResponse struct {
	PlayDate string `json:"play_date" format:"date" example:"2027-02-09"`
	Reason   string `json:"reason" example:"Tết"`
}

type ReplaceSessionNoPlayDatesResponse struct {
	Dates             []SessionNoPlayDateResponse `json:"dates"`
	AffectedDivisions []AffectedDivisionResponse  `json:"affected_divisions"`
}

// AffectedDivisionResponse is a division that plays on a date just added or removed. Its
// schedule doesn't move: a draft must be regenerated, a published one rebuilt.
type AffectedDivisionResponse struct {
	DivisionID    string   `json:"division_id" format:"uuid"`
	DivisionName  string   `json:"division_name" example:"415 · Tuesday 8-Ball"`
	ScheduleState string   `json:"schedule_state" example:"PUBLISHED" enums:"NONE,DRAFT,PUBLISHED"`
	PlayDates     []string `json:"play_dates" example:"2027-02-09"`
}

type DivisionNoPlayDateResponse struct {
	PlayDate      string  `json:"play_date" format:"date" example:"2027-02-09"`
	Reason        *string `json:"reason" example:"Tết"`
	Source        string  `json:"source" example:"SESSION" enums:"SESSION,DIVISION"`
	IsPlayAllowed bool    `json:"is_play_allowed"` // the division plays although the session is closed
}

// PlayerScheduleResponse: session is null when no session is active; next_match is null when no
// match is left.
type PlayerScheduleResponse struct {
	Session   *ActiveSessionResponse `json:"session"`
	Teams     []PlayerTeamResponse   `json:"teams"`
	NextMatch *NextMatchResponse     `json:"next_match"`
	ThisWeek  []TeamWeekResponse     `json:"this_week"`
}

type ActiveSessionResponse struct {
	ID       string `json:"id" format:"uuid"`
	Name     string `json:"name" example:"Spring 2027"`
	Timezone string `json:"timezone" example:"Asia/Ho_Chi_Minh"`
}

type PlayerTeamResponse struct {
	ID                  string `json:"id" format:"uuid"`
	Code                string `json:"code" example:"41501"`
	Name                string `json:"name" example:"Corner Pocket Crew"`
	DivisionID          string `json:"division_id" format:"uuid"`
	DivisionName        string `json:"division_name" example:"415 · Tuesday 8-Ball"`
	IsSchedulePublished bool   `json:"is_schedule_published"`
}

type NextMatchResponse struct {
	SeasonMatchResponse
	DivisionID   string `json:"division_id" format:"uuid"`
	PlayerTeamID string `json:"player_team_id" format:"uuid"` // the caller's side
}

// TeamWeekResponse is what a team does on its league night within 7 days from today.
type TeamWeekResponse struct {
	TeamID   string  `json:"team_id" format:"uuid"`
	Kind     string  `json:"kind" example:"BYE" enums:"MATCH,BYE,NO_PLAY"`
	WeekNo   *int    `json:"week_no" example:"5"`
	PlayDate string  `json:"play_date" format:"date" example:"2027-02-02"`
	Reason   *string `json:"reason" example:"Tết"`
}

// DivisionSeasonResponse: is_published false has empty lists, whether or not a draft exists.
type DivisionSeasonResponse struct {
	DivisionID    string                 `json:"division_id" format:"uuid"`
	IsPublished   bool                   `json:"is_published"`
	Timezone      string                 `json:"timezone" example:"Asia/Ho_Chi_Minh"`
	CurrentWeekNo *int                   `json:"current_week_no" example:"5"`
	Calendar      []ScheduleWeekResponse `json:"calendar"`
	Matches       []SeasonMatchResponse  `json:"matches"`
	Byes          []SeasonByeResponse    `json:"byes"`
}

// SeasonMatchResponse: points are null until the League Operator publishes the result.
type SeasonMatchResponse struct {
	ID          string                 `json:"id" format:"uuid"`
	WeekNo      int                    `json:"week_no" example:"5"`
	Status      string                 `json:"status" example:"SCHEDULED" enums:"SCHEDULED,IN_PROGRESS,PENDING_VERIFICATION,PUBLISHED"`
	IsMakeup    bool                   `json:"is_makeup"`
	ScheduledAt time.Time              `json:"scheduled_at"`
	HomeTeam    ScheduleTeamResponse   `json:"home_team"`
	AwayTeam    ScheduleTeamResponse   `json:"away_team"`
	Venue       *ScheduleVenueResponse `json:"venue"`
	HomePoints  *int                   `json:"home_points" example:"9"`
	AwayPoints  *int                   `json:"away_points" example:"6"`
}

type SeasonByeResponse struct {
	WeekNo int                  `json:"week_no" example:"5"`
	Team   ScheduleTeamResponse `json:"team"`
}

func newSessionScheduleResponse(detail ScheduleDetail) SessionScheduleResponse {
	response := SessionScheduleResponse{
		DivisionID:   detail.Division.ID,
		DivisionName: detail.Division.Name,
		Format:       detail.Division.Format,
		PlayDay:      common.OptionalInt(detail.Division.PlayDay),
		StartTime:    detail.Division.StartTime,
		TeamCount:    detail.TeamCount,
		State:        scheduleStateNone,
	}
	if schedule := detail.Schedule; schedule != nil {
		response.State = string(schedule.Status)
		response.Version = &schedule.Version
		response.FirstPlayDate = formatOptionalDate(&schedule.FirstPlayDate)
		response.NightCount = common.OptionalInt(&schedule.NightCount)
	}
	for _, issue := range detail.Issues {
		if issue.Severity == IssueSeverityBlocking {
			response.BlockingCount++
		} else {
			response.WarningCount++
		}
	}
	return response
}

func newDivisionScheduleResponse(detail ScheduleDetail) DivisionScheduleResponse {
	response := DivisionScheduleResponse{
		DivisionID: detail.Division.ID,
		State:      scheduleStateNone,
		Timezone:   detail.Division.Timezone,
		TeamCount:  detail.TeamCount,
		Calendar:   newScheduleWeekResponses(detail.Weeks),
		Matches:    []AdminMatchResponse{},
		Byes:       []ScheduleByeResponse{},
		Issues:     newScheduleIssueResponses(detail.Issues),
	}
	if schedule := detail.Schedule; schedule != nil {
		response.State = string(schedule.Status)
		response.Version = &schedule.Version
		response.FirstPlayDate = formatOptionalDate(&schedule.FirstPlayDate)
		response.NightCount = common.OptionalInt(&schedule.NightCount)
		response.Seed = &schedule.Seed
		response.PublishedAt = schedule.PublishedAt
	}
	for _, match := range detail.Matches {
		if match.isBye() {
			response.Byes = append(response.Byes, ScheduleByeResponse{ID: match.ID, WeekNo: int(match.WeekNo), Team: newHomeTeamResponse(match)})
			continue
		}
		response.Matches = append(response.Matches, AdminMatchResponse{
			ID:                  match.ID,
			WeekNo:              int(match.WeekNo),
			Status:              string(match.Status),
			IsLocked:            match.isLocked(),
			IsMakeup:            match.isMakeup(detail.Location),
			ScheduledAt:         match.ScheduledAt,
			OriginalScheduledAt: match.OriginalScheduledAt,
			HomeTeam:            newHomeTeamResponse(match),
			AwayTeam:            newAwayTeamResponse(match),
			Venue:               newScheduleVenueResponse(match),
		})
	}
	return response
}

func newScheduleIssueResponses(issues []ScheduleIssue) []ScheduleIssueResponse {
	responses := make([]ScheduleIssueResponse, 0, len(issues))
	for _, issue := range issues {
		responses = append(responses, ScheduleIssueResponse{
			Code:     string(issue.Code),
			Severity: string(issue.Severity),
			WeekNo:   issue.WeekNo,
			TeamIDs:  issue.TeamIDs,
			MatchID:  issue.MatchID,
			VenueID:  issue.VenueID,
			PlayDate: formatOptionalDate(issue.PlayDate),
		})
	}
	return responses
}

func newScheduleWeekResponses(weeks []ScheduleWeek) []ScheduleWeekResponse {
	responses := make([]ScheduleWeekResponse, 0, len(weeks))
	for _, week := range weeks {
		responses = append(responses, ScheduleWeekResponse{
			Kind:     string(week.Kind),
			WeekNo:   common.OptionalInt(week.WeekNo),
			PlayDate: formatDate(week.PlayDate),
			Reason:   week.Reason,
		})
	}
	return responses
}

func newHomeTeamResponse(match ScheduleMatch) ScheduleTeamResponse {
	return ScheduleTeamResponse{ID: match.HomeTeamID, Code: match.HomeTeamCode, Name: match.HomeTeamName}
}

// newAwayTeamResponse is for a match, never a bye.
func newAwayTeamResponse(match ScheduleMatch) ScheduleTeamResponse {
	return ScheduleTeamResponse{ID: *match.AwayTeamID, Code: *match.AwayTeamCode, Name: *match.AwayTeamName}
}

func newScheduleVenueResponse(match ScheduleMatch) *ScheduleVenueResponse {
	if match.VenueID == nil {
		return nil
	}
	return &ScheduleVenueResponse{ID: *match.VenueID, Name: *match.VenueName, Address: match.VenueAddress}
}

func newSeasonMatchResponse(match ScheduleMatch, location *time.Location) SeasonMatchResponse {
	response := SeasonMatchResponse{
		ID:          match.ID,
		WeekNo:      int(match.WeekNo),
		Status:      string(match.Status),
		IsMakeup:    match.isMakeup(location),
		ScheduledAt: match.ScheduledAt,
		HomeTeam:    newHomeTeamResponse(match),
		AwayTeam:    newAwayTeamResponse(match),
		Venue:       newScheduleVenueResponse(match),
	}
	if match.Status == MatchStatusPublished {
		response.HomePoints = common.OptionalInt(&match.HomePoints)
		response.AwayPoints = common.OptionalInt(&match.AwayPoints)
	}
	return response
}

func newDivisionSeasonResponse(season DivisionSeason) DivisionSeasonResponse {
	response := DivisionSeasonResponse{
		DivisionID:    season.DivisionID,
		IsPublished:   season.IsPublished,
		Timezone:      season.Location.String(),
		CurrentWeekNo: season.CurrentWeekNo,
		Calendar:      newScheduleWeekResponses(season.Weeks),
		Matches:       []SeasonMatchResponse{},
		Byes:          []SeasonByeResponse{},
	}
	for _, match := range season.Matches {
		if match.isBye() {
			response.Byes = append(response.Byes, SeasonByeResponse{WeekNo: int(match.WeekNo), Team: newHomeTeamResponse(match)})
			continue
		}
		response.Matches = append(response.Matches, newSeasonMatchResponse(match, season.Location))
	}
	return response
}

func newPlayerScheduleResponse(schedule PlayerSchedule) PlayerScheduleResponse {
	response := PlayerScheduleResponse{
		Teams:    make([]PlayerTeamResponse, 0, len(schedule.Teams)),
		ThisWeek: make([]TeamWeekResponse, 0, len(schedule.ThisWeek)),
	}
	if schedule.Session != nil {
		session := ActiveSessionResponse(*schedule.Session)
		response.Session = &session
	}
	for _, team := range schedule.Teams {
		response.Teams = append(response.Teams, PlayerTeamResponse(team))
	}
	if match := schedule.NextMatch; match != nil {
		response.NextMatch = &NextMatchResponse{
			SeasonMatchResponse: newSeasonMatchResponse(match.ScheduleMatch, schedule.Location),
			DivisionID:          match.DivisionID,
			PlayerTeamID:        match.PlayerTeamID,
		}
	}
	for _, week := range schedule.ThisWeek {
		response.ThisWeek = append(response.ThisWeek, TeamWeekResponse{
			TeamID:   week.TeamID,
			Kind:     string(week.Kind),
			WeekNo:   common.OptionalInt(week.WeekNo),
			PlayDate: formatDate(week.PlayDate),
			Reason:   week.Reason,
		})
	}
	return response
}

func newSessionNoPlayDateResponses(dates []SessionNoPlayDate) []SessionNoPlayDateResponse {
	responses := make([]SessionNoPlayDateResponse, 0, len(dates))
	for _, date := range dates {
		responses = append(responses, SessionNoPlayDateResponse{PlayDate: formatDate(date.PlayDate), Reason: date.Reason})
	}
	return responses
}

func newReplaceSessionNoPlayDatesResponse(result SessionNoPlayDatesResult) ReplaceSessionNoPlayDatesResponse {
	divisions := make([]AffectedDivisionResponse, 0, len(result.AffectedDivisions))
	for _, division := range result.AffectedDivisions {
		playDates := make([]string, 0, len(division.PlayDates))
		for _, date := range division.PlayDates {
			playDates = append(playDates, formatDate(date))
		}
		divisions = append(divisions, AffectedDivisionResponse{
			DivisionID:    division.ID,
			DivisionName:  division.Name,
			ScheduleState: division.ScheduleState,
			PlayDates:     playDates,
		})
	}
	return ReplaceSessionNoPlayDatesResponse{Dates: newSessionNoPlayDateResponses(result.Dates), AffectedDivisions: divisions}
}

func newDivisionNoPlayDateResponses(dates []DivisionNoPlayDate) []DivisionNoPlayDateResponse {
	responses := make([]DivisionNoPlayDateResponse, 0, len(dates))
	for _, date := range dates {
		responses = append(responses, DivisionNoPlayDateResponse{
			PlayDate:      formatDate(date.PlayDate),
			Reason:        date.Reason,
			Source:        string(date.Source),
			IsPlayAllowed: date.IsPlayAllowed,
		})
	}
	return responses
}

func formatDate(date time.Time) string {
	return date.Format(time.DateOnly)
}

func formatOptionalDate(date *time.Time) *string {
	if date == nil {
		return nil
	}
	formatted := formatDate(*date)
	return &formatted
}
