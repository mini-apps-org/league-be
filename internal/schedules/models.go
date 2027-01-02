package schedules

import "time"

const startTimeLayout = "15:04"

type ScheduleStatus string

const (
	ScheduleStatusDraft     ScheduleStatus = "DRAFT"
	ScheduleStatusPublished ScheduleStatus = "PUBLISHED"
)

type WeekKind string

const (
	WeekKindRegular WeekKind = "REGULAR"
	WeekKindNoPlay  WeekKind = "NO_PLAY"
)

// MatchStatus is team_matches.status. internal/matches owns the statuses from IN_PROGRESS on.
type MatchStatus string

const (
	MatchStatusDraft     MatchStatus = "DRAFT"
	MatchStatusScheduled MatchStatus = "SCHEDULED"
	MatchStatusBye       MatchStatus = "BYE"
	MatchStatusPublished MatchStatus = "PUBLISHED"
)

type IssueSeverity string

// In sort order: blocking first.
const (
	IssueSeverityBlocking IssueSeverity = "BLOCKING"
	IssueSeverityWarning  IssueSeverity = "WARNING"
)

type IssueCode string

const (
	IssueTeamTwice         IssueCode = "TEAM_TWICE"
	IssueTeamClash         IssueCode = "TEAM_CLASH"
	IssueTeamMissing       IssueCode = "TEAM_MISSING"
	IssueTwoByes           IssueCode = "TWO_BYES"
	IssueVenueMissing      IssueCode = "VENUE_MISSING"
	IssueOutsideSession    IssueCode = "OUTSIDE_SESSION"
	IssueSettingsChanged   IssueCode = "SETTINGS_CHANGED"
	IssueNoPlayChanged     IssueCode = "NO_PLAY_CHANGED"
	IssueVenueOverCapacity IssueCode = "VENUE_OVER_CAPACITY"
	IssueLongRun           IssueCode = "LONG_RUN"
	IssueHomeAwayUneven    IssueCode = "HOME_AWAY_UNEVEN"
)

func (c IssueCode) severity() IssueSeverity {
	switch c {
	case IssueVenueOverCapacity, IssueLongRun, IssueHomeAwayUneven:
		return IssueSeverityWarning
	default:
		return IssueSeverityBlocking
	}
}

// ScheduleIssue points at what is wrong; the fields that don't apply to its code are nil.
type ScheduleIssue struct {
	Code     IssueCode
	Severity IssueSeverity
	WeekNo   *int
	TeamIDs  []string
	MatchID  *string
	VenueID  *string
	PlayDate *time.Time
}

type MoveCheckCode string

const (
	MoveTeamClash         MoveCheckCode = "TEAM_CLASH"
	MoveDateInPast        MoveCheckCode = "DATE_IN_PAST"
	MoveOutsideSession    MoveCheckCode = "OUTSIDE_SESSION"
	MoveMakeupWindow      MoveCheckCode = "MAKEUP_WINDOW"
	MoveMakeupLastWeeks   MoveCheckCode = "MAKEUP_LAST_WEEKS"
	MoveMakeupNotice      MoveCheckCode = "MAKEUP_NOTICE"
	MoveCaptainsNotAgreed MoveCheckCode = "CAPTAINS_NOT_AGREED"
	MovePlayerClash       MoveCheckCode = "PLAYER_CLASH"
	MoveVenueOverCapacity MoveCheckCode = "VENUE_OVER_CAPACITY"
)

// SchedulingDivision is a division with what its schedule depends on.
type SchedulingDivision struct {
	ID              string    `db:"id"`
	SessionID       string    `db:"session_id"`
	Name            string    `db:"name"`
	Format          string    `db:"format"`
	PlayDay         *int16    `db:"play_day"`
	StartTime       *string   `db:"start_time"` // "HH:MM"
	SessionStartsOn time.Time `db:"session_starts_on"`
	SessionEndsOn   time.Time `db:"session_ends_on"`
	Timezone        string    `db:"timezone"`
}

