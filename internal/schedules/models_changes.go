package schedules

import (
	"encoding/json"
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

type TeamStatus string

const (
	TeamStatusActive   TeamStatus = "ACTIVE"
	TeamStatusInactive TeamStatus = "INACTIVE"
)

type ScheduleVenue struct {
	ID              string  `db:"id"`
	Name            string  `db:"name"`
	Address         *string `db:"address"`
	MatchesPerNight *int16  `db:"matches_per_night"`
}

// SeasonTeam is a team of the division, active or not, with its home venue.
type SeasonTeam struct {
	ID                   string     `db:"id"`
	Code                 string     `db:"code"`
	Name                 string     `db:"name"`
	Status               TeamStatus `db:"status"`
	VenueID              *string    `db:"venue_id"`
	VenueName            *string    `db:"venue_name"`
	VenueAddress         *string    `db:"venue_address"`
	VenueMatchesPerNight *int16     `db:"venue_matches_per_night"`
}

func (t SeasonTeam) venue() *ScheduleVenue {
	if t.VenueID == nil {
		return nil
	}
	return &ScheduleVenue{ID: *t.VenueID, Name: *t.VenueName, Address: t.VenueAddress, MatchesPerNight: t.VenueMatchesPerNight}
}

func (t SeasonTeam) scheduleTeam() ScheduleTeam {
	return ScheduleTeam{ID: t.ID, VenueID: t.VenueID, VenueMatchesPerNight: t.VenueMatchesPerNight}
}

// VenueNight is how many matches the other divisions have at a venue on a date.
type VenueNight struct {
	VenueID    string    `db:"venue_id"`
	PlayDate   time.Time `db:"play_date"`
	MatchCount int64     `db:"match_count"`
}

type ClashingPlayer struct {
	ID       string `db:"id"`
	FullName string `db:"full_name"`
}

// UpdateMatchServiceParams changes one match; nil fields stay as they are.
type UpdateMatchServiceParams struct {
	Version        int32
	ScheduledDate  *string // "YYYY-MM-DD"
	StartTime      *string // "HH:MM"
	VenueID        *string
	HomeTeamID     *string
	AwayTeamID     *string
	CaptainsAgreed bool
	Reason         string
}

// CreateMatchServiceParams adds a match, or a bye when AwayTeamID is nil. The date, time and
// venue default to the week's night and the home team's venue.
type CreateMatchServiceParams struct {
	Version        int32
	WeekNo         int
	HomeTeamID     string
	AwayTeamID     *string
	ScheduledDate  *string // "YYYY-MM-DD"
	StartTime      *string // "HH:MM"
	VenueID        *string
	CaptainsAgreed bool
	Reason         string
}

// MatchEditChecks is what stands against an edit of a published match, and the other match it
// would change.
type MatchEditChecks struct {
	Blocks          []MoveCheckCode
	Warnings        []MoveCheckCode
	ClashingPlayers []ClashingPlayer
	Swap            *matchChange
}

type SeasonChangeKind string

const (
	SeasonChangeRebuild   SeasonChangeKind = "REBUILD"
	SeasonChangeTeamLeave SeasonChangeKind = "TEAM_LEAVE"
	SeasonChangeTeamJoin  SeasonChangeKind = "TEAM_JOIN"
	SeasonChangeTeamVenue SeasonChangeKind = "TEAM_VENUE"
)

type SeasonChangeMode string

const (
	SeasonChangeModeByes     SeasonChangeMode = "BYES"      // a leaving team's opponents get byes
	SeasonChangeModeFillByes SeasonChangeMode = "FILL_BYES" // a joining team takes the byes
	SeasonChangeModeRebuild  SeasonChangeMode = "REBUILD"
)

// SeasonChange is a change to the rest of a published season. NightCount is for REBUILD, TeamID
// for the others, Mode for TEAM_LEAVE and TEAM_JOIN, VenueID for TEAM_VENUE.
type SeasonChange struct {
	Kind       SeasonChangeKind
	TeamID     string
	VenueID    string
	Mode       SeasonChangeMode
	NightCount int
	Seed       int64
}

type ApplySeasonChangeServiceParams struct {
	Version     int32
	Change      SeasonChange
	PreviewHash string
	Reason      string
}

type SeasonChangePreview struct {
	Plan     seasonPlan
	Issues   []ScheduleIssue
	Hash     string
	Location *time.Location
}

var scheduleChangeSort = model.SortParams{Field: "created_at", Desc: true}

type ListScheduleChangesServiceParams struct {
	DivisionID string
	Page       model.CursorParams
}

// ScheduleChange is one line of a published schedule's log. WeekNo is nil when the change isn't
// about one match.
type ScheduleChange struct {
	ID                 string          `db:"id"`
	TeamMatchID        *string         `db:"team_match_id"`
	WeekNo             *int16          `db:"week_no"`
	Action             string          `db:"action"`
	Before             json.RawMessage `db:"before"`
	After              json.RawMessage `db:"after"`
	Reason             *string         `db:"reason"`
	OverriddenWarnings []string        `db:"overridden_warnings"`
	ChangedBy          *string         `db:"changed_by"`
	ChangedByName      *string         `db:"changed_by_name"`
	CreatedAt          time.Time       `db:"created_at"`
}
