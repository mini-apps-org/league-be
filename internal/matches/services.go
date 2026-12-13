package matches

import (
	"context"
	"log/slog"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// matchDeletePermissionCode is held only by admins (SUPER_ADMIN until a League Operator role
// exists). It lets them save a night's first put-up without being on either roster.
var matchDeletePermissionCode = config.GetPermissionByFeatureAndAction(config.PermissionFeatureMatches, config.PermissionActionDelete)

// PermissionReader is the slice of permissions.Service the match rules need.
type PermissionReader interface {
	GetPermissionCodesByUserID(ctx context.Context, userID string) ([]string, error)
}

type Service interface {
	GetTeamMatchByID(ctx context.Context, id string) (*TeamMatch, error)
	UpdateTeamMatchFirstPutUp(ctx context.Context, userID, id string, side MatchSide) (*TeamMatch, error)
}

type service struct {
	repo             Repository
	permissionReader PermissionReader
	logger           *slog.Logger
}

func NewService(repo Repository, permissionReader PermissionReader, logger *slog.Logger) Service {
	return &service{
		repo:             repo,
		permissionReader: permissionReader,
		logger:           logger.With(slog.String("component", "matches.service")),
	}
}

func (s *service) GetTeamMatchByID(ctx context.Context, id string) (*TeamMatch, error) {
	teamMatch, err := s.repo.GetTeamMatchByID(ctx, id)
	return teamMatch, handler.MapFeatureError(err, matchErrorMappings)
}

// UpdateTeamMatchFirstPutUp saves who puts up first in Match 1, chosen by the coin flip on
// the phone. Only a player of either team, or an admin, may save it, and only once.
func (s *service) UpdateTeamMatchFirstPutUp(ctx context.Context, userID, id string, side MatchSide) (*TeamMatch, error) {
	if !slices.Contains(matchSides, side) {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed,
			"first_put_up_side must be one of "+common.JoinStrings(matchSides, ", "), nil)
	}

	if _, err := s.repo.GetTeamMatchByID(ctx, id); err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	if err := s.authorizeTeamMatchPlayer(ctx, userID, id); err != nil {
		return nil, err
	}

	err := s.repo.UpdateTeamMatchFirstPutUp(ctx, id, UpdateTeamMatchFirstPutUpServiceParams{
		FirstPutUpSide:  side,
		FirstPutUpSetBy: userID,
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	teamMatch, err := s.repo.GetTeamMatchByID(ctx, id)
	return teamMatch, handler.MapFeatureError(err, matchErrorMappings)
}

// authorizeTeamMatchPlayer allows an admin, or a user whose player is on the active roster of
// either team of the team match.
func (s *service) authorizeTeamMatchPlayer(ctx context.Context, userID, teamMatchID string) error {
	permissionCodes, err := s.permissionReader.GetPermissionCodesByUserID(ctx, userID)
	if err != nil {
		return err
	}
	if slices.Contains(permissionCodes, matchDeletePermissionCode) {
		return nil
	}

	isOnRoster, err := s.repo.HasRosterUserByTeamMatchID(ctx, teamMatchID, userID)
	if err != nil {
		return err
	}
	if !isOnRoster {
		return handler.ErrorWithMessage(handler.CodePermissionDenied,
			"only a player of either team or a league operator can save the first put-up", nil)
	}
	return nil
}
