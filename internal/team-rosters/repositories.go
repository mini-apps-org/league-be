package roster

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
)

type Repository interface {
	ListRosterPlayersByTeamID(ctx context.Context, params ListRosterPlayersServiceParams) ([]RosterPlayer, error)
	CountRosterPlayersByTeamID(ctx context.Context, params ListRosterPlayersServiceParams) (int64, error)
	GetRosterPlayer(ctx context.Context, params RosterEntryServiceParams) (*RosterPlayer, error)
	GetPlayerIDByUserID(ctx context.Context, userID string) (string, error)
	IsPaidPlayer(ctx context.Context, playerID string) (bool, error)
	AddRosterPlayer(ctx context.Context, params RosterEntryServiceParams) error
	RemoveRosterPlayer(ctx context.Context, params RosterEntryServiceParams) error
	TransferRosterPlayer(ctx context.Context, params TransferRosterPlayerServiceParams) error

	ListRosterEventsByTeamID(ctx context.Context, params ListRosterEventsServiceParams) ([]RosterEvent, error)
	CreateRosterEvent(ctx context.Context, params CreateRosterEventServiceParams) error

	LockRosterRules(ctx context.Context, divisionID, teamID string) (*RosterRules, error)
	GetRosterSummaryByTeamID(ctx context.Context, divisionID, teamID string) (*RosterSummary, error)
	GetRosterConfirmationByTeamID(ctx context.Context, divisionID, teamID string) (*RosterConfirmation, error)
}

type repository struct {
	pgPool *pgxpool.Pool
	logger *slog.Logger
}

func NewRepo(pool *pgxpool.Pool, logger *slog.Logger) Repository {
	return &repository{pgPool: pool, logger: logger.With(slog.String("component", "roster.repository"))}
}

// conn is the transaction carried by ctx, if a service opened one, else the pool.
func (r *repository) conn(ctx context.Context) db.Querier {
	return db.ConnFromContext(ctx, r.pgPool)
}
