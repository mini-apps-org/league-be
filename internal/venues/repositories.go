package venues

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler/repo"
)

const venueColumns = "id, league_id, name, address, matches_per_night, created_at, updated_at"

type Repository interface {
	ListVenues(ctx context.Context, params ListVenuesServiceParams) ([]Venue, error)
	UpdateVenueByID(ctx context.Context, id string, params UpdateVenueServiceParams) (*Venue, error)
}

type repository struct {
	pgPool *pgxpool.Pool
	logger *slog.Logger
}

func NewRepo(pool *pgxpool.Pool, logger *slog.Logger) Repository {
	return &repository{pgPool: pool, logger: logger.With(slog.String("component", "venues.repository"))}
}

// conn is the transaction carried by ctx, if a service opened one, else the pool.
func (r *repository) conn(ctx context.Context) db.Querier {
	return db.ConnFromContext(ctx, r.pgPool)
}

func (r *repository) ListVenues(ctx context.Context, params ListVenuesServiceParams) ([]Venue, error) {
	var (
		filter = "TRUE"
		args   []any
	)
	if after := params.Page.After; after != nil {
		args = append(args, after.LastValue, after.LastID)
		filter = "(name, id) > ($1::text, $2::uuid)"
	}
	// Limit+1 is a lookahead: its presence tells the service a next page exists.
	args = append(args, params.Page.Limit+1)

	query := fmt.Sprintf("SELECT %s FROM venues WHERE %s ORDER BY name, id LIMIT $%d",
		venueColumns, filter, len(args))

	venues, err := repo.QueryAll[Venue](ctx, r.conn(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("venues: list venues: %w", err)
	}
	return venues, nil
}

func (r *repository) UpdateVenueByID(ctx context.Context, id string, params UpdateVenueServiceParams) (*Venue, error) {
	const query = `
UPDATE venues SET
    matches_per_night = $2,
    updated_at        = now()
WHERE id = $1
RETURNING ` + venueColumns
	args := []any{
		id,
		params.MatchesPerNight.Value,
	}

	venue, err := repo.QueryOne[Venue](ctx, r.conn(ctx), query, args...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrVenueNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("venues: update venue %s: %w", id, err)
	}
	return venue, nil
}
