package matches

import (
	"context"
	"fmt"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/roles"
)

// SubmitPlayerMatchResult sends the caller's team's result of Match matchOrder to that team's
// submission. Each team scores on its own phone and sends its own version; sending again
// replaces it until the submission locks. Only the match's scorekeeper may send it, with the
// version it holds (see checkScorekeeperVersion). The next match's put-up opens once either
// team's result is in. A SUPER_ADMIN bypasses the roster check (see getSubmissionTeamID).
func (s *service) SubmitPlayerMatchResult(ctx context.Context, userID, teamMatchID string, matchOrder, scorekeeperVersion int, result PlayerMatchResult) (*PlayerMatch, error) {
	if matchOrder < 1 || matchOrder > playerMatchesPerTeamMatch {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("match_order must be between 1 and %d", playerMatchesPerTeamMatch), nil)
	}

	teamMatch, err := s.repo.GetTeamMatchByID(ctx, teamMatchID)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	teamID, err := s.getSubmissionTeamID(ctx, userID, *teamMatch)
	if err != nil {
		return nil, err
	}
	playerMatch, err := s.repo.GetPlayerMatchByMatchOrder(ctx, teamMatchID, matchOrder)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	points, err := scorePlayerMatchResult(*playerMatch, result)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	if err := checkRackResults(result); err != nil {
		return nil, err
	}

	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		scorekeeper, err := s.repo.LockScorekeeper(txCtx, ScorekeeperKey{TeamMatchID: teamMatchID, TeamID: teamID, MatchOrder: matchOrder})
		if err != nil {
			return err
		}
		if err := checkScorekeeperVersion(*scorekeeper, userID, scorekeeperVersion); err != nil {
			return err
		}
		submissionPlayerMatchID, err := s.repo.UpsertSubmissionPlayerMatch(txCtx, teamMatchID, SubmitPlayerMatchResultServiceParams{
			TeamID:     teamID,
			MatchOrder: matchOrder,
			Outcome:    PlayerMatchOutcomePlayed,
			Result:     result,
			Points:     points,
			EnteredBy:  userID,
		})
		if err != nil {
			return err
		}
		return s.repo.ReplaceSubmissionRacks(txCtx, submissionPlayerMatchID, result.RackResults)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	playerMatch, err = s.repo.GetPlayerMatchByMatchOrder(ctx, teamMatchID, matchOrder)
	return playerMatch, handler.MapFeatureError(err, matchErrorMappings)
}

// getSubmissionTeamID is the team whose submission the caller writes: the team whose active
// roster holds their player. A SUPER_ADMIN bypasses the roster check and gets the home team.
func (s *service) getSubmissionTeamID(ctx context.Context, userID string, teamMatch TeamMatch) (string, error) {
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return "", handler.MapFeatureError(err, matchErrorMappings)
	}

	bypassRoster := slices.Contains(user.RoleCodes, string(roles.RoleCodeSuperAdmin))
	teamID, err := s.repo.GetRosterTeamIDByTeamMatchID(ctx, teamMatch.ID, userID, bypassRoster)
	return teamID, handler.MapFeatureError(err, matchErrorMappings)
}
