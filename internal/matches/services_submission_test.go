package matches

import (
	"context"
	"reflect"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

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
