package matches

import (
	"time"
)

// playerMatchesPerTeamMatch is the number of player matches in one team night.
const playerMatchesPerTeamMatch = 5

// TeamMatchStatus is where a team night is in its lifecycle. The schema doesn't check it.
type TeamMatchStatus string

const (
	TeamMatchStatusScheduled           TeamMatchStatus = "SCHEDULED"
	TeamMatchStatusInProgress          TeamMatchStatus = "IN_PROGRESS" // the first put-up is saved
	TeamMatchStatusPendingVerification TeamMatchStatus = "PENDING_VERIFICATION"
	TeamMatchStatusPublished           TeamMatchStatus = "PUBLISHED"
)

// MatchSide is one of the two teams of a team night.
type MatchSide string

const (
	MatchSideHome MatchSide = "HOME"
	MatchSideAway MatchSide = "AWAY"
)

var matchSides = []MatchSide{MatchSideHome, MatchSideAway}

// otherMatchSide is the side that is not side.
func otherMatchSide(side MatchSide) MatchSide {
	if side == MatchSideHome {
		return MatchSideAway
	}
	return MatchSideHome
}

type TeamMatch struct {
	ID              string          `db:"id"`
	DivisionID      string          `db:"division_id"`
	WeekNo          int16           `db:"week_no"`
	HomeTeamID      string          `db:"home_team_id"`
	HomeTeamName    string          `db:"home_team_name"`
	AwayTeamID      string          `db:"away_team_id"`
	AwayTeamName    string          `db:"away_team_name"`
	VenueID         *string         `db:"venue_id"`
	ScheduledAt     time.Time       `db:"scheduled_at"`
	Status          TeamMatchStatus `db:"status"`
	FirstPutUpSide  *MatchSide      `db:"first_put_up_side"`
	FirstPutUpSetBy *string         `db:"first_put_up_set_by"`
	FirstPutUpSetAt *time.Time      `db:"first_put_up_set_at"`
	CreatedAt       time.Time       `db:"created_at"`
	UpdatedAt       time.Time       `db:"updated_at"`
}

// PutUpOrder is the side that puts up first in each of Match 1 to 5: the coin flip's choice
// in Match 1, then alternating. Nil until the first put-up is saved.
func (m TeamMatch) PutUpOrder() []MatchSide {
	if m.FirstPutUpSide == nil {
		return nil
	}
	order := make([]MatchSide, playerMatchesPerTeamMatch)
	for i := range order {
		if i%2 == 0 {
			order[i] = *m.FirstPutUpSide
		} else {
			order[i] = otherMatchSide(*m.FirstPutUpSide)
		}
	}
	return order
}

// UpdateTeamMatchFirstPutUpServiceParams saves the coin flip's outcome: who puts up first in
// Match 1, and the account that saved it.
type UpdateTeamMatchFirstPutUpServiceParams struct {
	FirstPutUpSide  MatchSide
	FirstPutUpSetBy string
}

type UpdateTeamMatchFirstPutUpRequest struct {
	FirstPutUpSide string `json:"first_put_up_side" example:"HOME" enums:"HOME,AWAY"`
}

type TeamMatchResponse struct {
	ID              string     `json:"id" format:"uuid"`
	DivisionID      string     `json:"division_id" format:"uuid"`
	WeekNo          int        `json:"week_no" example:"10"`
	HomeTeamID      string     `json:"home_team_id" format:"uuid"`
	HomeTeamName    string     `json:"home_team_name" example:"Corner Pocket Crew"`
	AwayTeamID      string     `json:"away_team_id" format:"uuid"`
	AwayTeamName    string     `json:"away_team_name" example:"Eight Ball Bandits"`
	VenueID         *string    `json:"venue_id" format:"uuid"`
	ScheduledAt     time.Time  `json:"scheduled_at"`
	Status          string     `json:"status" example:"IN_PROGRESS" enums:"SCHEDULED,IN_PROGRESS,PENDING_VERIFICATION,PUBLISHED"`
	FirstPutUpSide  *string    `json:"first_put_up_side" example:"HOME" enums:"HOME,AWAY"` // null until the coin flip is saved
	FirstPutUpSetBy *string    `json:"first_put_up_set_by"`
	FirstPutUpSetAt *time.Time `json:"first_put_up_set_at"`
	// The side that puts up first in Match 1 to 5; null until the coin flip is saved.
	PutUpOrder []string  `json:"put_up_order" example:"HOME,AWAY,HOME,AWAY,HOME"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func newTeamMatchResponse(teamMatch TeamMatch) TeamMatchResponse {
	response := TeamMatchResponse{
		ID:              teamMatch.ID,
		DivisionID:      teamMatch.DivisionID,
		WeekNo:          int(teamMatch.WeekNo),
		HomeTeamID:      teamMatch.HomeTeamID,
		HomeTeamName:    teamMatch.HomeTeamName,
		AwayTeamID:      teamMatch.AwayTeamID,
		AwayTeamName:    teamMatch.AwayTeamName,
		VenueID:         teamMatch.VenueID,
		ScheduledAt:     teamMatch.ScheduledAt,
		Status:          string(teamMatch.Status),
		FirstPutUpSetBy: teamMatch.FirstPutUpSetBy,
		FirstPutUpSetAt: teamMatch.FirstPutUpSetAt,
		CreatedAt:       teamMatch.CreatedAt,
		UpdatedAt:       teamMatch.UpdatedAt,
	}
	if teamMatch.FirstPutUpSide != nil {
		side := string(*teamMatch.FirstPutUpSide)
		response.FirstPutUpSide = &side
	}
	if order := teamMatch.PutUpOrder(); order != nil {
		response.PutUpOrder = make([]string, 0, len(order))
		for _, side := range order {
			response.PutUpOrder = append(response.PutUpOrder, string(side))
		}
	}
	return response
}
