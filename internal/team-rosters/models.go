// Package roster owns team rosters: membership, the change log, the division's roster rules
// and confirmation.
package roster

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// Roster sort fields: the columns of the roster screen.
const (
	RosterSortByFullName      = "full_name"
	RosterSortByMemberID      = "member_id"
	RosterSortBySkillLevel    = "skill_level"
	RosterSortByMatchesPlayed = "matches_played"
	RosterSortByMatchesWon    = "matches_won"
	RosterSortByTotalPoints   = "total_points"
	RosterSortByJoinedAt      = "joined_at"
)

var rosterSortFields = []string{
	RosterSortByFullName, RosterSortByMemberID, RosterSortBySkillLevel,
	RosterSortByMatchesPlayed, RosterSortByMatchesWon, RosterSortByTotalPoints, RosterSortByJoinedAt,
}

// RosterPlayer is an active roster row with its player and their stats in the division.
type RosterPlayer struct {
	RosterID      string    `db:"roster_id"`
	DivisionID    string    `db:"division_id"`
	TeamID        string    `db:"team_id"`
	PlayerID      string    `db:"player_id"`
	MemberID      string    `db:"member_id"`
	FullName      string    `db:"full_name"`
	SkillLevel    int16     `db:"skill_level"`
	IsPaid        bool      `db:"is_paid"`
	IsCaptain     bool      `db:"is_captain"`
	MatchesPlayed int32     `db:"matches_played"`
	MatchesWon    int32     `db:"matches_won"`
	TotalPoints   int32     `db:"total_points"`
	JoinedAt      time.Time `db:"joined_at"`
}

type ListRosterPlayersServiceParams struct {
	DivisionID string
	TeamID     string
	Query      string // matches full_name or member_id, case-insensitive
	Sort       model.SortParams
	Page       model.CursorParams
}

// RosterEntryServiceParams names one player's place on a team within a division.
type RosterEntryServiceParams struct {
	DivisionID string
	TeamID     string
	PlayerID   string
}

type TransferRosterPlayerServiceParams struct {
	From         RosterEntryServiceParams
	ToDivisionID string // the target team's division, set by the service
	ToTeamID     string
}

// Event types of team_roster_events; a transfer writes one TRANSFERRED_ event per team.
const (
	RosterEventAdded          = "ADDED"
	RosterEventRemoved        = "REMOVED"
	RosterEventTransferredIn  = "TRANSFERRED_IN"
	RosterEventTransferredOut = "TRANSFERRED_OUT"
	RosterEventConfirmed      = "CONFIRMED"
)

// rosterEventSort is the only order of a roster's history: newest first.
var rosterEventSort = model.SortParams{Field: "created_at", Desc: true}

// RosterEvent is a team_roster_events row with names. PlayerID is nil for CONFIRMED;
// ChangedBy is nil once the account is deleted.
type RosterEvent struct {
	ID            string    `db:"id"`
	DivisionID    string    `db:"division_id"`
	TeamID        string    `db:"team_id"`
	EventType     string    `db:"event_type"`
	PlayerID      *string   `db:"player_id"`
	PlayerName    *string   `db:"player_name"`
	RelatedTeamID *string   `db:"related_team_id"`
	ChangedBy     *string   `db:"changed_by"`
	ChangedByName *string   `db:"changed_by_name"`
	CreatedAt     time.Time `db:"created_at"`
}

// CreateRosterEventServiceParams is one change to log; empty IDs are stored as NULL.
type CreateRosterEventServiceParams struct {
	DivisionID    string
	TeamID        string
	PlayerID      string
	EventType     string
	ChangedBy     string
	RelatedTeamID string
}

type ListRosterEventsServiceParams struct {
	DivisionID string
	TeamID     string
	Page       model.CursorParams
}

// RosterRules are a division's roster limits: the player range, default 2-8.
type RosterRules struct {
	MinPlayers *int16 `db:"roster_min_players"`
	MaxPlayers *int16 `db:"roster_max_players"`
}

// RosterSummary is the team's active roster in a division, as the rules count it.
type RosterSummary struct {
	ActivePlayers int64 `db:"active_players"`
	UnpaidPlayers int64 `db:"unpaid_players"`
}

// RosterConfirmation is when and by whom the roster was confirmed: nil until a confirm and
// after any later roster change.
type RosterConfirmation struct {
	DivisionID        string     `db:"division_id"`
	TeamID            string     `db:"team_id"`
	RosterConfirmedAt *time.Time `db:"roster_confirmed_at"`
	RosterConfirmedBy *string    `db:"roster_confirmed_by"`
}
