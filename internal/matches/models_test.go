package matches

import (
	"testing"
	"time"
)

func newPublishedDetail() TeamMatchDetail {
	publishedAt := time.Date(2026, 11, 11, 9, 30, 0, 0, time.UTC)
	totalInnings := int16(16)
	lagWinner := MatchSideHome
	return TeamMatchDetail{
		TeamMatch: TeamMatch{
			ID: "tm-1", Status: TeamMatchStatusPublished,
			HomePoints: 10, AwayPoints: 7, HomeBonusPoints: 1, AwayBonusPoints: 1,
			PublishedAt: &publishedAt,
		},
		PlayerMatches: []PlayerMatch{
			{
				ID: "pm-5", MatchOrder: 5, Status: PlayerMatchStatusPublished, Outcome: PlayerMatchOutcomePlayed,
				HomeGames: 4, AwayGames: 1, HomePoints: 2, AwayPoints: 1,
				TotalInnings: &totalInnings, LagWinnerSide: &lagWinner,
			},
			{ID: "pm-forfeit", MatchOrder: 4, Status: PlayerMatchStatusPublished, Outcome: PlayerMatchOutcomeForfeitAway, HomePoints: 2},
		},
	}
}

func TestNewTeamMatchResponsePublishedHasResult(t *testing.T) {
	response := newTeamMatchResponse(newPublishedDetail())

	if response.PublishedAt == nil || !response.PublishedAt.Equal(time.Date(2026, 11, 11, 9, 30, 0, 0, time.UTC)) {
		t.Fatalf("published_at = %v, want 2026-11-11T09:30:00Z", response.PublishedAt)
	}
	want := TeamMatchResultResponse{HomeSubtotal: 9, AwaySubtotal: 6, HomeBonus: 1, AwayBonus: 1, HomeTotal: 10, AwayTotal: 7}
	if response.Result == nil || *response.Result != want {
		t.Fatalf("result = %+v, want %+v", response.Result, want)
	}
	if response.Result.HomeTotal != response.Result.HomeSubtotal+response.Result.HomeBonus ||
		response.Result.AwayTotal != response.Result.AwaySubtotal+response.Result.AwayBonus {
		t.Fatalf("total is not subtotal + bonus: %+v", response.Result)
	}

	official := response.PlayerMatches[0].OfficialResult
	if official == nil {
		t.Fatal("official_result is nil on a published player match")
	}
	if official.HomeGames != 4 || official.AwayGames != 1 || official.HomePoints != 2 || official.AwayPoints != 1 {
		t.Fatalf("official_result = %+v", official)
	}
	if official.TotalInnings == nil || *official.TotalInnings != 16 || official.LagWinnerSide == nil || *official.LagWinnerSide != "HOME" {
		t.Fatalf("official_result innings/lag = %v/%v, want 16/HOME", official.TotalInnings, official.LagWinnerSide)
	}
}

// A forfeited match has no innings and no lag: both stay null, and the forfeiting side's
// points are what publish wrote (0).
func TestNewTeamMatchResponseForfeitOfficialResult(t *testing.T) {
	response := newTeamMatchResponse(newPublishedDetail())

	official := response.PlayerMatches[1].OfficialResult
	if official == nil {
		t.Fatal("official_result is nil on a published forfeit")
	}
	if official.TotalInnings != nil || official.LagWinnerSide != nil || official.AwayPoints != 0 || official.HomePoints != 2 {
		t.Fatalf("forfeit official_result = %+v", official)
	}
}

func TestNewTeamMatchResponseBeforePublishHasNoResult(t *testing.T) {
	detail := newPublishedDetail()
	detail.Status = TeamMatchStatusInProgress
	for i := range detail.PlayerMatches {
		detail.PlayerMatches[i].Status = PlayerMatchStatusInProgress
	}

	response := newTeamMatchResponse(detail)

	if response.Result != nil || response.PublishedAt != nil {
		t.Fatalf("result/published_at = %+v/%v, want nil before PUBLISHED", response.Result, response.PublishedAt)
	}
	for _, playerMatch := range response.PlayerMatches {
		if playerMatch.OfficialResult != nil {
			t.Fatalf("match %d official_result = %+v, want nil before PUBLISHED", playerMatch.MatchOrder, playerMatch.OfficialResult)
		}
	}
}
