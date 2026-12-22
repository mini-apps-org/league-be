package matches

import (
	"context"
	"fmt"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/roles"
)

// ListPutUpCandidates lists a team's active roster for its next put-up in the team match.
// teamID names the team, since one phone puts up both players; without it the caller gets
// their own team (see getPutUpTeamID).
func (s *service) ListPutUpCandidates(ctx context.Context, userID, teamMatchID, teamID string) (*PutUpCandidates, error) {
	teamMatch, err := s.repo.GetTeamMatchByID(ctx, teamMatchID)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	teamID, err = s.getPutUpTeamID(ctx, userID, *teamMatch, teamID)
	if err != nil {
		return nil, err
	}

	players, err := s.repo.ListPutUpRosterPlayersByTeamID(ctx, teamMatchID, teamID)
	if err != nil {
		return nil, err
	}
	// TODO vincent: We need review this function again
	skillLevelUsed, err := s.repo.GetPutUpSkillLevelUsedByTeamID(ctx, teamMatchID, teamID)
	if err != nil {
		return nil, err
	}

	putUpCandidates := newPutUpCandidates(players, skillLevelUsed, int(teamMatch.SkillLevelCap))
	return &putUpCandidates, nil
}

// getPutUpTeamID is the team whose put-up candidates the caller sees. requestedTeamID, when
// passed, must be the home or the away team; a SUPER_ADMIN or a player of either team may
// ask for either, since the phone putting up shows both teams' lists. Without it, a
// SUPER_ADMIN gets the home team and anyone else the team whose active roster holds their
// player.
func (s *service) getPutUpTeamID(ctx context.Context, userID string, teamMatch TeamMatch, requestedTeamID string) (string, error) {
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return "", handler.MapFeatureError(err, matchErrorMappings)
	}

	bypassRoster := slices.Contains(user.RoleCodes, string(roles.RoleCodeSuperAdmin))
	if requestedTeamID != "" {
		if requestedTeamID != teamMatch.HomeTeamID && requestedTeamID != teamMatch.AwayTeamID {
			return "", handler.ErrorWithMessage(handler.CodeValidationFailed,
				"team_id must be the home or the away team of the team match", nil)
		}
		if bypassRoster {
			return requestedTeamID, nil
		}
		isOnRoster, err := s.repo.HasRosterUserByTeamMatchID(ctx, teamMatch.ID, userID)
		if err != nil {
			return "", err
		}
		if !isOnRoster {
			return "", handler.MapFeatureError(ErrNotOnTeamMatchRoster, matchErrorMappings)
		}
		return requestedTeamID, nil
	}

	teamID, err := s.repo.GetRosterTeamIDByTeamMatchID(ctx, teamMatch.ID, userID, bypassRoster)
	return teamID, handler.MapFeatureError(err, matchErrorMappings)
}

// UpdateTeamMatchPutUpLock claims the put-up lease for the caller, or renews it when they hold
// it. While it is live every other phone shows the put-up as locked.
func (s *service) UpdateTeamMatchPutUpLock(ctx context.Context, userID, id string) (*TeamMatchDetail, error) {
	teamMatch, err := s.getOpenPutUpTeamMatch(ctx, userID, id)
	if err != nil {
		return nil, err
	}

	if err := s.repo.UpdateTeamMatchPutUpLock(ctx, teamMatch.ID, userID); err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	return s.GetTeamMatchByID(ctx, userID, id)
}

// DeleteTeamMatchPutUpLock releases the caller's put-up lease, as when they leave the put-up
// screen without confirming. Releasing a lease the caller does not hold changes nothing.
func (s *service) DeleteTeamMatchPutUpLock(ctx context.Context, userID, id string) (*TeamMatchDetail, error) {
	if _, err := s.repo.GetTeamMatchByID(ctx, id); err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	if err := s.repo.DeleteTeamMatchPutUpLock(ctx, id, userID); err != nil {
		return nil, err
	}
	return s.GetTeamMatchByID(ctx, userID, id)
}

// PutUpPlayerMatch saves the put-up Confirm: both players of Match params.MatchOrder in one
// new player match, IN_PROGRESS, with their skill levels and races. The caller must hold the
// put-up lease, the earlier matches must be put up, and each pick must pass its team's
// put-up rules. The lease is released in the same transaction.
func (s *service) PutUpPlayerMatch(ctx context.Context, userID, teamMatchID string, params PutUpPlayerMatchServiceParams) (*PlayerMatch, error) {
	if params.MatchOrder < 1 || params.MatchOrder > playerMatchesPerTeamMatch {
		return nil, handler.ErrorWithMessage(handler.CodeValidationFailed,
			fmt.Sprintf("match_order must be between 1 and %d", playerMatchesPerTeamMatch), nil)
	}

	if _, err := s.getOpenPutUpTeamMatch(ctx, userID, teamMatchID); err != nil {
		return nil, err
	}

	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		// The lock orders every put-up of the play day, so the rules below read what the
		// earlier Confirms wrote.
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

		picks := []putUpPick{
			{teamID: teamMatch.HomeTeamID, field: "home_player_id", playerID: params.HomePlayerID, matchOrder: params.MatchOrder},
			{teamID: teamMatch.AwayTeamID, field: "away_player_id", playerID: params.AwayPlayerID, matchOrder: params.MatchOrder},
		}
		for _, pick := range picks {
			if err := s.checkPutUpPick(txCtx, *teamMatch, pick); err != nil {
				return err
			}
		}

		params.FirstPutUpSide = teamMatch.PutUpOrder()[params.MatchOrder-1]
		if err := s.repo.CreatePlayerMatch(txCtx, teamMatchID, params); err != nil {
			return err
		}
		return s.repo.DeleteTeamMatchPutUpLock(txCtx, teamMatchID, userID)
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	playerMatch, err := s.repo.GetPlayerMatchByMatchOrder(ctx, teamMatchID, params.MatchOrder)
	return playerMatch, handler.MapFeatureError(err, matchErrorMappings)
}

