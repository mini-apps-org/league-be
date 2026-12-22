package matches

import (
	"context"
	"slices"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

func TestCheckRackResults(t *testing.T) {
	make8 := common.Pointer("MAKE_8")
	rack := func(no int, winner MatchSide) RackResult {
		return RackResult{RackNo: no, BreakerSide: MatchSideHome, WinnerSide: winner, Outcome: make8}
	}
	tests := []struct {
		name    string
		result  PlayerMatchResult
		wantErr string
	}{
		{"no racks, as an older phone sends", PlayerMatchResult{HomeGames: 3}, ""},
		{"racks that add up to the games", PlayerMatchResult{HomeGames: 2, AwayGames: 1, RackResults: []RackResult{rack(1, MatchSideHome), rack(2, MatchSideAway), rack(3, MatchSideHome)}}, ""},
		{"racks that do not add up", PlayerMatchResult{HomeGames: 2, RackResults: []RackResult{rack(1, MatchSideHome)}}, "as many racks as its games"},
		{"racks out of order", PlayerMatchResult{HomeGames: 1, RackResults: []RackResult{rack(2, MatchSideHome)}}, "numbered from 1"},
		{"an unknown outcome", PlayerMatchResult{HomeGames: 1, RackResults: []RackResult{{RackNo: 1, BreakerSide: MatchSideHome, WinnerSide: MatchSideHome, Outcome: common.Pointer("POTTED")}}}, "outcome must be one of"},
		{"an unknown lag winner", PlayerMatchResult{HomeGames: 1, LagWinner: common.Pointer(MatchSide("LEFT"))}, "lag_winner_side"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkRackResults(tt.result)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			wantAPIError(t, err, handler.CodeValidationFailed, tt.wantErr)
		})
	}
}

