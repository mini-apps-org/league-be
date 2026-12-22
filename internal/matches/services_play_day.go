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

		if err := s.repo.ResetPlayerMatchByMatchOrder(txCtx, teamMatchID, matchOrder, teamID); err != nil {
			return err
		}
		return s.repo.DeleteReplayRequestsByMatchOrder(txCtx, teamMatchID, matchOrder)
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

// ForfeitPlayerMatch logs Match params.MatchOrder as forfeited at put-up by a team that cannot
// field a player: the other side's put-up player is credited with the win, both teams'
// submissions get the result at once (2 points to the winner, 0 to the forfeiting team) and the
// play day moves on. The caller holds the put-up lock, as for a Confirm; the forfeiting team must
// be short of players with every replay player who fits having declined (canForfeit), and the
// winner's pick passes the put-up rules.
func (s *service) ForfeitPlayerMatch(ctx context.Context, userID, teamMatchID string, params ForfeitPlayerMatchServiceParams) (*PlayerMatch, error) {
	if err := checkMatchOrder(params.MatchOrder); err != nil {
		return nil, err
	}
	if !slices.Contains(matchSides, params.ForfeitingSide) {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "forfeiting_side must be HOME or AWAY", nil)
	}
	if _, err := s.getOpenPutUpTeamMatch(ctx, userID, teamMatchID); err != nil {
		return nil, err
	}

	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		teamMatch, err := s.repo.LockTeamMatchByID(txCtx, teamMatchID)
		if err != nil {
			return err
		}
		if !teamMatch.isPutUpLockedBy(userID) {
			return ErrPutUpLockNotHeld
		}
		playerMatches, err := s.repo.ListPlayerMatchesByTeamMatchID(txCtx, teamMatchID)
		if err != nil {
			return err
		}
		if err := checkPutUpMatchOrder(playerMatches, params.MatchOrder); err != nil {
			return err
		}

		forfeitingTeamID := teamMatch.getTeamIDBySide(params.ForfeitingSide)
		players, err := s.repo.ListPutUpRosterPlayersByTeamID(txCtx, teamMatchID, forfeitingTeamID)
		if err != nil {
			return err
		}
		skillLevelUsed, err := s.repo.GetPutUpSkillLevelUsedByTeamID(txCtx, teamMatchID, forfeitingTeamID)
		if err != nil {
			return err
		}
		replayRequests, err := s.repo.ListReplayRequestsByTeamMatchID(txCtx, teamMatchID)
		if err != nil {
			return err
		}
		declined := declinedReplayPlayerIDs(replayRequests, params.MatchOrder)
		if !canForfeit(players, skillLevelUsed, int(teamMatch.SkillLevelCap), declined) {
			return ErrForfeitNotAllowed
		}

		winnerTeamID := teamMatch.getTeamIDBySide(otherMatchSide(params.ForfeitingSide))
		winnerPick := putUpPick{teamID: winnerTeamID, field: "winner_player_id", playerID: params.WinnerPlayerID, matchOrder: params.MatchOrder}
		if err := s.checkPutUpPick(txCtx, *teamMatch, winnerPick); err != nil {
			return err
		}

		params.FirstPutUpSide = teamMatch.PutUpOrder()[params.MatchOrder-1]
		if err := s.repo.CreateForfeitPlayerMatch(txCtx, teamMatchID, params); err != nil {
			return err
		}
		for _, teamID := range []string{teamMatch.HomeTeamID, teamMatch.AwayTeamID} {
			submissionPlayerMatchID, err := s.repo.UpsertSubmissionPlayerMatch(txCtx, teamMatchID, SubmitPlayerMatchResultServiceParams{
				TeamID:     teamID,
				MatchOrder: params.MatchOrder,
				Outcome:    forfeitOutcome(params.ForfeitingSide),
				Points:     forfeitPoints(params.ForfeitingSide),
				EnteredBy:  userID,
			})
			if err != nil {
				return err
			}
			if err := s.repo.ReplaceSubmissionRacks(txCtx, submissionPlayerMatchID, nil); err != nil {
				return err
			}
		}
		return s.repo.DeleteTeamMatchPutUpLock(txCtx, teamMatchID, userID)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	playerMatch, err := s.repo.GetPlayerMatchByMatchOrder(ctx, teamMatchID, params.MatchOrder)
	return playerMatch, handler.MapFeatureError(err, matchErrorMappings)
}

// UpsertReplayRequest records, from the put-up phone, whether a player who already played
// agrees to play Match params.MatchOrder too. Only the put-up lock holder records it, only for
// the match being put up, and only for a player whose team is short of players and who still
// fits under the skill level cap. Each player has one answer per match: answering for another
// player keeps the earlier answers, answering again for the same player replaces theirs.
// Confirm accepts a player who already played only with an agreement for that match.
func (s *service) UpsertReplayRequest(ctx context.Context, userID, teamMatchID string, params UpsertReplayRequestServiceParams) (*TeamMatchDetail, error) {
	if err := checkMatchOrder(params.MatchOrder); err != nil {
		return nil, err
	}
	if params.Status != ReplayRequestStatusAgreed && params.Status != ReplayRequestStatusDeclined {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed, "status must be AGREED or DECLINED", nil)
	}
	if _, err := s.getOpenPutUpTeamMatch(ctx, userID, teamMatchID); err != nil {
		return nil, err
	}

	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		teamMatch, err := s.repo.LockTeamMatchByID(txCtx, teamMatchID)
		if err != nil {
			return err
		}
		if !teamMatch.isPutUpLockedBy(userID) {
			return ErrPutUpLockNotHeld
		}
		playerMatches, err := s.repo.ListPlayerMatchesByTeamMatchID(txCtx, teamMatchID)
		if err != nil {
			return err
		}

		if err := checkPutUpMatchOrder(playerMatches, params.MatchOrder); err != nil {
			return err
		}
		if err := s.checkReplayPlayer(txCtx, *teamMatch, params.PlayerID); err != nil {
			return err
		}

		params.RequestedBy = userID
		return s.repo.UpsertReplayRequest(txCtx, teamMatchID, params)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	return s.GetTeamMatchByID(ctx, userID, teamMatchID)
}

// checkReplayPlayer allows playerID as a replay player: on either team's active roster, already
// played this play day, the team short of players, and within the cap.
func (s *service) checkReplayPlayer(ctx context.Context, teamMatch TeamMatch, playerID string) error {
	for _, teamID := range []string{teamMatch.HomeTeamID, teamMatch.AwayTeamID} {
		players, err := s.repo.ListPutUpRosterPlayersByTeamID(ctx, teamMatch.ID, teamID)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(players, func(player PutUpRosterPlayer) bool {
			return player.PlayerID == playerID
		})
		if index < 0 {
			continue
		}

		skillLevelUsed, err := s.repo.GetPutUpSkillLevelUsedByTeamID(ctx, teamMatch.ID, teamID)
		if err != nil {
			return err
		}
		player := players[index]
		if !player.hasPlayed() || !newPutUpCandidates(players, skillLevelUsed, int(teamMatch.SkillLevelCap)).IsShortOfPlayers {
			return ErrReplayNotNeeded
		}
		if skillLevelUsed+int(player.SkillLevel) > int(teamMatch.SkillLevelCap) {
			return handler.ErrorWithMessage(handler.CodeSkillLevelCapExceeded,
				fmt.Sprintf("player_id would take the team past the skill level cap of %d", teamMatch.SkillLevelCap), nil)
		}
		return nil
	}
	return handler.ErrorWithMessage(handler.CodeValidationFailed, "player_id must be a player on either team's active roster", nil)
}
