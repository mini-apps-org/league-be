// Package sessions owns league sessions: the seasons of play stored in league_sessions.
// They are unrelated to the login sessions in auth.
package sessions

import (
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// SessionType and SessionStatus mirror the CHECKs on league_sessions in
// 000001-init.sql; a value added there must be added here.
type SessionType string

const (
	SessionTypeSpring SessionType = "SPRING"
	SessionTypeSummer SessionType = "SUMMER"
	SessionTypeFall   SessionType = "FALL"
)

var sessionTypes = []SessionType{
	SessionTypeSpring, SessionTypeSummer, SessionTypeFall,
}

type SessionStatus string

const (
	SessionStatusDraft      SessionStatus = "DRAFT"
	SessionStatusInProgress SessionStatus = "IN_PROGRESS"
	SessionStatusComplete   SessionStatus = "COMPLETE"
	SessionStatusCancelled  SessionStatus = "CANCELLED"
)

var sessionStatuses = []SessionStatus{
	SessionStatusDraft, SessionStatusInProgress,
	SessionStatusComplete, SessionStatusCancelled,
}

// Fields a league session list can be sorted by: ?sort=name, or ?sort=-name for descending.
const (
	SessionSortByName        = "name"
	SessionSortByStartsOn    = "starts_on"
	SessionSortBySessionYear = "session_year"
)

var sessionSortFields = []string{
	SessionSortByName, SessionSortByStartsOn, SessionSortBySessionYear,
}

// Newest first. model.ParseSort defaults to ascending, so an empty ?sort= is replaced
// with this rather than passed a default field.
var defaultSessionSort = model.SortParams{Field: SessionSortByStartsOn, Desc: true}

const (
	sessionNameMinLength  = 3
	sessionNameMaxLength  = 60
	sessionMinSessionYear = 2000
	sessionMaxSessionYear = 2100
)

// Session is a league_sessions row plus two values derived from its team matches.
// StartsOn and EndsOn are DATEs: midnight UTC, with no time-of-day meaning.
type Session struct {
	ID          string        `db:"id"`
	LeagueID    string        `db:"league_id"`
	Name        string        `db:"name"`
	SessionType SessionType   `db:"session_type"`
	SessionYear int16         `db:"session_year"`
	StartsOn    time.Time     `db:"starts_on"`
	EndsOn      time.Time     `db:"ends_on"`
	Status      SessionStatus `db:"status"`
	IsActive    bool          `db:"is_active"`
	// Distinct team_matches.week_no values across the session's divisions.
	WeekCount int64 `db:"week_count"`
	// True when any of the session's team matches has status submitted.
	HasSubmittedResults bool      `db:"has_submitted_results"`
	CreatedAt           time.Time `db:"created_at"`
	UpdatedAt           time.Time `db:"updated_at"`
}

// SessionWeek summarises one week_no of a session's team matches.
type SessionWeek struct {
	WeekNo           int16     `db:"week_no"`
	MatchCount       int64     `db:"match_count"`
	SubmittedCount   int64     `db:"submitted_count"`
	FirstScheduledAt time.Time `db:"first_scheduled_at"`
}

// ListSessionsServiceParams filters are ANDed; an empty one is not applied.
type ListSessionsServiceParams struct {
	Query       string
	SessionType SessionType
	SessionYear int
	Status      SessionStatus
	Sort        model.SortParams
	Page        model.CursorParams
}

type CreateSessionServiceParams struct {
	Name        string
	SessionType SessionType
	SessionYear int
	StartsOn    time.Time
	EndsOn      time.Time
	Status      SessionStatus
	IsActive    bool
}

// UpdateSessionServiceParams is a partial update: nil leaves a field unchanged.
type UpdateSessionServiceParams struct {
	Name        *string
	SessionType *SessionType
	SessionYear *int
	StartsOn    *time.Time
	EndsOn      *time.Time
	Status      *SessionStatus
	IsActive    *bool
}

// BulkDeleteSessionsResult is the outcome of a best-effort bulk delete: every
// requested session is in exactly one of DeletedIDs and Failures.
type BulkDeleteSessionsResult struct {
	DeletedIDs []string
	Failures   []BulkDeleteSessionFailure
}

// BulkDeleteSessionFailure is one session a bulk delete could not delete, and why.
type BulkDeleteSessionFailure struct {
	SessionID string
	Err       error
}
