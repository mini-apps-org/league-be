package matches

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

const (
	testTeamMatchID = "11111111-1111-4111-8111-111111111111"
	testUserID      = "user-1"
)

var testLogger = slog.New(slog.DiscardHandler)

// fakeTransactor runs fn in place.
type fakeTransactor struct{}

func (fakeTransactor) RunInTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	return fn(ctx)
}

// fakeRepository answers from fields and records, in order, the calls that reach it.
type fakeRepository struct {
	Repository
	teamMatch  *TeamMatch // what Get… returns; nil means not found
	isOnRoster bool
	updateErr  error
	// rosterTeamID is the caller's team; "" means on neither roster.
	rosterTeamID string
	// roleCodes are the caller's role codes GetUserByID returns.
	roleCodes      []string
	rosterPlayers  []PutUpRosterPlayer
	skillLevelUsed int
	calls          []string
	updated        *UpdateTeamMatchFirstPutUpServiceParams
	playerMatches  []PlayerMatch // what List… returns; CreatePlayerMatch appends
	lockErr        error         // what UpdateTeamMatchPutUpLock returns
	submitErr      error         // what UpsertSubmissionPlayerMatch returns
	submitted      *SubmitPlayerMatchResultServiceParams
	created        *PutUpPlayerMatchServiceParams
	scorekeeper    *Scorekeeper // what LockScorekeeper returns; nil means nobody holds the match
	racks          []RackResult // what ReplaceSubmissionRacks got
	replayRequests []ReplayRequest
}

func (f *fakeRepository) LockScorekeeper(context.Context, ScorekeeperKey) (*Scorekeeper, error) {
	f.calls = append(f.calls, "LockScorekeeper")
	if f.scorekeeper == nil {
		return nil, ErrScorekeeperNotHeld
	}
	scorekeeper := *f.scorekeeper
	return &scorekeeper, nil
}

func (f *fakeRepository) LockTeamMatchByID(ctx context.Context, id string) (*TeamMatch, error) {
	f.calls = append(f.calls, "LockTeamMatchByID")
	if f.teamMatch == nil {
		return nil, ErrTeamMatchNotFound
	}
	teamMatch := *f.teamMatch
	return &teamMatch, nil
}

func (f *fakeRepository) ListPlayerMatchesByTeamMatchID(context.Context, string) ([]PlayerMatch, error) {
	f.calls = append(f.calls, "ListPlayerMatchesByTeamMatchID")
	return f.playerMatches, nil
}

func (f *fakeRepository) GetPlayerMatchByMatchOrder(_ context.Context, _ string, matchOrder int) (*PlayerMatch, error) {
	f.calls = append(f.calls, "GetPlayerMatchByMatchOrder")
	for _, playerMatch := range f.playerMatches {
		if int(playerMatch.MatchOrder) == matchOrder {
			return &playerMatch, nil
		}
	}
	return nil, ErrPlayerMatchNotFound
}

func (f *fakeRepository) CreatePlayerMatch(_ context.Context, _ string, params PutUpPlayerMatchServiceParams) error {
	f.calls = append(f.calls, "CreatePlayerMatch")
	f.created = &params
	f.playerMatches = append(f.playerMatches, PlayerMatch{
		MatchOrder:     int16(params.MatchOrder),
		FirstPutUpSide: params.FirstPutUpSide,
		Status:         PlayerMatchStatusInProgress,
		HomePlayerID:   &params.HomePlayerID,
		AwayPlayerID:   &params.AwayPlayerID,
	})
	return nil
}

func (f *fakeRepository) UpdateTeamMatchPutUpLock(context.Context, string, string) error {
	f.calls = append(f.calls, "UpdateTeamMatchPutUpLock")
	return f.lockErr
}

func (f *fakeRepository) UpsertSubmissionPlayerMatch(_ context.Context, _ string, params SubmitPlayerMatchResultServiceParams) (string, error) {
	f.calls = append(f.calls, "UpsertSubmissionPlayerMatch")
	if f.submitErr != nil {
		return "", f.submitErr
	}
	f.submitted = &params
	return "submission-player-match", nil
}

func (f *fakeRepository) ListSubmissionPointsByTeamID(context.Context, string, string) (map[int]PlayerMatchPoints, error) {
	return nil, nil
}

func (f *fakeRepository) ListReplayRequestsByTeamMatchID(context.Context, string) ([]ReplayRequest, error) {
	return f.replayRequests, nil
}

func (f *fakeRepository) ReplaceSubmissionRacks(_ context.Context, _ string, racks []RackResult) error {
	f.calls = append(f.calls, "ReplaceSubmissionRacks")
	f.racks = racks
	return nil
}

func (f *fakeRepository) DeleteTeamMatchPutUpLock(context.Context, string, string) error {
	f.calls = append(f.calls, "DeleteTeamMatchPutUpLock")
	return nil
}