// getOpenPutUpTeamMatch is the team match when the caller may put up for it now: they are a
// player of either team or an admin, and the play day is IN_PROGRESS with its first put-up saved.
func (s *service) getOpenPutUpTeamMatch(ctx context.Context, userID, id string) (*TeamMatch, error) {
	teamMatch, err := s.repo.GetTeamMatchByID(ctx, id)
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}
	if err := s.authorizeTeamMatchPlayer(ctx, userID, id); err != nil {
		return nil, err
	}
	if teamMatch.Status != TeamMatchStatusInProgress || teamMatch.FirstPutUpSide == nil {
		return nil, handler.MapFeatureError(ErrPutUpNotOpen, matchErrorMappings)
	}
	return teamMatch, nil
}

// checkPutUpMatchOrder allows Match matchOrder only when it is not put up yet and every
// earlier match is put up and has both teams' results: a play day is put up one match at a time.
func checkPutUpMatchOrder(playerMatches []PlayerMatch, matchOrder int) error {
	playerMatchByOrder := make(map[int]PlayerMatch, len(playerMatches))
	for _, playerMatch := range playerMatches {
		playerMatchByOrder[int(playerMatch.MatchOrder)] = playerMatch
	}
	if _, ok := playerMatchByOrder[matchOrder]; ok {
		return ErrPlayerMatchAlreadyPutUp
	}
	for order := 1; order < matchOrder; order++ {
		playerMatch, ok := playerMatchByOrder[order]
		if !ok {
			return ErrPutUpOutOfOrder
		}
		if !playerMatch.isSubmittedByBothTeams() {
			return ErrPreviousResultsMissing
		}
	}
	return nil
}

// putUpPick is one player picked for Match matchOrder; field names it in error messages.
type putUpPick struct {
	teamID     string
	field      string
	playerID   string
	matchOrder int
}

// checkPutUpPick applies the put-up rules to one pick, on the same roster and skill levels the
// candidates list shows: the player is on the team's active roster, stays within the
// division's cap, and has not played this play day unless the team is short of players. A player
// who already played must also have agreed to replay this match.
func (s *service) checkPutUpPick(ctx context.Context, teamMatch TeamMatch, pick putUpPick) error {
	players, err := s.repo.ListPutUpRosterPlayersByTeamID(ctx, teamMatch.ID, pick.teamID)
	if err != nil {
		return err
	}
	skillLevelUsed, err := s.repo.GetPutUpSkillLevelUsedByTeamID(ctx, teamMatch.ID, pick.teamID)
	if err != nil {
		return err
	}
	if err := putUpPickError(players, skillLevelUsed, int(teamMatch.SkillLevelCap), pick.field, pick.playerID); err != nil {
		return err
	}

	hasPlayed := slices.ContainsFunc(players, func(player PutUpRosterPlayer) bool {
		return player.PlayerID == pick.playerID && player.hasPlayed()
	})
	if !hasPlayed {
		return nil
	}
	replayRequests, err := s.repo.ListReplayRequestsByTeamMatchID(ctx, teamMatch.ID)
	if err != nil {
		return err
	}
	if !isReplayAgreed(replayRequests, pick.matchOrder, pick.playerID) {
		return ErrReplayNotAgreed
	}
	return nil
}

// putUpPickError is why playerID may not be put up next for a team with these players and
// skill levels used, or nil.
func putUpPickError(players []PutUpRosterPlayer, skillLevelUsed, skillLevelCap int, field, playerID string) error {
	index := slices.IndexFunc(players, func(player PutUpRosterPlayer) bool {
		return player.PlayerID == playerID
	})
	if index < 0 {
		return handler.ErrorWithMessage(handler.CodeValidationFailed,
			field+" must be a player on that team's active roster", nil)
	}

	player := players[index]
	if skillLevelUsed+int(player.SkillLevel) > skillLevelCap {
		return handler.ErrorWithMessage(handler.CodeSkillLevelCapExceeded,
			fmt.Sprintf("%s would take the team past the skill level cap of %d", field, skillLevelCap), nil)
	}
	if player.hasPlayed() && !newPutUpCandidates(players, skillLevelUsed, skillLevelCap).IsShortOfPlayers {
		return handler.ErrorWithMessage(handler.CodePlayerAlreadyPlayed,
			field+" already played this play day, and the team still has a player who has not", nil)
	}
	return nil
}
