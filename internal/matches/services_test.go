package matches

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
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

func TestPutUpOrder(t *testing.T) {
	home, away := MatchSideHome, MatchSideAway
	tests := []struct {
		name  string
		first *MatchSide
		want  []MatchSide
	}{
		{"not flipped yet", nil, nil},
		{"home first", &home, []MatchSide{home, away, home, away, home}},
		{"away first", &away, []MatchSide{away, home, away, home, away}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TeamMatch{FirstPutUpSide: tt.first}.PutUpOrder()
			if !slices.Equal(got, tt.want) {
				t.Fatalf("PutUpOrder() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUpdateTeamMatchFirstPutUp(t *testing.T) {
	t.Run("a roster player saves it and gets the order back", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		teamMatch, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, MatchSideAway)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if repo.updated == nil || repo.updated.FirstPutUpSide != MatchSideAway || repo.updated.FirstPutUpSetBy != testUserID {
			t.Fatalf("updated = %+v, want AWAY set by %s", repo.updated, testUserID)
		}
		if teamMatch.Status != TeamMatchStatusInProgress {
			t.Fatalf("status = %s, want IN_PROGRESS", teamMatch.Status)
		}
		want := []MatchSide{MatchSideAway, MatchSideHome, MatchSideAway, MatchSideHome, MatchSideAway}
		if got := teamMatch.PutUpOrder(); !slices.Equal(got, want) {
			t.Fatalf("PutUpOrder() = %v, want %v", got, want)
		}
	})

	t.Run("an admin needs no roster", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch()}
		svc := NewService(repo, grantedPermissions{"match.update", "match.delete"}, fakeTransactor{}, testLogger)

		if _, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, MatchSideHome); err != nil {
			t.Fatalf("err = %v", err)
		}
		if slices.Contains(repo.calls, "HasRosterUserByTeamMatchID") {
			t.Fatalf("calls = %v, want no roster check for an admin", repo.calls)
		}
	})

	tests := []struct {
		name      string
		repo      *fakeRepository
		side      MatchSide
		code      handler.ErrorCode
		want      string
		wantCalls []string
	}{
		{
			name:      "side must be HOME or AWAY",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true},
			side:      "home",
			code:      handler.CodeValidationFailed,
			want:      "first_put_up_side must be one of HOME, AWAY",
			wantCalls: nil,
		},
		{
			name:      "missing team match",
			repo:      &fakeRepository{isOnRoster: true},
			side:      MatchSideHome,
			code:      handler.CodeNotFound,
			want:      "team match not found",
			wantCalls: []string{"GetTeamMatchByID"},
		},
		{
			name:      "not on either roster",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch()},
			side:      MatchSideHome,
			code:      handler.CodePermissionDenied,
			want:      "only a player of either team",
			wantCalls: []string{"GetTeamMatchByID", "HasRosterUserByTeamMatchID"},
		},
		{
			name:      "second save loses",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true, updateErr: ErrFirstPutUpAlreadySet},
			side:      MatchSideHome,
			code:      handler.CodeConflict,
			want:      "already saved",
			wantCalls: []string{"GetTeamMatchByID", "HasRosterUserByTeamMatchID", "UpdateTeamMatchFirstPutUp"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(tt.repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

			_, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, tt.side)
			wantAPIError(t, err, tt.code, tt.want)
			if !slices.Equal(tt.repo.calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", tt.repo.calls, tt.wantCalls)
			}
		})
	}
}

func rosterPlayer(playerID string, skillLevel int16, playedMatchOrders ...int16) PutUpRosterPlayer {
	return PutUpRosterPlayer{PlayerID: playerID, SkillLevel: skillLevel, PlayedMatchOrders: playedMatchOrders}
}