func (f *fakeRepository) GetTeamMatchByID(context.Context, string) (*TeamMatch, error) {
	f.calls = append(f.calls, "GetTeamMatchByID")
	if f.teamMatch == nil {
		return nil, ErrTeamMatchNotFound
	}
	teamMatch := *f.teamMatch
	return &teamMatch, nil
}

func (f *fakeRepository) HasRosterUserByTeamMatchID(context.Context, string, string) (bool, error) {
	f.calls = append(f.calls, "HasRosterUserByTeamMatchID")
	return f.isOnRoster, nil
}

func (f *fakeRepository) GetUserByID(_ context.Context, userID string) (*User, error) {
	f.calls = append(f.calls, "GetUserByID")
	return &User{ID: userID, RoleCodes: f.roleCodes}, nil
}

func (f *fakeRepository) GetRosterTeamIDByTeamMatchID(_ context.Context, _, _ string, bypassRoster bool) (string, error) {
	f.calls = append(f.calls, "GetRosterTeamIDByTeamMatchID")
	if bypassRoster {
		return f.teamMatch.HomeTeamID, nil
	}
	if f.rosterTeamID == "" {
		return "", ErrNotOnTeamMatchRoster
	}
	return f.rosterTeamID, nil
}

func (f *fakeRepository) ListPutUpRosterPlayersByTeamID(context.Context, string, string) ([]PutUpRosterPlayer, error) {
	f.calls = append(f.calls, "ListPutUpRosterPlayersByTeamID")
	return f.rosterPlayers, nil
}

func (f *fakeRepository) GetPutUpSkillLevelUsedByTeamID(context.Context, string, string) (int, error) {
	f.calls = append(f.calls, "GetPutUpSkillLevelUsedByTeamID")
	return f.skillLevelUsed, nil
}

func (f *fakeRepository) UpdateTeamMatchFirstPutUp(_ context.Context, _ string, params UpdateTeamMatchFirstPutUpServiceParams) error {
	f.calls = append(f.calls, "UpdateTeamMatchFirstPutUp")
	if f.updateErr != nil {
		return f.updateErr
	}
	f.updated = &params
	side := params.FirstPutUpSide
	now := time.Now()
	f.teamMatch.FirstPutUpSide = &side
	f.teamMatch.FirstPutUpSetBy = &params.FirstPutUpSetBy
	f.teamMatch.FirstPutUpSetAt = &now
	f.teamMatch.Status = TeamMatchStatusInProgress
	return nil
}

type grantedPermissions []string

func (p grantedPermissions) GetPermissionCodesByUserID(context.Context, string) ([]string, error) {
	return p, nil
}

func scheduledTeamMatch() *TeamMatch {
	return &TeamMatch{ID: testTeamMatchID, HomeTeamID: "home-team", AwayTeamID: "away-team", Status: TeamMatchStatusScheduled, SkillLevelCap: 23}
}

// openPutUpTeamMatch is a play day after the coin flip (home first), its put-up lock held by
// lockedBy, or by nobody when lockedBy is "".
func openPutUpTeamMatch(lockedBy string) *TeamMatch {
	teamMatch := scheduledTeamMatch()
	home := MatchSideHome
	teamMatch.Status = TeamMatchStatusInProgress
	teamMatch.FirstPutUpSide = &home
	if lockedBy != "" {
		teamMatch.PutUpLockedBy = &lockedBy
	}
	return teamMatch
}

// putUpPlayerMatches are matches put up, with races 3 to 5, and both teams' results in.
func putUpPlayerMatches(orders ...int16) []PlayerMatch {
	playerMatches := make([]PlayerMatch, 0, len(orders))
	for _, order := range orders {
		playerMatches = append(playerMatches, PlayerMatch{
			MatchOrder:            order,
			Status:                PlayerMatchStatusInProgress,
			HomeRace:              common.Pointer[int16](3),
			AwayRace:              common.Pointer[int16](5),
			IsHomeResultSubmitted: true,
			IsAwayResultSubmitted: true,
		})
	}
	return playerMatches
}

// wantAPIError fails unless err is an APIError with code whose message contains text.
func wantAPIError(t *testing.T, err error, code handler.ErrorCode, text string) {
	t.Helper()
	var apiErr *handler.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an APIError %d", err, code)
	}
	if apiErr.Code != code || !strings.Contains(apiErr.Message, text) {
		t.Fatalf("err = %d %q, want %d containing %q", apiErr.Code, apiErr.Message, code, text)
	}
}

func rosterPlayer(playerID string, skillLevel int16, playedMatchOrders ...int16) PutUpRosterPlayer {
	return PutUpRosterPlayer{PlayerID: playerID, SkillLevel: skillLevel, PlayedMatchOrders: playedMatchOrders}
}