type DivisionSchedule struct {
	DivisionID    string         `db:"division_id"`
	Status        ScheduleStatus `db:"status"`
	FirstPlayDate time.Time      `db:"first_play_date"`
	NightCount    int16          `db:"night_count"`
	PlayDay       int16          `db:"play_day"`
	StartTime     string         `db:"start_time"` // "HH:MM"
	// Each team's venue when generated, by team id. Nil: not recorded.
	TeamVenueIDs map[string]*string `db:"team_venue_ids"`
	Seed         int64              `db:"seed"`
	Version      int32              `db:"version"`
	PublishedAt  *time.Time         `db:"published_at"`
}

type ScheduleWeek struct {
	Kind     WeekKind  `db:"kind"`
	WeekNo   *int16    `db:"week_no"` // nil for a no-play night
	PlayDate time.Time `db:"play_date"`
	Reason   *string   `db:"reason"`
}

// ScheduleMatch is a match, or a bye for its home team when it has no away team.
type ScheduleMatch struct {
	ID                  string      `db:"id"`
	WeekNo              int16       `db:"week_no"`
	Status              MatchStatus `db:"status"`
	ScheduledAt         time.Time   `db:"scheduled_at"`
	OriginalScheduledAt *time.Time  `db:"original_scheduled_at"`
	HomeTeamID          string      `db:"home_team_id"`
	HomeTeamCode        string      `db:"home_team_code"`
	HomeTeamName        string      `db:"home_team_name"`
	AwayTeamID          *string     `db:"away_team_id"`
	AwayTeamCode        *string     `db:"away_team_code"`
	AwayTeamName        *string     `db:"away_team_name"`
	VenueID             *string     `db:"venue_id"`
	VenueName           *string     `db:"venue_name"`
	VenueAddress        *string     `db:"venue_address"`
	HomePoints          int16       `db:"home_points"`
	AwayPoints          int16       `db:"away_points"`
}

func (m ScheduleMatch) isBye() bool { return m.AwayTeamID == nil }

// isLocked is whether the night has started, so the match can no longer change.
func (m ScheduleMatch) isLocked() bool {
	return m.Status != MatchStatusDraft && m.Status != MatchStatusScheduled && m.Status != MatchStatusBye
}

// isMakeup is whether the match was moved to another date after it was published.
func (m ScheduleMatch) isMakeup(location *time.Location) bool {
	return m.OriginalScheduledAt != nil &&
		!localDate(*m.OriginalScheduledAt, location).Equal(localDate(m.ScheduledAt, location))
}

// teamIDs is the home team, then the away team unless it is a bye.
func (m ScheduleMatch) teamIDs() []string {
	if m.isBye() {
		return []string{m.HomeTeamID}
	}
	return []string{m.HomeTeamID, *m.AwayTeamID}
}

func (m *ScheduleMatch) setHomeTeam(team SeasonTeam) {
	m.HomeTeamID, m.HomeTeamCode, m.HomeTeamName = team.ID, team.Code, team.Name
}

func (m *ScheduleMatch) setAwayTeam(team SeasonTeam) {
	m.AwayTeamID, m.AwayTeamCode, m.AwayTeamName = &team.ID, &team.Code, &team.Name
}

// setVenue takes nil for no venue.
func (m *ScheduleMatch) setVenue(venue *ScheduleVenue) {
	if venue == nil {
		m.VenueID, m.VenueName, m.VenueAddress = nil, nil, nil
		return
	}
	m.VenueID, m.VenueName, m.VenueAddress = &venue.ID, &venue.Name, venue.Address
}

// setBye leaves teamID's side as the week's bye, on the week's own night.
func (m *ScheduleMatch) setBye(teamID string, night time.Time) {
	if m.AwayTeamID != nil && *m.AwayTeamID == teamID {
		m.HomeTeamID, m.HomeTeamCode, m.HomeTeamName = *m.AwayTeamID, *m.AwayTeamCode, *m.AwayTeamName
	}
	m.AwayTeamID, m.AwayTeamCode, m.AwayTeamName = nil, nil, nil
	m.setVenue(nil)
	m.Status, m.ScheduledAt, m.OriginalScheduledAt = MatchStatusBye, night, nil
}

// ScheduleTeam is an active team that a schedule is generated for.
type ScheduleTeam struct {
	ID                   string  `db:"id"`
	VenueID              *string `db:"venue_id"`
	VenueMatchesPerNight *int16  `db:"venue_matches_per_night"`
}

