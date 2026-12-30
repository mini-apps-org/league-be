package matches

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// fakeScorecardRepository adds the scorecard calls to fakeRepository.
type fakeScorecardRepository struct {
	*fakeRepository
	// submissions is what ListSubmissionsByTeamMatchID returns; UpdateSubmissionSubmittedAt
	// marks the team's as submitted.
	submissions []TeamMatchSubmission
	// sent is each team's sent player matches, by team ID.
	sent          map[string][]SubmissionPlayerMatch
	bonus         *TeamMatchBonusPoints // what UpdateTeamMatchVerification saved
	chosenTeamIDs map[int]string        // what UpdatePlayerMatchesPublished copied from
}

func (f *fakeScorecardRepository) ListSubmissionsByTeamMatchID(context.Context, string) ([]TeamMatchSubmission, error) {
	f.calls = append(f.calls, "ListSubmissionsByTeamMatchID")
	return slices.Clone(f.submissions), nil
}

func (f *fakeScorecardRepository) ListSubmissionPlayerMatchesByTeamID(_ context.Context, _, teamID string) ([]SubmissionPlayerMatch, error) {
	f.calls = append(f.calls, "ListSubmissionPlayerMatchesByTeamID")
	return f.sent[teamID], nil
}

func (f *fakeScorecardRepository) UpdateSubmissionSubmittedAt(_ context.Context, _, teamID, userID string) error {
	f.calls = append(f.calls, "UpdateSubmissionSubmittedAt")
	now := time.Now()
	for i := range f.submissions {
		if f.submissions[i].TeamID == teamID {
			f.submissions[i].SubmittedBy, f.submissions[i].SubmittedAt = &userID, &now
			return nil
		}
	}
	f.submissions = append(f.submissions, TeamMatchSubmission{TeamID: teamID, SubmittedBy: &userID, SubmittedAt: &now})
	return nil
}

func (f *fakeScorecardRepository) UpdateTeamMatchVerification(_ context.Context, _ string, bonus TeamMatchBonusPoints) error {
	f.calls = append(f.calls, "UpdateTeamMatchVerification")
	f.bonus = &bonus
	f.teamMatch.Status = TeamMatchStatusPendingVerification
	return nil
}

func (f *fakeScorecardRepository) UpdatePlayerMatchesPublished(_ context.Context, _ string, chosenTeamIDs map[int]string) error {
	f.calls = append(f.calls, "UpdatePlayerMatchesPublished")
	f.chosenTeamIDs = chosenTeamIDs
	return nil
}

func (f *fakeScorecardRepository) UpdateTeamMatchPublished(context.Context, string) error {
	f.calls = append(f.calls, "UpdateTeamMatchPublished")
	f.teamMatch.Status = TeamMatchStatusPublished
	return nil
}

// scorecard is a team's Match 1 to 5, all won 3-2 by home; change edits one.
func scorecard(change func(playerMatch *SubmissionPlayerMatch)) []SubmissionPlayerMatch {
	playerMatches := make([]SubmissionPlayerMatch, 0, playerMatchesPerTeamMatch)
	for order := int16(1); order <= playerMatchesPerTeamMatch; order++ {
		playerMatch := SubmissionPlayerMatch{
			ID: "sent-" + string(rune('0'+order)), MatchOrder: order, Outcome: PlayerMatchOutcomePlayed,
			HomeGames: 3, AwayGames: 2, HomePoints: 2, AwayPoints: 1,
			TotalInnings: common.Pointer[int16](12), LagWinnerSide: common.Pointer(MatchSideHome),
			UpdatedAt: time.Now(),
		}
		if change != nil {
			change(&playerMatch)
		}
		playerMatches = append(playerMatches, playerMatch)
	}
	return playerMatches
}

func onMatch(order int16, change func(playerMatch *SubmissionPlayerMatch)) func(*SubmissionPlayerMatch) {
	return func(playerMatch *SubmissionPlayerMatch) {
		if playerMatch.MatchOrder == order {
			change(playerMatch)
		}
	}
}

