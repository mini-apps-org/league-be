package matches

import (
	"context"
	"errors"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// GetTeamMatchByID is the play day with its player matches, and the caller's side in it.
func (s *service) GetTeamMatchByID(ctx context.Context, userID, id string) (*TeamMatchDetail, error) {
	teamMatch, err := s.repo.GetTeamMatchByID(ctx, id)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	playerMatches, err := s.repo.ListPlayerMatchesByTeamMatchID(ctx, teamMatch.ID)
	if err != nil {
		return nil, err
	}

	viewerTeamID, err := s.getViewerTeamID(ctx, userID, *teamMatch)
	if err != nil {
		return nil, err
	}

	if viewerTeamID != "" {
		points, err := s.repo.ListSubmissionPointsByTeamID(ctx, teamMatch.ID, viewerTeamID)
		if err != nil {
			return nil, err
		}
		for index := range playerMatches {
			if sent, ok := points[int(playerMatches[index].MatchOrder)]; ok {
				playerMatches[index].ViewerTeamPoints = &sent
			}
		}
	}

	replayRequests, err := s.repo.ListReplayRequestsByTeamMatchID(ctx, teamMatch.ID)
	if err != nil {
		return nil, err
	}

	detail := &TeamMatchDetail{
		TeamMatch:      *teamMatch,
		PlayerMatches:  playerMatches,
		ReplayRequests: replayRequests,
	}
	switch viewerTeamID {
	case teamMatch.HomeTeamID:
		detail.ViewerSide = common.Pointer(MatchSideHome)
	case teamMatch.AwayTeamID:
		detail.ViewerSide = common.Pointer(MatchSideAway)
	}
	return detail, nil
}

// getViewerTeamID is the caller's team in the team match: the home team for a league operator,
// as in getSubmissionTeamID, otherwise the team whose active roster holds their player, or "".
func (s *service) getViewerTeamID(ctx context.Context, userID string, teamMatch TeamMatch) (string, error) {
	isOperator, err := s.isLeagueOperator(ctx, userID)
	if err != nil {
		return "", err
	}
	if isOperator {
		return teamMatch.HomeTeamID, nil
	}

	teamID, err := s.repo.GetRosterTeamIDByTeamMatchID(ctx, teamMatch.ID, userID, false)
	if errors.Is(err, ErrNotOnTeamMatchRoster) {
		return "", nil
	}
	return teamID, err
}

// UpdateTeamMatchFirstPutUp saves who puts up first in Match 1, chosen by the coin flip on
// the phone. Only a player of either team, or an admin, may save it, and only once. It starts the
// play day, so only an admin may save it before the match's date.
func (s *service) UpdateTeamMatchFirstPutUp(ctx context.Context, userID, id string, side MatchSide) (*TeamMatchDetail, error) {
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

	isOperator, err := s.isLeagueOperator(ctx, userID)
	if err != nil {
		return nil, err
	}

	err = s.repo.UpdateTeamMatchFirstPutUp(ctx, id, UpdateTeamMatchFirstPutUpServiceParams{
		FirstPutUpSide:  side,
		FirstPutUpSetBy: userID,
		CanStartEarly:   isOperator,
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	return s.GetTeamMatchByID(ctx, userID, id)
}

// authorizeTeamMatchPlayer allows an admin, or a user whose player is on the active roster of
// either team of the team match.
func (s *service) authorizeTeamMatchPlayer(ctx context.Context, userID, teamMatchID string) error {
	isOperator, err := s.isLeagueOperator(ctx, userID)
	if err != nil {
		return err
	}
	if isOperator {
		return nil
	}

	isOnRoster, err := s.repo.HasRosterUserByTeamMatchID(ctx, teamMatchID, userID)
	if err != nil {
		return err
	}
	if !isOnRoster {
		return handler.ErrorWithMessage(handler.CodePermissionDenied,
			"only a player of either team or a league operator can put up for this team match", nil)
	}
	return nil
}