// VenueLoad is a venue with a limit, on a night this division plays there: MatchCount covers
// every division, drafts included.
type VenueLoad struct {
	VenueID         string    `db:"venue_id"`
	PlayDate        time.Time `db:"play_date"`
	WeekNo          int16     `db:"week_no"` // this division's first week with a match there that night
	MatchCount      int64     `db:"match_count"`
	MatchesPerNight int16     `db:"matches_per_night"`
}

// GenerateScheduleServiceParams builds a draft. Version is nil for the first one.
type GenerateScheduleServiceParams struct {
	Version       *int32
	FirstPlayDate string // "YYYY-MM-DD"
	NightCount    int
	Seed          int64
}

// ScheduleDetail is a division's schedule as the admin sees it; Schedule is nil when there is none.
type ScheduleDetail struct {
	Division  SchedulingDivision
	Schedule  *DivisionSchedule
	Weeks     []ScheduleWeek
	Matches   []ScheduleMatch
	Issues    []ScheduleIssue
	TeamCount int // active teams
	Location  *time.Location
}

type NoPlaySource string

const (
	NoPlaySourceSession  NoPlaySource = "SESSION"
	NoPlaySourceDivision NoPlaySource = "DIVISION"
)

type SessionNoPlayDate struct {
	PlayDate time.Time `db:"play_date"`
	Reason   string    `db:"reason"`
}

// DivisionNoPlayDate is one line of a division's merged list. A date that is on the session's
// list too has source SESSION.
type DivisionNoPlayDate struct {
	PlayDate      time.Time    `db:"play_date"`
	Reason        *string      `db:"reason"`
	Source        NoPlaySource `db:"source"`
	IsPlayAllowed bool         `db:"is_play_allowed"` // the division plays although the session is closed
}

// NoPlayDateServiceParams is one entry of a list to store; IsPlayAllowed is for divisions only.
type NoPlayDateServiceParams struct {
	PlayDate      string // "YYYY-MM-DD"
	Reason        string
	IsPlayAllowed bool
}

// AffectedDivision is a division whose nights a change to the session's list touches.
type AffectedDivision struct {
	ID            string      `db:"id"`
	Name          string      `db:"name"`
	ScheduleState string      `db:"schedule_state"`
	PlayDates     []time.Time `db:"play_dates"`
}

type SessionNoPlayDatesResult struct {
	Dates             []SessionNoPlayDate
	AffectedDivisions []AffectedDivision
}

type SessionPeriod struct {
	StartsOn time.Time `db:"starts_on"`
	EndsOn   time.Time `db:"ends_on"`
}

// ActiveSession is the league's running session, with the league's time zone.
type ActiveSession struct {
	ID       string `db:"id"`
	Name     string `db:"name"`
	Timezone string `db:"timezone"`
}

type PlayerTeam struct {
	ID                  string `db:"id"`
	Code                string `db:"code"`
	Name                string `db:"name"`
	DivisionID          string `db:"division_id"`
	DivisionName        string `db:"division_name"`
	IsSchedulePublished bool   `db:"is_schedule_published"`
}

// NextMatch is a match with the side the caller plays on.
type NextMatch struct {
	ScheduleMatch
	DivisionID   string `db:"division_id"`
	PlayerTeamID string `db:"player_team_id"`
}

// TeamWeekKind is what a team does on its league night of this week.
type TeamWeekKind string

type TeamWeek struct {
	TeamID   string       `db:"team_id"`
	Kind     TeamWeekKind `db:"kind"` // MATCH, BYE or NO_PLAY
	WeekNo   *int16       `db:"week_no"`
	PlayDate time.Time    `db:"play_date"`
	Reason   *string      `db:"reason"`
}

// PlayerSchedule is what the schedule page opens with; Session is nil when none is active.
type PlayerSchedule struct {
	Session   *ActiveSession
	Teams     []PlayerTeam
	NextMatch *NextMatch
	ThisWeek  []TeamWeek
	Location  *time.Location
}

// DivisionSeason is a division's published season; IsPublished false leaves the lists empty.
type DivisionSeason struct {
	DivisionID    string
	IsPublished   bool
	Location      *time.Location
	CurrentWeekNo *int
	Weeks         []ScheduleWeek
	Matches       []ScheduleMatch
}