func TestNewPutUpCandidates(t *testing.T) {
	tests := []struct {
		name           string
		players        []PutUpRosterPlayer
		skillLevelUsed int
		wantShort      bool
	}{
		{
			name:    "first put-up: everyone fresh and within the cap",
			players: []PutUpRosterPlayer{rosterPlayer("a", 7), rosterPlayer("b", 3)},
		},
		{
			name:           "a fresh player within the cap is left",
			players:        []PutUpRosterPlayer{rosterPlayer("a", 5, 1), rosterPlayer("b", 3)},
			skillLevelUsed: 5,
		},
		{
			name:           "exactly 23 is allowed",
			players:        []PutUpRosterPlayer{rosterPlayer("a", 6)},
			skillLevelUsed: 17,
		},
		{
			name:           "no fresh player left: the team is short",
			players:        []PutUpRosterPlayer{rosterPlayer("a", 3, 1), rosterPlayer("b", 4, 2, 4)},
			skillLevelUsed: 14,
			wantShort:      true,
		},
		{
			name:           "a fresh player over the cap does not count, so the team is short",
			players:        []PutUpRosterPlayer{rosterPlayer("a", 2, 1), rosterPlayer("b", 7)},
			skillLevelUsed: 18,
			wantShort:      true,
		},
		{
			name:      "an empty roster is short",
			wantShort: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := newPutUpCandidates(tt.players, tt.skillLevelUsed, 23)

			if got.IsShortOfPlayers != tt.wantShort || len(got.Candidates) != len(tt.players) {
				t.Fatalf("short = %v, candidates = %d; want %v, %d", got.IsShortOfPlayers, len(got.Candidates), tt.wantShort, len(tt.players))
			}
		})
	}
}

