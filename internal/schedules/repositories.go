package schedules

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
)

// schedulingDivisionColumns is read FROM schedulingDivisionTables.
const schedulingDivisionColumns = `divisions.id, divisions.session_id, divisions.name, divisions.format,
	divisions.play_day, to_char(divisions.start_time, 'HH24:MI') AS start_time,
	league_sessions.starts_on AS session_starts_on, league_sessions.ends_on AS session_ends_on,
	leagues.timezone`

// schedulingDivisionTables needs NOT divisions.is_deleted in the query's WHERE.
const schedulingDivisionTables = `divisions
	JOIN league_sessions ON league_sessions.id = divisions.session_id AND NOT league_sessions.is_deleted
	JOIN leagues ON leagues.id = league_sessions.league_id`

// scheduleMatchColumns is read FROM scheduleMatchTables.
const scheduleMatchColumns = `team_matches.id, team_matches.week_no, team_matches.status,
	team_matches.scheduled_at, team_matches.original_scheduled_at,
	team_matches.home_team_id, home_team.team_code AS home_team_code, home_team.name AS home_team_name,
	team_matches.away_team_id, away_team.team_code AS away_team_code, away_team.name AS away_team_name,
	team_matches.venue_id, venues.name AS venue_name, venues.address AS venue_address,
	team_matches.home_points, team_matches.away_points`

// scheduleMatchTables keeps byes (no away team) and drafts: a query that serves players filters
// drafts out itself. A soft-deleted team keeps its matches, so its name is still shown.
const scheduleMatchTables = `team_matches
	JOIN teams home_team ON home_team.id = team_matches.home_team_id
	LEFT JOIN teams away_team ON away_team.id = team_matches.away_team_id
	LEFT JOIN venues ON venues.id = team_matches.venue_id`

type Repository interface {
	GetSchedulingDivisionByID(ctx context.Context, divisionID string) (*SchedulingDivision, error)
	ListSchedulingDivisionsBySessionID(ctx context.Context, sessionID string) ([]SchedulingDivision, error)
	LockDivisionByID(ctx context.Context, divisionID string) error
	ListActiveTeamsByDivisionID(ctx context.Context, divisionID string) ([]ScheduleTeam, error)

	GetScheduleByDivisionID(ctx context.Context, divisionID string) (*DivisionSchedule, error)
	ListScheduleWeeksByDivisionID(ctx context.Context, divisionID string) ([]ScheduleWeek, error)
	ListScheduleMatchesByDivisionID(ctx context.Context, divisionID string) ([]ScheduleMatch, error)
	ListVenueOverloadsByDivisionID(ctx context.Context, divisionID string) ([]VenueLoad, error)
	UpsertDraftSchedule(ctx context.Context, schedule DivisionSchedule) error
	CreateScheduleWeeks(ctx context.Context, divisionID string, weeks []ScheduleWeek) error
	CreateScheduleMatches(ctx context.Context, divisionID string, matches []ScheduleMatch) ([]string, error)
	DeleteDraftRows(ctx context.Context, divisionID string) error
	DeleteSchedule(ctx context.Context, divisionID string) error
	PublishSchedule(ctx context.Context, divisionID, userID string) error
	CreateScheduleChange(ctx context.Context, change scheduleChange) error

	LockMatchesByDivisionID(ctx context.Context, divisionID string) error
	ListSeasonTeamsByDivisionID(ctx context.Context, divisionID string) ([]SeasonTeam, error)
	ListScheduleVenuesByIDs(ctx context.Context, venueIDs []string) ([]ScheduleVenue, error)
	ListOtherVenueNights(ctx context.Context, divisionID string, venueIDs []string) ([]VenueNight, error)
	ListClashingPlayers(ctx context.Context, teamIDs []string, playDate time.Time) ([]ClashingPlayer, error)
	ListScheduleChangesByDivisionID(ctx context.Context, params ListScheduleChangesServiceParams) ([]ScheduleChange, error)
	UpdateScheduleByDivisionID(ctx context.Context, schedule DivisionSchedule) error
	UpdateScheduleMatches(ctx context.Context, divisionID string, matches []ScheduleMatch) error
	DeleteScheduleMatchesByIDs(ctx context.Context, divisionID string, matchIDs []string) error
	DeleteScheduleWeeksAfter(ctx context.Context, divisionID string, playDate time.Time) error
	UpdateTeamStatus(ctx context.Context, divisionID, teamID string, status TeamStatus) error
	UpdateTeamVenue(ctx context.Context, divisionID, teamID, venueID string) error

	LockSessionByID(ctx context.Context, sessionID string) (*SessionPeriod, error)
	GetSessionPeriodByID(ctx context.Context, sessionID string) (*SessionPeriod, error)
	ListSessionNoPlayDates(ctx context.Context, sessionID string) ([]SessionNoPlayDate, error)
	ReplaceSessionNoPlayDates(ctx context.Context, sessionID, userID string, dates []SessionNoPlayDate) error
	ListAffectedDivisions(ctx context.Context, sessionID string, changedDates []time.Time) ([]AffectedDivision, error)
	ListDivisionNoPlayDates(ctx context.Context, divisionID string) ([]DivisionNoPlayDate, error)
	ReplaceDivisionNoPlayDates(ctx context.Context, divisionID, userID string, dates []DivisionNoPlayDate) error

	GetActiveSession(ctx context.Context) (*ActiveSession, error)
	ListPlayerTeamsByUserID(ctx context.Context, sessionID, userID string) ([]PlayerTeam, error)
	GetNextMatchByTeamIDs(ctx context.Context, teamIDs []string, today time.Time, timezone string) (*NextMatch, error)
	ListTeamWeeks(ctx context.Context, teamIDs []string, firstDate, lastDate time.Time) ([]TeamWeek, error)
}

// scheduleChange is a log line to write. TeamMatchID is nil when it isn't about one match;
// Before and After are JSON objects, nil for none; Reason is "" for none.
type scheduleChange struct {
	DivisionID         string
	TeamMatchID        *string
	Action             string
	Before             map[string]any
	After              map[string]any
	Reason             string
	OverriddenWarnings []string
	ChangedBy          string
}

// The other actions are the SeasonChangeKind values.
const (
	scheduleActionPublish     = "PUBLISH"
	scheduleActionMatchUpdate = "MATCH_UPDATE"
	scheduleActionMatchAdd    = "MATCH_ADD"
	scheduleActionMatchDelete = "MATCH_DELETE"
)

type repository struct {
	pgPool *pgxpool.Pool
	logger *slog.Logger
}

func NewRepo(pool *pgxpool.Pool, logger *slog.Logger) Repository {
	return &repository{pgPool: pool, logger: logger.With(slog.String("component", "schedules.repository"))}
}

// conn is the transaction carried by ctx, if a service opened one, else the pool.
func (r *repository) conn(ctx context.Context) db.Querier {
	return db.ConnFromContext(ctx, r.pgPool)
}
