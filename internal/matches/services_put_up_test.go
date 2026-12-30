package matches

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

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

	t.Run("a league operator lists the team it names, without a roster", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch()}
		svc := NewService(repo, operatorPermissions, fakeTransactor{}, testLogger)

		if _, err := svc.ListPutUpCandidates(context.Background(), testUserID, testTeamMatchID, "away-team"); err != nil {
			t.Fatalf("err = %v", err)
		}
		wantCalls := []string{"GetTeamMatchByID", "ListPutUpRosterPlayersByTeamID", "GetPutUpSkillLevelUsedByTeamID"}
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
		wantCalls := []string{"GetTeamMatchByID", "HasRosterUserByTeamMatchID", "ListPutUpRosterPlayersByTeamID", "GetPutUpSkillLevelUsedByTeamID"}
		if !slices.Equal(repo.calls, wantCalls) {
			t.Fatalf("calls = %v, want %v", repo.calls, wantCalls)
		}
	})

	t.Run("a league operator without team_id bypasses the roster check", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch()}
		svc := NewService(repo, operatorPermissions, fakeTransactor{}, testLogger)

		if _, err := svc.ListPutUpCandidates(context.Background(), testUserID, testTeamMatchID, ""); err != nil {
			t.Fatalf("err = %v", err)
		}
		if !slices.Contains(repo.calls, "GetRosterTeamIDByTeamMatchID") {
			t.Fatalf("calls = %v, want the roster lookup with bypassRoster", repo.calls)
		}
	})

	tests := []struct {
		name string
		repo *fakeRepository
		// permissions default to a player's.
		permissions grantedPermissions
		teamID      string
		code        handler.ErrorCode
		want        string
		wantCalls   []string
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
			wantCalls: []string{"GetTeamMatchByID", "GetRosterTeamIDByTeamMatchID"},
		},
		{
			name:      "a player on neither roster naming a team",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch()},
			teamID:    "away-team",
			code:      handler.CodePermissionDenied,
			want:      "only a player of either team",
			wantCalls: []string{"GetTeamMatchByID", "HasRosterUserByTeamMatchID"},
		},
		{
			name:        "a league operator naming a team not in the team match",
			repo:        &fakeRepository{teamMatch: scheduledTeamMatch()},
			permissions: operatorPermissions,
			teamID:      "other-team",
			code:        handler.CodeValidationFailed,
			want:        "team_id must be the home or the away team",
			wantCalls:   []string{"GetTeamMatchByID"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			permissions := tt.permissions
			if permissions == nil {
				permissions = grantedPermissions{"match.read"}
			}
			svc := NewService(tt.repo, permissions, fakeTransactor{}, testLogger)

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
