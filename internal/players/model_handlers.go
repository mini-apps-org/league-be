package players

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
)

type CreatePlayerRequest struct {
	FullName   string `json:"full_name" validate:"required" example:"Khoa Nguyen"`
	SkillLevel int16  `json:"skill_level" validate:"min=2,max=7" example:"5"`
	IsPaid     bool   `json:"is_paid" example:"true"`
	Status     string `json:"status,omitempty" validate:"omitempty,oneof=ACTIVE INACTIVE" example:"ACTIVE" enums:"ACTIVE,INACTIVE"`
}

type UpdatePlayerRequest struct {
	FullName         *string `json:"full_name,omitempty" example:"Khoa Nguyen"`
	SkillLevel       *int16  `json:"skill_level,omitempty" validate:"omitempty,min=2,max=7" example:"6"`
	SkillLevelReason *string `json:"skill_level_reason,omitempty" example:"Won the division playoffs"`
	IsPaid           *bool   `json:"is_paid,omitempty" example:"true"`
	Status           *string `json:"status,omitempty" validate:"omitempty,oneof=ACTIVE INACTIVE" example:"INACTIVE" enums:"ACTIVE,INACTIVE"`
}

// PlayerResponse never exposes user_id: has_account says whether one is linked.
type PlayerResponse struct {
	ID          string               `json:"id"`
	MemberID    string               `json:"member_id" example:"26120004"`
	FullName    string               `json:"full_name" example:"Khoa Nguyen"`
	SkillLevel  int16                `json:"skill_level" example:"5"`
	IsPaid      bool                 `json:"is_paid"`
	Status      string               `json:"status" example:"ACTIVE"`
	HasAccount  bool                 `json:"has_account"`
	ActiveTeams []PlayerTeamResponse `json:"active_teams"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

// PlayerTeamResponse is an active team in the current session, with the player's stats in its division.
type PlayerTeamResponse struct {
	TeamID        string    `json:"team_id"`
	TeamCode      string    `json:"team_code" example:"41501"`
	TeamName      string    `json:"team_name" example:"Corner Pocket Crew"`
	DivisionID    string    `json:"division_id"`
	DivisionName  string    `json:"division_name" example:"8-Ball Open"`
	PlayDay       *int16    `json:"play_day" example:"2"` // ISO weekday; null until the division has one
	IsCaptain     bool      `json:"is_captain"`
	JoinedAt      time.Time `json:"joined_at"`
	MatchesPlayed int64     `json:"matches_played"`
	MatchesWon    int64     `json:"matches_won"`
	TotalPoints   int64     `json:"total_points"`
}

type PlayerProfileResponse struct {
	PlayerResponse
	Stats PlayerSeasonStatsResponse `json:"stats"`
}

type PlayerSeasonStatsResponse struct {
	MatchesPlayed int64    `json:"matches_played"`
	MatchesWon    int64    `json:"matches_won"`
	TotalPoints   int64    `json:"total_points"`
	WinRate       *float64 `json:"win_rate" example:"0.62"` // null before the first match
}

type PlayerPastTeamResponse struct {
	ID           string    `json:"id"`
	TeamID       string    `json:"team_id"`
	TeamCode     string    `json:"team_code"`
	TeamName     string    `json:"team_name"`
	DivisionID   string    `json:"division_id"`
	DivisionName string    `json:"division_name"`
	SessionName  string    `json:"session_name" example:"Fall 2026"`
	JoinedAt     time.Time `json:"joined_at"`
	LeftAt       time.Time `json:"left_at"`
}

type PlayersSummaryResponse struct {
	Total      int64 `json:"total"`
	Unpaid     int64 `json:"unpaid"`
	FreeAgents int64 `json:"free_agents"`
	MultiTeam  int64 `json:"multi_team"`
}

// The newXResponse mappers copy fields by name where the names match;
// TestResponsesCopyEveryField fails if a rename leaves a response field unfilled.

func newPlayerResponse(player Player) PlayerResponse {
	response := common.CopyFieldsByName[PlayerResponse](&player)
	response.HasAccount = player.UserID != nil
	response.ActiveTeams = make([]PlayerTeamResponse, 0, len(player.ActiveTeams))
	for _, team := range player.ActiveTeams {
		response.ActiveTeams = append(response.ActiveTeams, common.CopyFieldsByName[PlayerTeamResponse](&team))
	}
	return response
}

func newPlayerProfileResponse(profile PlayerProfile) PlayerProfileResponse {
	stats := common.CopyFieldsByName[PlayerSeasonStatsResponse](&profile.Stats)
	if profile.Stats.MatchesPlayed > 0 {
		winRate := float64(profile.Stats.MatchesWon) / float64(profile.Stats.MatchesPlayed)
		stats.WinRate = &winRate
	}
	return PlayerProfileResponse{PlayerResponse: newPlayerResponse(profile.Player), Stats: stats}
}

func newPlayerPastTeamResponse(pastTeam PlayerPastTeam) PlayerPastTeamResponse {
	return common.CopyFieldsByName[PlayerPastTeamResponse](&pastTeam)
}

func newPlayersSummaryResponse(summary PlayersSummary) PlayersSummaryResponse {
	return common.CopyFieldsByName[PlayersSummaryResponse](&summary)
}