func TestListPutUpCandidates(t *testing.T) {
	t.Run("lists the caller's own team without team_id", func(t *testing.T) {
		repo := &fakeRepository{
			teamMatch:      scheduledTeamMatch(),
			rosterTeamID:   "team-1",
			rosterPlayers:  []PutUpRosterPlayer{rosterPlayer("a", 5, 1), rosterPlayer("b", 3)},
			skillLevelUsed: 5,
		}
		svc := NewService(repo, grantedPermissions{"match.read"}, fakeTransactor{}, testLogger)

		got, err := svc.ListPutUpCandidates(context.Background(), testUserID, testTeamMatchID, "")
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if !slices.Contains(repo.calls, "GetRosterTeamIDByTeamMatchID") {
			t.Fatalf("calls = %v, want the caller's roster team", repo.calls)
		}
		if got.IsShortOfPlayers || len(got.Candidates) != 2 || !slices.Equal(got.Candidates[0].PlayedMatchOrders, []int16{1}) {
			t.Fatalf("got = %+v, want a played match 1 and the team not short", got)
		}
	})

	t.Run("a SUPER_ADMIN lists the team it names, without a roster", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch(), roleCodes: []string{"SUPER_ADMIN"}}
		svc := NewService(repo, grantedPermissions{"match.read"}, fakeTransactor{}, testLogger)

		if _, err := svc.ListPutUpCandidates(context.Background(), testUserID, testTeamMatchID, "away-team"); err != nil {
			t.Fatalf("err = %v", err)
		}
		wantCalls := []string{"GetTeamMatchByID", "GetUserByID", "ListPutUpRosterPlayersByTeamID", "GetPutUpSkillLevelUsedByTeamID"}
		if !slices.Equal(repo.calls, wantCalls) {
			t.Fatalf("calls = %v, want %v", repo.calls, wantCalls)
		}
	})

	t.Run("a player lists the other team for the one-phone put-up", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true, rosterTeamID: "home-team"}
		svc := NewService(repo, grantedPermissions{"match.read"}, fakeTransactor{}, testLogger)

		if _, err := svc.ListPutUpCandidates(context.Background(), testUserID, testTeamMatchID, "away-team"); err != nil {
			t.Fatalf("err = %v", err)
		}
		wantCalls := []string{"GetTeamMatchByID", "GetUserByID", "HasRosterUserByTeamMatchID", "ListPutUpRosterPlayersByTeamID", "GetPutUpSkillLevelUsedByTeamID"}
		if !slices.Equal(repo.calls, wantCalls) {
			t.Fatalf("calls = %v, want %v", repo.calls, wantCalls)
		}
	})

	t.Run("a SUPER_ADMIN without team_id bypasses the roster check", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch(), roleCodes: []string{"SUPER_ADMIN"}}
		svc := NewService(repo, grantedPermissions{"match.read"}, fakeTransactor{}, testLogger)

		if _, err := svc.ListPutUpCandidates(context.Background(), testUserID, testTeamMatchID, ""); err != nil {
			t.Fatalf("err = %v", err)
		}
		if !slices.Contains(repo.calls, "GetRosterTeamIDByTeamMatchID") {
			t.Fatalf("calls = %v, want the roster lookup with bypassRoster", repo.calls)
		}
	})

	tests := []struct {
		name      string
		repo      *fakeRepository
		teamID    string
		code      handler.ErrorCode
		want      string
		wantCalls []string
	}{
		{
			name:      "missing team match",
			repo:      &fakeRepository{rosterTeamID: "team-1"},
			code:      handler.CodeNotFound,
			want:      "team match not found",
			wantCalls: []string{"GetTeamMatchByID"},
		},
		{
			name:      "on neither roster",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch()},
			code:      handler.CodePermissionDenied,
			want:      "only a player of either team",
			wantCalls: []string{"GetTeamMatchByID", "GetUserByID", "GetRosterTeamIDByTeamMatchID"},
		},
		{
			name:      "a player on neither roster naming a team",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch()},
			teamID:    "away-team",
			code:      handler.CodePermissionDenied,
			want:      "only a player of either team",
			wantCalls: []string{"GetTeamMatchByID", "GetUserByID", "HasRosterUserByTeamMatchID"},
		},
		{
			name:      "a SUPER_ADMIN naming a team not in the team match",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch(), roleCodes: []string{"SUPER_ADMIN"}},
			teamID:    "other-team",
			code:      handler.CodeValidationFailed,
			want:      "team_id must be the home or the away team",
			wantCalls: []string{"GetTeamMatchByID", "GetUserByID"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(tt.repo, grantedPermissions{"match.read"}, fakeTransactor{}, testLogger)

			_, err := svc.ListPutUpCandidates(context.Background(), testUserID, testTeamMatchID, tt.teamID)
			wantAPIError(t, err, tt.code, tt.want)
			if !slices.Equal(tt.repo.calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", tt.repo.calls, tt.wantCalls)
			}
		})
	}
}

func TestPutUpPickError(t *testing.T) {
	tests := []struct {
		name           string
		players        []PutUpRosterPlayer
		skillLevelUsed int
		playerID       string
		code           handler.ErrorCode // 0: allowed
		want           string
	}{
		{"a fresh player within the cap", []PutUpRosterPlayer{rosterPlayer("a", 5)}, 10, "a", 0, ""},
		{"not on the roster", []PutUpRosterPlayer{rosterPlayer("a", 5)}, 0, "z", handler.CodeValidationFailed, "must be a player on that team's active roster"},
		{"over the cap", []PutUpRosterPlayer{rosterPlayer("a", 7)}, 17, "a", handler.CodeSkillLevelCapExceeded, "past the skill level cap of 23"},
		{"played, while a fresh player can go", []PutUpRosterPlayer{rosterPlayer("a", 5, 1), rosterPlayer("b", 3)}, 5, "a", handler.CodePlayerAlreadyPlayed, "already played this play day"},
		{"played, and the team is short: plays twice", []PutUpRosterPlayer{rosterPlayer("a", 5, 1), rosterPlayer("b", 9)}, 15, "a", 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := putUpPickError(tt.players, tt.skillLevelUsed, 23, "home_player_id", tt.playerID)
			if tt.code == 0 {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			wantAPIError(t, err, tt.code, tt.want)
		})
	}
}

