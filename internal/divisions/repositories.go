package divisions

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
)

// divisionColumns is read FROM divisionTables. start_time is served as "HH:MM"; team_count
// counts the division's teams that are not deleted.
const divisionColumns = `divisions.id, divisions.session_id, league_sessions.name AS session_name,
	divisions.name, divisions.format, divisions.skill_level_cap,
	divisions.roster_min_players, divisions.roster_max_players,
	divisions.play_day, to_char(divisions.start_time, 'HH24:MI') AS start_time,
	divisions.max_teams, divisions.status, divisions.bye_points,
	(SELECT count(*) FROM teams WHERE teams.division_id = divisions.id AND NOT teams.is_deleted) AS team_count,
	divisions.created_at, divisions.updated_at`

// divisionSessionJoin hides the divisions of a soft-deleted session, as every read of the
// session itself does. A write's CTE reads its row back through it, aliased as divisions.
// A soft-deleted division is hidden by each query's own NOT divisions.is_deleted.
const divisionSessionJoin = `JOIN league_sessions ON league_sessions.id = divisions.session_id AND NOT league_sessions.is_deleted`

const divisionTables = `divisions ` + divisionSessionJoin

type Repository interface {
	ListDivisions(ctx context.Context, params ListDivisionsServiceParams) ([]Division, error)
	GetDivisionByID(ctx context.Context, id string) (*Division, error)
	LockDivisionByID(ctx context.Context, id string) error
	HasMatchesByID(ctx context.Context, id string) (bool, error)
	HasPublishedScheduleByID(ctx context.Context, id string) (bool, error)
	HasClashPlayersByPlayDay(ctx context.Context, id string, playDay int16) (bool, error)
	CreateDivision(ctx context.Context, params CreateDivisionServiceParams) (*Division, error)
	UpdateDivisionByID(ctx context.Context, id string, params UpdateDivisionServiceParams) (*Division, error)
	BulkSoftDeleteDivisions(ctx context.Context, ids []string) (*BulkDeleteDivisionsResult, error)
	BulkPermanentDeleteDivisions(ctx context.Context, ids []string) (*BulkDeleteDivisionsResult, error)
}

type repository struct {
	pgPool *pgxpool.Pool
	logger *slog.Logger
}

func NewRepo(pool *pgxpool.Pool, logger *slog.Logger) Repository {
	return &repository{pgPool: pool, logger: logger.With(slog.String("component", "divisions.repository"))}
}

// conn is the transaction carried by ctx, if a service opened one, else the pool.
func (r *repository) conn(ctx context.Context) db.Querier {
	return db.ConnFromContext(ctx, r.pgPool)
}
