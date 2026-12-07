package players

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

// TODO vincent: Will refactor later
const playerColumns = `id, user_id, member_id, full_name, skill_level, is_paid, status, created_at, updated_at`

// currentSessionDivisionIDs selects the divisions of each league's current session: the
// active one, or the latest by starts_on while none is active, so players keep their teams
// between sessions. It is what "this session" means for teams, free agents, nights and stats.
const currentSessionDivisionIDs = `
SELECT d.id FROM divisions d
WHERE NOT d.is_deleted
  AND d.session_id IN (
    SELECT DISTINCT ON (s.league_id) s.id
    FROM league_sessions s
    WHERE NOT s.is_deleted
    ORDER BY s.league_id, s.is_active DESC, s.starts_on DESC, s.created_at DESC
)`

type Repository interface {
	CreatePlayer(ctx context.Context, params CreatePlayerServiceParams) (*Player, error)
	GetPlayerByID(ctx context.Context, id string) (*Player, error)
	GetPlayerByIDForUpdate(ctx context.Context, id string) (*Player, error)
	ListPlayers(ctx context.Context, params ListPlayersServiceParams) ([]Player, error)
	CountPlayers(ctx context.Context, params ListPlayersServiceParams) (int64, error)
	UpdatePlayerByID(ctx context.Context, id string, params UpdatePlayerServiceParams) (*Player, error)
	CreateSkillLevelHistory(ctx context.Context, params CreateSkillLevelHistoryParams) error
	SoftDeletePlayerByID(ctx context.Context, id, changedBy string) error
	PermanentDeletePlayerByID(ctx context.Context, id string) error

	ListActiveTeamsByPlayerIDs(ctx context.Context, playerIDs []string) ([]PlayerTeam, error)
	GetPlayerSeasonStats(ctx context.Context, id string) (*PlayerSeasonStats, error)
	ListPlayerPastTeams(ctx context.Context, id string, page model.CursorParams) ([]PlayerPastTeam, error)
	GetPlayersSummary(ctx context.Context) (*PlayersSummary, error)
}

type repository struct {
	pgPool *pgxpool.Pool
	logger *slog.Logger
}

func NewRepo(pool *pgxpool.Pool, logger *slog.Logger) Repository {
	return &repository{pgPool: pool, logger: logger.With(slog.String("component", "players.repository"))}
}

// conn is the transaction carried by ctx, if a service opened one, else the pool.
func (r *repository) conn(ctx context.Context) db.Querier {
	return db.ConnFromContext(ctx, r.pgPool)
}