func TestCheckPutUpMatchOrder(t *testing.T) {
	tests := []struct {
		name       string
		putUp      []int16
		matchOrder int
		want       error
	}{
		{"match 1 first", nil, 1, nil},
		{"the next match", []int16{1, 2}, 3, nil},
		{"already put up", []int16{1, 2}, 2, ErrPlayerMatchAlreadyPutUp},
		{"skipping a match", []int16{1}, 3, ErrPutUpOutOfOrder},
	}
	t.Run("one team's result of the earlier match is not enough", func(t *testing.T) {
		playerMatches := putUpPlayerMatches(1)
		playerMatches[0].IsAwayResultSubmitted = false
		if err := checkPutUpMatchOrder(playerMatches, 2); !errors.Is(err, ErrPreviousResultsMissing) {
			t.Fatalf("err = %v, want ErrPreviousResultsMissing", err)
		}
	})
	t.Run("the earlier match still waits for both teams' results", func(t *testing.T) {
		playerMatches := putUpPlayerMatches(1)
		playerMatches[0].IsHomeResultSubmitted = false
		playerMatches[0].IsAwayResultSubmitted = false
		if err := checkPutUpMatchOrder(playerMatches, 2); !errors.Is(err, ErrPreviousResultsMissing) {
			t.Fatalf("err = %v, want ErrPreviousResultsMissing", err)
		}
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkPutUpMatchOrder(putUpPlayerMatches(tt.putUp...), tt.matchOrder); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestPutUpPlayerMatch(t *testing.T) {
	validParams := func(matchOrder int) PutUpPlayerMatchServiceParams {
		return PutUpPlayerMatchServiceParams{MatchOrder: matchOrder, HomePlayerID: "a", AwayPlayerID: "a"}
	}

	t.Run("the lock holder saves both players and releases the lock", func(t *testing.T) {
		repo := &fakeRepository{
			teamMatch:     openPutUpTeamMatch(testUserID),
			isOnRoster:    true,
			rosterPlayers: []PutUpRosterPlayer{rosterPlayer("a", 5)},
			playerMatches: putUpPlayerMatches(1),
		}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		playerMatch, err := svc.PutUpPlayerMatch(context.Background(), testUserID, testTeamMatchID, validParams(2))
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if repo.created == nil || repo.created.FirstPutUpSide != MatchSideAway {
			t.Fatalf("created = %+v, want Match 2 with AWAY putting up first", repo.created)
		}
		if playerMatch.MatchOrder != 2 || playerMatch.Status != PlayerMatchStatusInProgress {
			t.Fatalf("playerMatch = %+v, want Match 2 IN_PROGRESS", playerMatch)
		}
		if !slices.Contains(repo.calls, "DeleteTeamMatchPutUpLock") {
			t.Fatalf("calls = %v, want the lock released", repo.calls)
		}
	})

	tests := []struct {
		name   string
		repo   *fakeRepository
		params PutUpPlayerMatchServiceParams
		code   handler.ErrorCode
		want   string
	}{
		{
			name:   "match_order out of range",
			repo:   &fakeRepository{teamMatch: openPutUpTeamMatch(testUserID), isOnRoster: true},
			params: validParams(6),
			code:   handler.CodeValidationFailed,
			want:   "match_order must be between 1 and 5",
		},
		{
			name:   "before the coin flip",
			repo:   &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true},
			params: validParams(1),
			code:   handler.CodeConflict,
			want:   "put-up opens once the first put-up is saved",
		},
		{
			name:   "on neither roster",
			repo:   &fakeRepository{teamMatch: openPutUpTeamMatch(testUserID)},
			params: validParams(1),
			code:   handler.CodePermissionDenied,
			want:   "only a player of either team",
		},
		{
			name:   "without the lock",
			repo:   &fakeRepository{teamMatch: openPutUpTeamMatch("someone-else"), isOnRoster: true},
			params: validParams(1),
			code:   handler.CodePutUpLockNotHeld,
			want:   "put-up lock ran out",
		},
		{
			name:   "a match already put up",
			repo:   &fakeRepository{teamMatch: openPutUpTeamMatch(testUserID), isOnRoster: true, playerMatches: putUpPlayerMatches(1)},
			params: validParams(1),
			code:   handler.CodeConflict,
			want:   "already put up",
		},
		{
			name: "a pick over the cap",
			repo: &fakeRepository{
				teamMatch:      openPutUpTeamMatch(testUserID),
				isOnRoster:     true,
				rosterPlayers:  []PutUpRosterPlayer{rosterPlayer("a", 7)},
				skillLevelUsed: 17,
			},
			params: validParams(1),
			code:   handler.CodeSkillLevelCapExceeded,
			want:   "home_player_id would take the team past the skill level cap",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(tt.repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

			_, err := svc.PutUpPlayerMatch(context.Background(), testUserID, testTeamMatchID, tt.params)
			wantAPIError(t, err, tt.code, tt.want)
			if slices.Contains(tt.repo.calls, "CreatePlayerMatch") {
				t.Fatalf("calls = %v, want no player match created", tt.repo.calls)
			}
		})
	}
}

func TestUpdateTeamMatchPutUpLock(t *testing.T) {
	t.Run("a player claims it", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: openPutUpTeamMatch(""), isOnRoster: true}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		if _, err := svc.UpdateTeamMatchPutUpLock(context.Background(), testUserID, testTeamMatchID); err != nil {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("someone else holds it", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: openPutUpTeamMatch("someone-else"), isOnRoster: true, lockErr: ErrPutUpLockHeld}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		_, err := svc.UpdateTeamMatchPutUpLock(context.Background(), testUserID, testTeamMatchID)
		wantAPIError(t, err, handler.CodePutUpLockHeld, "Someone else is putting up")
	})

	t.Run("not before the coin flip", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		_, err := svc.UpdateTeamMatchPutUpLock(context.Background(), testUserID, testTeamMatchID)
		wantAPIError(t, err, handler.CodeConflict, "put-up opens once the first put-up is saved")
		if slices.Contains(repo.calls, "UpdateTeamMatchPutUpLock") {
			t.Fatalf("calls = %v, want no claim", repo.calls)
		}
	})
}

