package venues

import (
	"context"
	"log/slog"

	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

type Service interface {
	ListVenues(ctx context.Context, params ListVenuesServiceParams) (*model.CursorResponse[Venue], error)
}

type service struct {
	repo   Repository
	logger *slog.Logger
}

func NewService(repo Repository, logger *slog.Logger) Service {
	return &service{repo: repo, logger: logger.With(slog.String("component", "venues.service"))}
}

func (s *service) ListVenues(ctx context.Context, params ListVenuesServiceParams) (*model.CursorResponse[Venue], error) {
	if err := params.Page.Normalise(venueSort); err != nil {
		return nil, err
	}

	venues, err := s.repo.ListVenues(ctx, params)
	if err != nil {
		return nil, err
	}
	return model.NewCursorResponse(venues, params.Page.Limit, func(venue Venue) model.Cursor {
		return model.Cursor{Sort: venueSort.String(), LastValue: venue.Name, LastID: venue.ID}
	}), nil
}
