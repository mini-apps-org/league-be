package matches

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/roles"
)

// matchDeletePermissionCode is held only by admins (SUPER_ADMIN until a League Operator role
// exists). It lets them save a play day's first put-up without being on either roster.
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

	viewerTeamID, err := s.repo.GetRosterTeamIDByTeamMatchID(ctx, teamMatch.ID, userID, false)
	if err != nil && !errors.Is(err, ErrNotOnTeamMatchRoster) {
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

// UpdateTeamMatchFirstPutUp saves who puts up first in Match 1, chosen by the coin flip on
// the phone. Only a player of either team, or an admin, may save it, and only once.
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

	err := s.repo.UpdateTeamMatchFirstPutUp(ctx, id, UpdateTeamMatchFirstPutUpServiceParams{
		FirstPutUpSide:  side,
		FirstPutUpSetBy: userID,
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, matchErrorMappings)
	}

	return s.GetTeamMatchByID(ctx, userID, id)
}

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
			"only a player of either team or a league operator can put up for this team match", nil)
	}
	return nil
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
