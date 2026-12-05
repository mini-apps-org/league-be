package divisions

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
)

const divisionColumns = "id, session_id, name, format, skill_level_cap, created_at, updated_at"

type Repository interface {
	ListDivisions(ctx context.Context, params ListDivisionsServiceParams) ([]Division, error)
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
