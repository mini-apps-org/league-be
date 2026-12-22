package matches

import (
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
