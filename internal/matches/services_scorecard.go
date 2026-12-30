package matches

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// SubmitTeamMatchSubmission is a roster member's Submit our scorecard; a league operator
// submits the home team's, as when sending a player match's result. Every player match must
// be in the team's submission. The team may submit again until the other team submits; the
// second submit locks both scorecards, compares them match by match, gives each team the bonus
// when they agree, and moves the play day to PENDING_VERIFICATION.
func (s *service) SubmitTeamMatchSubmission(ctx context.Context, userID, teamMatchID string) (*TeamMatchScorecards, error) {
	currentTeamMatch, err := s.repo.GetTeamMatchByID(ctx, teamMatchID)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	teamID, err := s.getSubmissionTeamID(ctx, userID, *currentTeamMatch)
	if err != nil {
		return nil, err
	}

	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		// The lock orders the two teams' submits, so exactly one of them sees both in.
		teamMatch, err := s.repo.LockTeamMatchByID(txCtx, teamMatchID)
		if err != nil {
			return err
		}
		if teamMatch.Status != TeamMatchStatusInProgress {
			return ErrSubmissionNotOpen
		}

		playerMatches, err := s.repo.ListSubmissionPlayerMatchesByTeamID(txCtx, teamMatchID, teamID)
		if err != nil {
			return err
		}
		if len(playerMatches) < playerMatchesPerTeamMatch {
			return ErrSubmissionIncomplete
		}
		if err := s.repo.UpdateSubmissionSubmittedAt(txCtx, teamMatchID, teamID, userID); err != nil {
			return err
		}

		submissions, err := s.repo.ListSubmissionsByTeamMatchID(txCtx, teamMatchID)
		if err != nil {
			return err
		}
		isBothSubmitted := len(submissions) == len(matchSides) && !slices.ContainsFunc(submissions, func(submission TeamMatchSubmission) bool {
			return !submission.isSubmitted()
		})
		if !isBothSubmitted {
			return nil
		}

		homePlayerMatches, err := s.repo.ListSubmissionPlayerMatchesByTeamID(txCtx, teamMatchID, teamMatch.HomeTeamID)
		if err != nil {
			return err
		}
		awayPlayerMatches, err := s.repo.ListSubmissionPlayerMatchesByTeamID(txCtx, teamMatchID, teamMatch.AwayTeamID)
		if err != nil {
			return err
		}
		bonus := newTeamMatchBonusPoints(differingMatchOrders(homePlayerMatches, awayPlayerMatches))
		return s.repo.UpdateTeamMatchVerification(txCtx, teamMatchID, bonus)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	return s.GetTeamMatchScorecards(ctx, userID, teamMatchID)
}

// GetTeamMatchScorecards is both teams' scorecards of the play day. A team reads its own at
// any time and the other team's only once both captains have submitted; a SUPER_ADMIN reads
// both.
func (s *service) GetTeamMatchScorecards(ctx context.Context, userID, teamMatchID string) (*TeamMatchScorecards, error) {
	teamMatch, err := s.repo.GetTeamMatchByID(ctx, teamMatchID)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	isOperator, err := s.isLeagueOperator(ctx, userID)
	if err != nil {
		return nil, err
	}
	var viewerTeamID string
	if !isOperator {
		viewerTeamID, err = s.repo.GetRosterTeamIDByTeamMatchID(ctx, teamMatchID, userID, false)
		if err != nil {
			return nil, handler.MapFeatureError(err, matchErrorMappings)
		}
	}

	submissions, err := s.repo.ListSubmissionsByTeamMatchID(ctx, teamMatchID)
	if err != nil {
		return nil, err
	}

	isVerified := teamMatch.Status == TeamMatchStatusPendingVerification || teamMatch.Status == TeamMatchStatusPublished
	scorecards := &TeamMatchScorecards{TeamMatch: *teamMatch}
	for _, submission := range submissions {
		if !isOperator && !isVerified && submission.TeamID != viewerTeamID {
			continue
		}
		submission.PlayerMatches, err = s.repo.ListSubmissionPlayerMatchesByTeamID(ctx, teamMatchID, submission.TeamID)
		if err != nil {
			return nil, err
		}
		switch submission.TeamID {
		case teamMatch.HomeTeamID:
			scorecards.Home = &submission
		case teamMatch.AwayTeamID:
			scorecards.Away = &submission
		}
	}

	if isVerified {
		var homePlayerMatches, awayPlayerMatches []SubmissionPlayerMatch
		if scorecards.Home != nil {
			homePlayerMatches = scorecards.Home.PlayerMatches
		}
		if scorecards.Away != nil {
			awayPlayerMatches = scorecards.Away.PlayerMatches
		}
		scorecards.DifferingMatchOrders = differingMatchOrders(homePlayerMatches, awayPlayerMatches)
	}
	return scorecards, nil
}

