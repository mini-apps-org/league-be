package matches

import (
	"context"
	"fmt"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

func checkMatchOrder(matchOrder int) error {
	if matchOrder < 1 || matchOrder > playerMatchesPerTeamMatch {
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("match_order must be between 1 and %d", playerMatchesPerTeamMatch), nil)
	}
	return nil
}

// GetSubmissionPlayerMatch is the caller's team's sent version of Match matchOrder, with its
// lag winner and racks, so the scorekeeper can correct it from where it was sent.
func (s *service) GetSubmissionPlayerMatch(ctx context.Context, userID, teamMatchID string, matchOrder int) (*SubmissionPlayerMatch, error) {
	if err := checkMatchOrder(matchOrder); err != nil {
		return nil, err
	}

	teamMatch, err := s.repo.GetTeamMatchByID(ctx, teamMatchID)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	teamID, err := s.getSubmissionTeamID(ctx, userID, *teamMatch)
	if err != nil {
		return nil, err
	}

	submission, err := s.repo.GetSubmissionPlayerMatch(ctx, teamMatchID, teamID, matchOrder)
	return submission, handler.MapFeatureError(err, matchErrorMappings)
}

// ResetPlayerMatch takes Match matchOrder back to put-up when the wrong player was put up:
// the player match, both teams' scorekeepers and its take-over requests go, so both players
// return to the pool. Only the caller's team's scorekeeper of the match may reset it (anyone on
// the team while nobody has claimed it), and only before either team has sent a result.
func (s *service) ResetPlayerMatch(ctx context.Context, userID, teamMatchID string, matchOrder int) (*TeamMatchDetail, error) {
	if err := checkMatchOrder(matchOrder); err != nil {
		return nil, err
	}

	teamMatch, err := s.repo.GetTeamMatchByID(ctx, teamMatchID)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	teamID, err := s.getSubmissionTeamID(ctx, userID, *teamMatch)
	if err != nil {
		return nil, err
	}

	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if _, err := s.repo.LockTeamMatchByID(txCtx, teamMatchID); err != nil {
			return err
		}
		playerMatch, err := s.repo.GetPlayerMatchByMatchOrder(txCtx, teamMatchID, matchOrder)
		if err != nil {
			return err
		}
		// TODO vincent: this logic haven't been decided yet
		// if playerMatch.isSubmittedByEitherTeam() {
		if playerMatch.isSubmittedByBothTeams() {
			return ErrPlayerMatchHasResult
		}

		scorekeepers, err := s.repo.ListScorekeepersByTeamID(txCtx, teamMatchID, teamID)
		if err != nil {
			return err
		}
		if !canResetPlayerMatch(scorekeepers, matchOrder, userID) {
			return ErrResetNotAllowed
		}

		return s.repo.ResetPlayerMatchByMatchOrder(txCtx, teamMatchID, matchOrder, teamID)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	return s.GetTeamMatchByID(ctx, userID, teamMatchID)
}

// canResetPlayerMatch is whether userID may reset Match matchOrder for their team: they score
// it, or nobody on the team has claimed it yet.
func canResetPlayerMatch(scorekeepers []Scorekeeper, matchOrder int, userID string) bool {
	index := slices.IndexFunc(scorekeepers, func(scorekeeper Scorekeeper) bool {
		return int(scorekeeper.MatchOrder) == matchOrder
	})
	if index < 0 {
		return true
	}
	holder := scorekeepers[index].ScorekeeperUserID
	return holder == nil || *holder == userID
}