func TestCanForfeit(t *testing.T) {
	// SL used 18 of 23: "a" (5) and "b" (4) played and fit, "c" (6) played and does not.
	players := []PutUpRosterPlayer{rosterPlayer("a", 5, 1), rosterPlayer("b", 4, 2), rosterPlayer("c", 6, 3)}
	tests := []struct {
		name     string
		players  []PutUpRosterPlayer
		declined []string
		want     bool
	}{
		{"a fresh player fits", append([]PutUpRosterPlayer{rosterPlayer("d", 3)}, players...), []string{"a", "b"}, false},
		{"replay players not asked yet", players, nil, false},
		{"one of two replay players declined", players, []string{"a"}, false},
		{"every replay player who fits declined", players, []string{"a", "b"}, true},
		{"nobody fits under the cap", []PutUpRosterPlayer{rosterPlayer("c", 6, 3)}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := canForfeit(tt.players, 18, 23, tt.declined); got != tt.want {
				t.Fatalf("canForfeit = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCanResetPlayerMatch(t *testing.T) {
	other := "user-2"
	scorekeepers := []Scorekeeper{
		{MatchOrder: 1, ScorekeeperUserID: &other},
		{MatchOrder: 2, ScorekeeperUserID: common.Pointer(testUserID)},
		{MatchOrder: 3},
	}
	tests := []struct {
		matchOrder int
		want       bool
	}{
		{1, false}, // a teammate scores it
		{2, true},  // the caller scores it
		{3, true},  // nobody claimed it
		{4, true},  // no row yet
	}
	for _, tt := range tests {
		if got := canResetPlayerMatch(scorekeepers, tt.matchOrder, testUserID); got != tt.want {
			t.Errorf("canResetPlayerMatch(match %d) = %v, want %v", tt.matchOrder, got, tt.want)
		}
	}
}

func TestResetPlayerMatch(t *testing.T) {
	// One team's result is enough to block a reset: resetting would leave that result behind.
	t.Run("refused once one team has sent its result", func(t *testing.T) {
		playerMatches := putUpPlayerMatches(1)
		playerMatches[0].IsAwayResultSubmitted = false
		repo := &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team", playerMatches: playerMatches}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		_, err := svc.ResetPlayerMatch(context.Background(), testUserID, testTeamMatchID, 1)
		wantAPIError(t, err, handler.CodePlayerMatchHasResult, "")
	})
}

func TestForfeitPlayerMatch(t *testing.T) {
	t.Run("a team that still has a fresh player cannot forfeit", func(t *testing.T) {
		repo := &fakeRepository{
			teamMatch:     openPutUpTeamMatch(testUserID),
			isOnRoster:    true,
			rosterPlayers: []PutUpRosterPlayer{rosterPlayer("a", 5)},
			playerMatches: putUpPlayerMatches(1),
		}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		_, err := svc.ForfeitPlayerMatch(context.Background(), testUserID, testTeamMatchID, ForfeitPlayerMatchServiceParams{
			MatchOrder: 2, ForfeitingSide: MatchSideAway, WinnerPlayerID: "a",
		})
		wantAPIError(t, err, handler.CodeForfeitNotAllowed, "still has a player")
	})

	t.Run("refused without the put-up lock", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: openPutUpTeamMatch("someone-else"), isOnRoster: true}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		_, err := svc.ForfeitPlayerMatch(context.Background(), testUserID, testTeamMatchID, ForfeitPlayerMatchServiceParams{
			MatchOrder: 1, ForfeitingSide: MatchSideAway, WinnerPlayerID: "a",
		})
		wantAPIError(t, err, handler.CodePutUpLockNotHeld, "")
	})
}

func TestPutUpPlayerMatchReplayPlayer(t *testing.T) {
	// Both teams' only player played Match 1, so each team is short of players.
	repo := func(requests []ReplayRequest) *fakeRepository {
		return &fakeRepository{
			teamMatch:      openPutUpTeamMatch(testUserID),
			isOnRoster:     true,
			rosterPlayers:  []PutUpRosterPlayer{rosterPlayer("a", 5, 1)},
			playerMatches:  putUpPlayerMatches(1),
			replayRequests: requests,
		}
	}
	params := PutUpPlayerMatchServiceParams{MatchOrder: 2, HomePlayerID: "a", AwayPlayerID: "a"}

	t.Run("refused while the player has not agreed", func(t *testing.T) {
		pending := []ReplayRequest{{ID: "r1", MatchOrder: 2, PlayerID: "a", Status: ReplayRequestStatusDeclined}}
		svc := NewService(repo(pending), grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		_, err := svc.PutUpPlayerMatch(context.Background(), testUserID, testTeamMatchID, params)
		wantAPIError(t, err, handler.CodeReplayNotAgreed, "")
	})

	t.Run("an agreement for another match does not count", func(t *testing.T) {
		otherMatch := []ReplayRequest{{ID: "r1", MatchOrder: 3, PlayerID: "a", Status: ReplayRequestStatusAgreed}}
		svc := NewService(repo(otherMatch), grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		_, err := svc.PutUpPlayerMatch(context.Background(), testUserID, testTeamMatchID, params)
		wantAPIError(t, err, handler.CodeReplayNotAgreed, "")
	})

	t.Run("accepted once they agreed for this match", func(t *testing.T) {
		agreed := []ReplayRequest{{ID: "r1", MatchOrder: 2, PlayerID: "a", Status: ReplayRequestStatusAgreed}}
		fake := repo(agreed)
		svc := NewService(fake, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		if _, err := svc.PutUpPlayerMatch(context.Background(), testUserID, testTeamMatchID, params); err != nil {
			t.Fatalf("err = %v", err)
		}
		if fake.created == nil {
			t.Fatal("the player match was not created")
		}
	})
}

func TestReplayRequestsPerPlayer(t *testing.T) {
	requests := []ReplayRequest{
		{ID: "r1", MatchOrder: 5, PlayerID: "a", Status: ReplayRequestStatusDeclined},
		{ID: "r2", MatchOrder: 5, PlayerID: "b", Status: ReplayRequestStatusAgreed},
		{ID: "r3", MatchOrder: 4, PlayerID: "c", Status: ReplayRequestStatusDeclined},
	}

	// b's answer did not erase a's decline, and Match 4's decline stays with Match 4.
	if got := declinedReplayPlayerIDs(requests, 5); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("declined for Match 5 = %v, want [a]", got)
	}
	if !isReplayAgreed(requests, 5, "b") || isReplayAgreed(requests, 4, "b") {
		t.Fatal("b agreed to Match 5 only")
	}
}

func TestUpsertReplayRequest(t *testing.T) {
	repo := &fakeRepository{teamMatch: openPutUpTeamMatch(testUserID), isOnRoster: true}
	svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

	_, err := svc.UpsertReplayRequest(context.Background(), testUserID, testTeamMatchID, UpsertReplayRequestServiceParams{
		MatchOrder: 2, PlayerID: "a", Status: ReplayRequestStatus("PENDING"),
	})
	wantAPIError(t, err, handler.CodeValidationFailed, "AGREED or DECLINED")
}
