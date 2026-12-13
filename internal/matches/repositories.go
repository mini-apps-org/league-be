package matches

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
)

// teamMatchColumns is read FROM teamMatchTables.
const teamMatchColumns = `team_matches.id, team_matches.division_id, team_matches.week_no,
	team_matches.home_team_id, home_team.name AS home_team_name,
	team_matches.away_team_id, away_team.name AS away_team_name,
	team_matches.venue_id, team_matches.scheduled_at, team_matches.status,
	team_matches.first_put_up_side, team_matches.first_put_up_set_by, team_matches.first_put_up_set_at,
	team_matches.created_at, team_matches.updated_at`

// teamMatchTables hides the team matches of a soft-deleted division, as every read of the
// division itself does. A soft-deleted team keeps its fixtures, so its name is still shown.
const teamMatchTables = `team_matches
	JOIN divisions ON divisions.id = team_matches.division_id AND NOT divisions.is_deleted
	JOIN teams home_team ON home_team.id = team_matches.home_team_id
	JOIN teams away_team ON away_team.id = team_matches.away_team_id`

type Repository interface {
	GetTeamMatchByID(ctx context.Context, id string) (*TeamMatch, error)
	HasRosterUserByTeamMatchID(ctx context.Context, teamMatchID, userID string) (bool, error)
	UpdateTeamMatchFirstPutUp(ctx context.Context, id string, params UpdateTeamMatchFirstPutUpServiceParams) error
}

type repository struct {
	pgPool *pgxpool.Pool
	logger *slog.Logger
}

func NewRepo(pool *pgxpool.Pool, logger *slog.Logger) Repository {
	return &repository{pgPool: pool, logger: logger.With(slog.String("component", "matches.repository"))}
}

// conn is the transaction carried by ctx, if a service opened one, else the pool.
func (r *repository) conn(ctx context.Context) db.Querier {
	return db.ConnFromContext(ctx, r.pgPool)
}
