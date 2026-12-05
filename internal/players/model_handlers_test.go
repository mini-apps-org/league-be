package players

import (
	"reflect"
	"testing"
	"time"
)

// The response mappers copy by field name, so a field renamed on only one side compiles
// and is silently served as its zero value. Filling every source field and checking every
// response field is set catches that before a client sees an empty member_id.
func TestResponsesCopyEveryField(t *testing.T) {
	tests := []struct {
		name string
		run  func() any
	}{
		{"PlayerResponse", func() any {
			var player Player
			fillEveryField(t, &player)
			var team PlayerTeam
			fillEveryField(t, &team)
			player.ActiveTeams = []PlayerTeam{team}
			return newPlayerResponse(player)
		}},
		{"PlayerTeamResponse", func() any {
			var team PlayerTeam
			fillEveryField(t, &team)
			return newPlayerResponse(Player{ActiveTeams: []PlayerTeam{team}}).ActiveTeams[0]
		}},
		{"PlayerSeasonStatsResponse", func() any {
			var stats PlayerSeasonStats
			fillEveryField(t, &stats)
			return newPlayerProfileResponse(PlayerProfile{Stats: stats}).Stats
		}},
		{"PlayerPastTeamResponse", func() any {
			var pastTeam PlayerPastTeam
			fillEveryField(t, &pastTeam)
			return newPlayerPastTeamResponse(pastTeam)
		}},
		{"PlayersSummaryResponse", func() any {
			var summary PlayersSummary
			fillEveryField(t, &summary)
			return newPlayersSummaryResponse(summary)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response := reflect.ValueOf(tt.run())
			for i := range response.NumField() {
				if response.Field(i).IsZero() {
					t.Errorf("%s.%s was not filled: no source field of that name and type",
						response.Type().Name(), response.Type().Field(i).Name)
				}
			}
		})
	}
}

func TestPlayerResponseHasAccountWithoutUserID(t *testing.T) {
	if newPlayerResponse(Player{}).HasAccount {
		t.Error("has_account is true for a player with no user_id")
	}
	if response := newPlayerResponse(Player{}); response.ActiveTeams == nil {
		t.Error("teams is nil; it must encode as []")
	}
}

func TestWinRateIsNullBeforeTheFirstMatch(t *testing.T) {
	if rate := newPlayerProfileResponse(PlayerProfile{}).Stats.WinRate; rate != nil {
		t.Errorf("win_rate = %v with no matches, want null", *rate)
	}
	stats := PlayerSeasonStats{MatchesPlayed: 4, MatchesWon: 3}
	if rate := newPlayerProfileResponse(PlayerProfile{Stats: stats}).Stats.WinRate; rate == nil || *rate != 0.75 {
		t.Errorf("win_rate = %v, want 0.75", rate)
	}
}

// fillEveryField gives each field of the struct target points at a non-zero value.
// Slices are left to the caller.
func fillEveryField(t *testing.T, target any) {
	t.Helper()
	value := reflect.ValueOf(target).Elem()
	for i := range value.NumField() {
		field := value.Field(i)
		switch field.Interface().(type) {
		case string:
			field.SetString("x")
		case *string:
			text := "x"
			field.Set(reflect.ValueOf(&text))
		case *int16:
			number := int16(2)
			field.Set(reflect.ValueOf(&number))
		case bool:
			field.SetBool(true)
		case int16, int32, int64:
			field.SetInt(1)
		case time.Time:
			field.Set(reflect.ValueOf(time.Unix(1, 0)))
		case []PlayerTeam:
		default:
			t.Fatalf("fillEveryField: add a case for %s.%s (%s)",
				value.Type().Name(), value.Type().Field(i).Name, field.Type())
		}
	}
}
