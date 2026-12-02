package divisions

import (
	"context"
	"log/slog"

	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

type Service interface {
	ListDivisions(ctx context.Context, params ListDivisionsServiceParams) (*model.CursorResponse[Division], error)
}

type service struct {
	repo   Repository
	logger *slog.Logger
}

func NewService(repo Repository, logger *slog.Logger) Service {
	return &service{repo: repo, logger: logger.With(slog.String("component", "divisions.service"))}
}

func (s *service) ListDivisions(ctx context.Context, params ListDivisionsServiceParams) (*model.CursorResponse[Division], error) {
	if err := params.Page.Normalise(divisionSort); err != nil {
		return nil, err
	}

	divisions, err := s.repo.ListDivisions(ctx, params)
	if err != nil {
		return nil, err
	}
	return model.NewCursorResponse(divisions, params.Page.Limit, func(division Division) model.Cursor {
		return model.Cursor{Sort: divisionSort.String(), LastValue: division.Name, LastID: division.ID}
	}), nil
}