// PublishTeamMatch is the League Operator's publish: it copies one version of each player
// match into player_matches as the official result and stamps published_at. The team totals
// follow by trigger: the player matches' points plus the bonus set at the second submit. Where
// the scorecards agree either version is the same; for each match they differ on, chosen must
// say whose version wins. Only a SUPER_ADMIN may publish until a League Operator role exists.
func (s *service) PublishTeamMatch(ctx context.Context, userID, teamMatchID string, chosen []ChosenSubmission) (*TeamMatchDetail, error) {
	chosenSides, err := newChosenSides(chosen)
	if err != nil {
		return nil, err
	}

	if _, err := s.repo.GetTeamMatchByID(ctx, teamMatchID); err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	isOperator, err := s.isLeagueOperator(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !isOperator {
		return nil, handler.ErrorWithMessage(handler.CodePermissionDenied, "only a league operator can publish a team match", nil)
	}

	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		teamMatch, err := s.repo.LockTeamMatchByID(txCtx, teamMatchID)
		if err != nil {
			return err
		}
		if teamMatch.Status != TeamMatchStatusPendingVerification {
			return ErrPublishNotOpen
		}

		homePlayerMatches, err := s.repo.ListSubmissionPlayerMatchesByTeamID(txCtx, teamMatchID, teamMatch.HomeTeamID)
		if err != nil {
			return err
		}
		awayPlayerMatches, err := s.repo.ListSubmissionPlayerMatchesByTeamID(txCtx, teamMatchID, teamMatch.AwayTeamID)
		if err != nil {
			return err
		}

		var missing []string
		for _, order := range differingMatchOrders(homePlayerMatches, awayPlayerMatches) {
			if _, ok := chosenSides[order]; !ok {
				missing = append(missing, fmt.Sprint(order))
			}
		}
		if len(missing) > 0 {
			return handler.ErrorWithMessage(handler.CodeConflict,
				"the scorecards differ on match "+strings.Join(missing, ", ")+"; choose HOME or AWAY for each in chosen_submissions", nil)
		}

		chosenTeamIDs := make(map[int]string, playerMatchesPerTeamMatch)
		for order := 1; order <= playerMatchesPerTeamMatch; order++ {
			side, ok := chosenSides[order]
			if !ok {
				side = MatchSideHome // the scorecards agree on this match
			}
			chosenTeamIDs[order] = teamMatch.getTeamIDBySide(side)
		}
		if err := s.repo.UpdatePlayerMatchesPublished(txCtx, teamMatchID, chosenTeamIDs); err != nil {
			return err
		}
		return s.repo.UpdateTeamMatchPublished(txCtx, teamMatchID)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	return s.GetTeamMatchByID(ctx, userID, teamMatchID)
}

// newChosenSides checks the publish picks and keys them by match order: each names Match 1 to
// 5 at most once, with a side of HOME or AWAY.
func newChosenSides(chosen []ChosenSubmission) (map[int]MatchSide, error) {
	chosenSides := make(map[int]MatchSide, len(chosen))
	for _, choice := range chosen {
		switch {
		case choice.MatchOrder < 1 || choice.MatchOrder > playerMatchesPerTeamMatch:
			return nil, handler.ErrorWithMessage(handler.CodeValidationFailed,
				fmt.Sprintf("chosen_submissions: match_order must be between 1 and %d", playerMatchesPerTeamMatch), nil)
		case !slices.Contains(matchSides, choice.Side):
			return nil, handler.ErrorWithMessage(handler.CodeValidationFailed,
				"chosen_submissions: side must be one of "+common.JoinStrings(matchSides, ", "), nil)
		}
		if _, ok := chosenSides[choice.MatchOrder]; ok {
			return nil, handler.ErrorWithMessage(handler.CodeValidationFailed,
				fmt.Sprintf("chosen_submissions: match_order %d is chosen twice", choice.MatchOrder), nil)
		}
		chosenSides[choice.MatchOrder] = choice.Side
	}
	return chosenSides, nil
}
