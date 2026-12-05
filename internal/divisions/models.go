package divisions

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// divisionSort is the only order the list offers; the cursor is tied to it.
var divisionSort = model.SortParams{Field: "name"}

type Division struct {
	ID            string    `db:"id"`
	SessionID     string    `db:"session_id"`
	Name          string    `db:"name"`
	Format        string    `db:"format"`
	SkillLevelCap int16     `db:"skill_level_cap"`
	CreatedAt     time.Time `db:"created_at"`
	UpdatedAt     time.Time `db:"updated_at"`
}

type ListDivisionsServiceParams struct {
	Page model.CursorParams
}

type DivisionResponse struct {
	ID            string    `json:"id" format:"uuid"`
	SessionID     string    `json:"session_id" format:"uuid"`
	Name          string    `json:"name" example:"8-Ball Open"`
	Format        string    `json:"format" example:"8-ball"`
	SkillLevelCap int       `json:"skill_level_cap" example:"23"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func newDivisionResponse(division Division) DivisionResponse {
	return DivisionResponse{
		ID:            division.ID,
		SessionID:     division.SessionID,
		Name:          division.Name,
		Format:        division.Format,
		SkillLevelCap: int(division.SkillLevelCap),
		CreatedAt:     division.CreatedAt,
		UpdatedAt:     division.UpdatedAt,
	}
}