func submittedSubmission(teamID string) TeamMatchSubmission {
	at := time.Now()
	return TeamMatchSubmission{TeamID: teamID, SubmittedAt: &at}
}

func newScorecardService(repo *fakeScorecardRepository, permissions grantedPermissions) Service {
	return NewService(repo, permissions, fakeTransactor{}, testLogger)
}

var playerPermissions = grantedPermissions{"match.update"}

func TestDifferingMatchOrders(t *testing.T) {
	tests := []struct {
		name string
		away []SubmissionPlayerMatch
		want []int
	}{
		{"same scores; ids, senders and times differ", scorecard(func(playerMatch *SubmissionPlayerMatch) {
			playerMatch.ID, playerMatch.EnteredBy, playerMatch.UpdatedAt = "other", common.Pointer("user-2"), time.Time{}
		}), []int{}},
		{"a time-out differs", scorecard(onMatch(3, func(playerMatch *SubmissionPlayerMatch) { playerMatch.AwayTimeouts = 1 })), []int{3}},
		{"total innings missing on one side", scorecard(onMatch(2, func(playerMatch *SubmissionPlayerMatch) { playerMatch.TotalInnings = nil })), []int{2}},
		{"the LAG winner differs", scorecard(onMatch(5, func(playerMatch *SubmissionPlayerMatch) {
			playerMatch.LagWinnerSide = common.Pointer(MatchSideAway)
		})), []int{5}},
		{"the outcome differs", scorecard(onMatch(1, func(playerMatch *SubmissionPlayerMatch) { playerMatch.Outcome = PlayerMatchOutcomeForfeitAway })), []int{1}},
		{"one side lacks matches", scorecard(nil)[:3], []int{4, 5}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := differingMatchOrders(scorecard(nil), tt.away); !slices.Equal(got, tt.want) {
				t.Fatalf("differing = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSubmitTeamMatchSubmission(t *testing.T) {
	t.Run("the first team submits and waits for the other team", func(t *testing.T) {
		repo := &fakeScorecardRepository{
			fakeRepository: &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team"},
			sent:           map[string][]SubmissionPlayerMatch{"home-team": scorecard(nil)},
			submissions:    []TeamMatchSubmission{{TeamID: "home-team"}, {TeamID: "away-team"}},
		}

		scorecards, err := newScorecardService(repo, playerPermissions).SubmitTeamMatchSubmission(context.Background(), testUserID, testTeamMatchID)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if repo.bonus != nil || repo.teamMatch.Status != TeamMatchStatusInProgress {
			t.Fatalf("verified with bonus %+v, status %s; want still IN_PROGRESS", repo.bonus, repo.teamMatch.Status)
		}
		if scorecards.Home == nil || !scorecards.Home.isSubmitted() || scorecards.Away != nil || scorecards.DifferingMatchOrders != nil {
			t.Fatalf("scorecards = %+v, want only the home team's, submitted, with no comparison", scorecards)
		}
	})

	t.Run("a league operator on neither roster submits the home team's", func(t *testing.T) {
		repo := &fakeScorecardRepository{
			fakeRepository: &fakeRepository{teamMatch: openPutUpTeamMatch("")},
			sent:           map[string][]SubmissionPlayerMatch{"home-team": scorecard(nil)},
			submissions:    []TeamMatchSubmission{{TeamID: "home-team"}, {TeamID: "away-team"}},
		}

		if _, err := newScorecardService(repo, operatorPermissions).SubmitTeamMatchSubmission(context.Background(), testUserID, testTeamMatchID); err != nil {
			t.Fatalf("err = %v", err)
		}
		if !repo.submissions[0].isSubmitted() || repo.submissions[1].isSubmitted() {
			t.Fatalf("submissions = %+v, want only the home team's submitted", repo.submissions)
		}
	})

	for _, tt := range []struct {
		name      string
		away      []SubmissionPlayerMatch
		wantBonus TeamMatchBonusPoints
		wantDiff  []int
	}{
		{"the second team submits a matching scorecard: +1 each", scorecard(nil), TeamMatchBonusPoints{HomeBonusPoints: 1, AwayBonusPoints: 1}, []int{}},
		{"the second team submits a different scorecard: no bonus", scorecard(onMatch(2, func(playerMatch *SubmissionPlayerMatch) {
			playerMatch.HomeDefShots = 2
		})), TeamMatchBonusPoints{}, []int{2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeScorecardRepository{
				fakeRepository: &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "away-team"},
				sent:           map[string][]SubmissionPlayerMatch{"home-team": scorecard(nil), "away-team": tt.away},
				submissions:    []TeamMatchSubmission{submittedSubmission("home-team"), {TeamID: "away-team"}},
			}

			scorecards, err := newScorecardService(repo, playerPermissions).SubmitTeamMatchSubmission(context.Background(), testUserID, testTeamMatchID)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if repo.bonus == nil || *repo.bonus != tt.wantBonus {
				t.Fatalf("bonus = %+v, want %+v", repo.bonus, tt.wantBonus)
			}
			if scorecards.Home == nil || scorecards.Away == nil || !slices.Equal(scorecards.DifferingMatchOrders, tt.wantDiff) {
				t.Fatalf("scorecards = %+v, want both with differing %v", scorecards, tt.wantDiff)
			}
		})
	}

	pending := openPutUpTeamMatch("")
	pending.Status = TeamMatchStatusPendingVerification
	tests := []struct {
		name string
		repo *fakeScorecardRepository
		code handler.ErrorCode
		want string
	}{
		{"on neither roster", &fakeScorecardRepository{fakeRepository: &fakeRepository{teamMatch: openPutUpTeamMatch("")}}, handler.CodePermissionDenied, "only a player of either team"},
		{"a player match is missing", &fakeScorecardRepository{
			fakeRepository: &fakeRepository{teamMatch: openPutUpTeamMatch(""), rosterTeamID: "home-team"},
			sent:           map[string][]SubmissionPlayerMatch{"home-team": scorecard(nil)[:4]},
		}, handler.CodeConflict, "all 5 player matches"},
		{"both scorecards are already in", &fakeScorecardRepository{
			fakeRepository: &fakeRepository{teamMatch: pending, rosterTeamID: "home-team"},
		}, handler.CodeConflict, "IN_PROGRESS"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newScorecardService(tt.repo, playerPermissions).SubmitTeamMatchSubmission(context.Background(), testUserID, testTeamMatchID)
			wantAPIError(t, err, tt.code, tt.want)
			if slices.Contains(tt.repo.calls, "UpdateSubmissionSubmittedAt") {
				t.Fatalf("submitted although refused: calls %v", tt.repo.calls)
			}
		})
	}
}

func TestGetTeamMatchScorecardsVisibility(t *testing.T) {
	both := []TeamMatchSubmission{submittedSubmission("home-team"), {TeamID: "away-team"}}
	sent := map[string][]SubmissionPlayerMatch{"home-team": scorecard(nil), "away-team": scorecard(nil)}
	tests := []struct {
		name         string
		status       TeamMatchStatus
		rosterTeamID string
		permissions  grantedPermissions
		wantHome     bool
		wantAway     bool
	}{
		{"before both are in, a player reads only their own team's", TeamMatchStatusInProgress, "away-team", playerPermissions, false, true},
		{"once both are in, a player reads both", TeamMatchStatusPendingVerification, "away-team", playerPermissions, true, true},
		{"a league operator reads both at any time", TeamMatchStatusInProgress, "", operatorPermissions, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			teamMatch := openPutUpTeamMatch("")
			teamMatch.Status = tt.status
			repo := &fakeScorecardRepository{
				fakeRepository: &fakeRepository{teamMatch: teamMatch, rosterTeamID: tt.rosterTeamID},
				submissions:    both,
				sent:           sent,
			}

			scorecards, err := newScorecardService(repo, tt.permissions).GetTeamMatchScorecards(context.Background(), testUserID, testTeamMatchID)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if (scorecards.Home != nil) != tt.wantHome || (scorecards.Away != nil) != tt.wantAway {
				t.Fatalf("home %v, away %v; want home %v, away %v", scorecards.Home != nil, scorecards.Away != nil, tt.wantHome, tt.wantAway)
			}
			if (scorecards.DifferingMatchOrders != nil) != (tt.status == TeamMatchStatusPendingVerification) {
				t.Fatalf("differing = %v, want a comparison only once both are in", scorecards.DifferingMatchOrders)
			}
		})
	}
}

func TestPublishTeamMatch(t *testing.T) {
	pendingTeamMatch := func() *TeamMatch {
		teamMatch := openPutUpTeamMatch("")
		teamMatch.Status = TeamMatchStatusPendingVerification
		return teamMatch
	}
	differOnMatch2 := map[string][]SubmissionPlayerMatch{
		"home-team": scorecard(nil),
		"away-team": scorecard(onMatch(2, func(playerMatch *SubmissionPlayerMatch) {
			playerMatch.HomeGames, playerMatch.AwayGames, playerMatch.HomePoints, playerMatch.AwayPoints = 1, 5, 0, 2
		})),
	}
	scorecardRepo := func(teamMatch *TeamMatch, sent map[string][]SubmissionPlayerMatch) *fakeScorecardRepository {
		return &fakeScorecardRepository{fakeRepository: &fakeRepository{teamMatch: teamMatch}, sent: sent}
	}

	t.Run("the operator's pick wins where the scorecards differ, home elsewhere", func(t *testing.T) {
		repo := scorecardRepo(pendingTeamMatch(), differOnMatch2)

		detail, err := newScorecardService(repo, operatorPermissions).PublishTeamMatch(context.Background(), testUserID, testTeamMatchID, []ChosenSubmission{{MatchOrder: 2, Side: MatchSideAway}})
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		want := map[int]string{1: "home-team", 2: "away-team", 3: "home-team", 4: "home-team", 5: "home-team"}
		if len(repo.chosenTeamIDs) != len(want) {
			t.Fatalf("chosen = %v, want %v", repo.chosenTeamIDs, want)
		}
		for order, teamID := range want {
			if repo.chosenTeamIDs[order] != teamID {
				t.Fatalf("chosen = %v, want %v", repo.chosenTeamIDs, want)
			}
		}
		if detail.Status != TeamMatchStatusPublished || !slices.Contains(repo.calls, "UpdateTeamMatchPublished") {
			t.Fatalf("status %s, calls %v; want PUBLISHED", detail.Status, repo.calls)
		}
	})

	tests := []struct {
		name        string
		permissions grantedPermissions
		repo        *fakeScorecardRepository
		chosen      []ChosenSubmission
		code        handler.ErrorCode
		want        string
	}{
		{"not a league operator", playerPermissions, scorecardRepo(pendingTeamMatch(), differOnMatch2), []ChosenSubmission{{2, MatchSideAway}}, handler.CodePermissionDenied, "league operator"},
		{"not pending verification", operatorPermissions, scorecardRepo(openPutUpTeamMatch(""), nil), nil, handler.CodeConflict, "PENDING_VERIFICATION"},
		{"a differing match has no pick", operatorPermissions, scorecardRepo(pendingTeamMatch(), differOnMatch2), nil, handler.CodeConflict, "differ on match 2"},
		{"an unknown side", operatorPermissions, scorecardRepo(pendingTeamMatch(), nil), []ChosenSubmission{{2, "BOTH"}}, handler.CodeValidationFailed, "side must be one of"},
		{"a match chosen twice", operatorPermissions, scorecardRepo(pendingTeamMatch(), nil), []ChosenSubmission{{2, MatchSideHome}, {2, MatchSideAway}}, handler.CodeValidationFailed, "chosen twice"},
		{"a match_order out of range", operatorPermissions, scorecardRepo(pendingTeamMatch(), nil), []ChosenSubmission{{6, MatchSideHome}}, handler.CodeValidationFailed, "between 1 and 5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newScorecardService(tt.repo, tt.permissions).PublishTeamMatch(context.Background(), testUserID, testTeamMatchID, tt.chosen)
			wantAPIError(t, err, tt.code, tt.want)
			if tt.repo.chosenTeamIDs != nil {
				t.Fatalf("published although refused: %v", tt.repo.chosenTeamIDs)
			}
		})
	}
}
