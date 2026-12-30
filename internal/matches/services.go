package matches

import (
	"context"
	"log/slog"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
)

// matchDeletePermissionCode marks a league operator (SUPER_ADMIN until a League Operator role
// exists): see isLeagueOperator.
var matchDeletePermissionCode = config.GetPermissionByFeatureAndAction(config.PermissionFeatureMatches, config.PermissionActionDelete)

// PermissionReader is the slice of permissions.Service the match rules need.
type PermissionReader interface {
	GetPermissionCodesByUserID(ctx context.Context, userID string) ([]string, error)
}

type Service interface {
	GetTeamMatchByID(ctx context.Context, userID, id string) (*TeamMatchDetail, error)
	UpdateTeamMatchFirstPutUp(ctx context.Context, userID, id string, side MatchSide) (*TeamMatchDetail, error)
	ListPutUpCandidates(ctx context.Context, userID, teamMatchID, teamID string) (*PutUpCandidates, error)
	UpdateTeamMatchPutUpLock(ctx context.Context, userID, id string) (*TeamMatchDetail, error)
	DeleteTeamMatchPutUpLock(ctx context.Context, userID, id string) (*TeamMatchDetail, error)
	PutUpPlayerMatch(ctx context.Context, userID, teamMatchID string, params PutUpPlayerMatchServiceParams) (*PlayerMatch, error)
	SubmitPlayerMatchResult(ctx context.Context, userID, teamMatchID string, matchOrder, scorekeeperVersion int, result PlayerMatchResult) (*PlayerMatch, error)

	ListScorekeepers(ctx context.Context, userID, teamMatchID string) (*ScorekeeperList, error)
	ClaimScorekeeper(ctx context.Context, userID, teamMatchID string, matchOrder int) (*Scorekeeper, error)
	CreateTakeoverRequest(ctx context.Context, userID, teamMatchID string, matchOrder int) (*TakeoverRequest, error)
	GetTakeoverRequest(ctx context.Context, userID, teamMatchID, requestID string) (*TakeoverRequest, error)
	UpdateTakeoverRequest(ctx context.Context, userID, teamMatchID string, params UpdateTakeoverRequestServiceParams) (*TakeoverRequest, error)

	GetSubmissionPlayerMatch(ctx context.Context, userID, teamMatchID string, matchOrder int) (*SubmissionPlayerMatch, error)
	ResetPlayerMatch(ctx context.Context, userID, teamMatchID string, matchOrder int) (*TeamMatchDetail, error)
	ForfeitPlayerMatch(ctx context.Context, userID, teamMatchID string, params ForfeitPlayerMatchServiceParams) (*PlayerMatch, error)
	UpsertReplayRequest(ctx context.Context, userID, teamMatchID string, params UpsertReplayRequestServiceParams) (*TeamMatchDetail, error)

	SubmitTeamMatchSubmission(ctx context.Context, userID, teamMatchID string) (*TeamMatchScorecards, error)
	GetTeamMatchScorecards(ctx context.Context, userID, teamMatchID string) (*TeamMatchScorecards, error)
	PublishTeamMatch(ctx context.Context, userID, teamMatchID string, chosen []ChosenSubmission) (*TeamMatchDetail, error)
}

type service struct {
	repo             Repository
	permissionReader PermissionReader
	transactor       db.Transactor
	logger           *slog.Logger
}

// TODO vincent: Will refactor this file later
func NewService(repo Repository, permissionReader PermissionReader, transactor db.Transactor, logger *slog.Logger) Service {
	return &service{
		repo:             repo,
		permissionReader: permissionReader,
		transactor:       transactor,
		logger:           logger.With(slog.String("component", "matches.service")),
	}
}

// isLeagueOperator is whether the account may act for either team without being on a roster:
// it holds matchDeletePermissionCode. Only SUPER_ADMIN holds it until a League Operator role
// exists.
func (s *service) isLeagueOperator(ctx context.Context, userID string) (bool, error) {
	permissionCodes, err := s.permissionReader.GetPermissionCodesByUserID(ctx, userID)
	if err != nil {
		return false, err
	}
	return slices.Contains(permissionCodes, matchDeletePermissionCode), nil
}