func TestScorePlayerMatchResult(t *testing.T) {
	playerMatch := putUpPlayerMatches(1)[0] // home races to 3, away to 5
	tests := []struct {
		name   string
		result PlayerMatchResult
		want   PlayerMatchPoints
		errMsg string
	}{
		{"home shuts away out", PlayerMatchResult{HomeGames: 3, AwayGames: 0}, PlayerMatchPoints{HomePoints: 3}, ""},
		{"home wins, away on the hill", PlayerMatchResult{HomeGames: 3, AwayGames: 4}, PlayerMatchPoints{HomePoints: 2, AwayPoints: 1}, ""},
		{"home wins, away off the hill", PlayerMatchResult{HomeGames: 3, AwayGames: 2}, PlayerMatchPoints{HomePoints: 2}, ""},
		{"away wins, home on the hill", PlayerMatchResult{HomeGames: 2, AwayGames: 5}, PlayerMatchPoints{HomePoints: 1, AwayPoints: 2}, ""},
		{"nobody reached the race", PlayerMatchResult{HomeGames: 2, AwayGames: 4}, PlayerMatchPoints{}, "exactly one player must reach their race"},
		{"both reached the race", PlayerMatchResult{HomeGames: 3, AwayGames: 5}, PlayerMatchPoints{}, "exactly one player must reach their race"},
		{"past a race", PlayerMatchResult{HomeGames: 4, AwayGames: 1}, PlayerMatchPoints{}, "must not pass the races"},
		{"negative innings", PlayerMatchResult{HomeGames: 3, TotalInnings: -1}, PlayerMatchPoints{}, "must not be negative"},
		{"negative home innings", PlayerMatchResult{HomeGames: 3, HomeInnings: -1}, PlayerMatchPoints{}, "must not be negative"},
		{"negative away innings", PlayerMatchResult{HomeGames: 3, AwayInnings: -1}, PlayerMatchPoints{}, "must not be negative"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := scorePlayerMatchResult(playerMatch, tt.result)
			if tt.errMsg != "" {
				wantAPIError(t, err, handler.CodeValidationFailed, tt.errMsg)
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

// heldScorekeeper is a match scored by userID at version.
func heldScorekeeper(userID string, version int32) *Scorekeeper {
	return &Scorekeeper{MatchOrder: 1, ScorekeeperUserID: &userID, Version: &version}
}

func TestSubmitPlayerMatchResult(t *testing.T) {
	homeWin := PlayerMatchResult{HomeGames: 3, AwayGames: 2, TotalInnings: 12, HomeInnings: 7, AwayInnings: 6}

	t.Run("a player sends their team's result with its points", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "away-team", playerMatches: putUpPlayerMatches(1), scorekeeper: heldScorekeeper(testUserID, 2)}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		if _, err := svc.SubmitPlayerMatchResult(context.Background(), testUserID, testTeamMatchID, 1, 2, homeWin); err != nil {
			t.Fatalf("err = %v", err)
		}
		want := SubmitPlayerMatchResultServiceParams{
			TeamID: "away-team", MatchOrder: 1, Outcome: PlayerMatchOutcomePlayed, Result: homeWin,
			Points: PlayerMatchPoints{HomePoints: 2}, EnteredBy: testUserID,
		}
		if repo.submitted == nil || !reflect.DeepEqual(*repo.submitted, want) {
			t.Fatalf("submitted = %+v, want %+v", repo.submitted, want)
		}
	})

	t.Run("a SUPER_ADMIN bypasses the roster check and sends the home team's result", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: openPutUpTeamMatch(""), roleCodes: []string{"SUPER_ADMIN"}, playerMatches: putUpPlayerMatches(1), scorekeeper: heldScorekeeper(testUserID, 1)}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		if _, err := svc.SubmitPlayerMatchResult(context.Background(), testUserID, testTeamMatchID, 1, 1, homeWin); err != nil {
			t.Fatalf("err = %v", err)
		}
		if repo.submitted == nil || repo.submitted.TeamID != "home-team" {
			t.Fatalf("submitted = %+v, want team home-team", repo.submitted)
		}
	})

	tests := []struct {
		name       string
		repo       *fakeRepository
		matchOrder int
		code       handler.ErrorCode
		want       string
	}{
		{"match_order out of range", &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team"}, 0, handler.CodeValidationFailed, "match_order must be between 1 and 5"},
		{"on neither roster", &fakeRepository{teamMatch: openPutUpTeamMatch(""), playerMatches: putUpPlayerMatches(1)}, 1, handler.CodePermissionDenied, "only a player of either team"},
		{"not put up yet", &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team"}, 1, handler.CodeNotFound, "player match not found"},
		{"submission locked", &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team", playerMatches: putUpPlayerMatches(1), scorekeeper: heldScorekeeper(testUserID, 1), submitErr: ErrSubmissionLocked}, 1, handler.CodeSubmissionLocked, "results are locked"},
		{"nobody scores the match", &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team", playerMatches: putUpPlayerMatches(1)}, 1, handler.CodeScorekeeperNotHeld, "Nobody is scoring"},
		{"a teammate took over", &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team", playerMatches: putUpPlayerMatches(1), scorekeeper: heldScorekeeper("user-2", 2)}, 1, handler.CodeScorekeeperVersionStale, "took over"},
		{"stale version", &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team", playerMatches: putUpPlayerMatches(1), scorekeeper: heldScorekeeper(testUserID, 2)}, 1, handler.CodeScorekeeperVersionStale, "took over"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(tt.repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

			_, err := svc.SubmitPlayerMatchResult(context.Background(), testUserID, testTeamMatchID, tt.matchOrder, 1, homeWin)
			wantAPIError(t, err, tt.code, tt.want)
		})
	}
}
