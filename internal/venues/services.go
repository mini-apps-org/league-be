package venues

import (
	"context"
	"log/slog"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

type Service interface {
	ListVenues(ctx context.Context, params ListVenuesServiceParams) (*model.CursorResponse[Venue], error)
	UpdateVenueByID(ctx context.Context, id string, params UpdateVenueServiceParams) (*Venue, error)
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

// UpdateVenueByID sets how many matches a night the venue takes. The limit only warns: no schedule
// changes.
func (s *service) UpdateVenueByID(ctx context.Context, id string, params UpdateVenueServiceParams) (*Venue, error) {
	if !params.MatchesPerNight.Set {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "supply matches_per_night", nil)
	}
	if limit := params.MatchesPerNight.Value; limit != nil && *limit < 1 {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "matches_per_night must be at least 1, or null for no limit", nil)
	}

	venue, err := s.repo.UpdateVenueByID(ctx, id, params)
	return venue, handler.MapFeatureError(err, venueErrorMappings)
}
