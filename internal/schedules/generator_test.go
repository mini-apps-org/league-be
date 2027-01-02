package schedules

import (
	"fmt"
	"reflect"
	"testing"
)

func newGeneratorTeams(count int) []generatorTeam {
	teams := make([]generatorTeam, 0, count)
	for i := range count {
		teams = append(teams, generatorTeam{ID: fmt.Sprintf("team-%02d", i+1), VenueID: fmt.Sprintf("venue-%02d", i+1)})
	}
	return teams
}

func wantOneRowPerTeamPerWeek(t *testing.T, teams []generatorTeam, matches []plannedMatch, firstWeekNo, weekCount int) {
	t.Helper()
	rows := map[int]map[string]int{}
	byes := map[int]int{}
	for _, match := range matches {
		if rows[match.WeekNo] == nil {
			rows[match.WeekNo] = map[string]int{}
		}
		rows[match.WeekNo][match.HomeTeamID]++
		if match.isBye() {
			byes[match.WeekNo]++
			continue
		}
		rows[match.WeekNo][match.AwayTeamID]++
	}
	if len(rows) != weekCount {
		t.Fatalf("weeks = %d, want %d", len(rows), weekCount)
	}
	for weekNo := firstWeekNo; weekNo < firstWeekNo+weekCount; weekNo++ {
		for _, team := range teams {
			if got := rows[weekNo][team.ID]; got != 1 {
				t.Fatalf("week %d: %s has %d rows, want 1", weekNo, team.ID, got)
			}
		}
		if byes[weekNo] != len(teams)%2 {
			t.Fatalf("week %d: %d byes, want %d", weekNo, byes[weekNo], len(teams)%2)
		}
	}
}

func scoreOf(teams []generatorTeam, history, matches []plannedMatch) scheduleScore {
	planner := newSchedulePlanner(teams, history)
	for _, match := range matches {
		planner.record(match)
	}
	return planner.score()
}

// The limits the spec promises for a first schedule (F55 §5.1).
func TestGenerateMatchesFirstSchedule(t *testing.T) {
	for teamCount := 2; teamCount <= 16; teamCount++ {
		for weekCount := 10; weekCount <= 17; weekCount++ {
			t.Run(fmt.Sprintf("%d teams, %d weeks", teamCount, weekCount), func(t *testing.T) {
				teams := newGeneratorTeams(teamCount)
				matches := generateMatches(generatorParams{Teams: teams, FirstWeekNo: 1, WeekCount: weekCount, Seed: 1})

				wantOneRowPerTeamPerWeek(t, teams, matches, 1, weekCount)
				score := scoreOf(teams, nil, matches)
				if meetingSpread := score[2]; meetingSpread > 1 {
					t.Errorf("meetings per pair differ by %d, want at most 1", meetingSpread)
				}
				if byeSpread := score[3]; byeSpread > 1 {
					t.Errorf("byes per team differ by %d, want at most 1", byeSpread)
				}
				if balance := score[4]; balance > 2 {
					t.Errorf("home minus away reaches %d, want at most 2", balance)
				}
				if longRunNights := score[1]; teamCount <= 13 && longRunNights > 0 {
					t.Errorf("%d nights extend a run past 2, want none", longRunNights)
				}
			})
		}
	}
}

func TestGenerateMatchesKeepsHistory(t *testing.T) {
	const seasonWeeks = 16
	for _, playedWeeks := range []int{3, 6, 9} {
		for teamCount := 8; teamCount <= 11; teamCount++ {
			t.Run(fmt.Sprintf("%d weeks played, now %d teams", playedWeeks, teamCount), func(t *testing.T) {
				before := newGeneratorTeams(10)
				history := generateMatches(generatorParams{Teams: before, FirstWeekNo: 1, WeekCount: playedWeeks, Seed: 7})
				teams := newGeneratorTeams(teamCount)

				matches := generateMatches(generatorParams{
					Teams: teams, FirstWeekNo: playedWeeks + 1, WeekCount: seasonWeeks - playedWeeks, History: history, Seed: 7,
				})

				wantOneRowPerTeamPerWeek(t, teams, matches, playedWeeks+1, seasonWeeks-playedWeeks)
				score := scoreOf(teams, history, matches)
				if score[2] > 2 || score[3] > 1 || score[4] > 2 {
					t.Errorf("spreads: meetings %d (max 2), byes %d (max 1), home minus away %d (max 2)", score[2], score[3], score[4])
				}
			})
		}
	}
}

func TestGenerateMatchesIsRepeatable(t *testing.T) {
	params := generatorParams{Teams: newGeneratorTeams(9), FirstWeekNo: 1, WeekCount: 16, Seed: 42}
	first := generateMatches(params)
	if !reflect.DeepEqual(first, generateMatches(params)) {
		t.Error("the same seed gave two schedules")
	}
	params.Seed = 43
	if reflect.DeepEqual(first, generateMatches(params)) {
		t.Error("a new seed gave the same schedule, so \"Try another\" would do nothing")
	}
}

func TestGenerateMatchesTwoTeamsAlternateHome(t *testing.T) {
	matches := generateMatches(generatorParams{Teams: newGeneratorTeams(2), FirstWeekNo: 1, WeekCount: 16, Seed: 1})
	for i := 1; i < len(matches); i++ {
		if matches[i].HomeTeamID == matches[i-1].HomeTeamID {
			t.Fatalf("weeks %d and %d have the same home team", i, i+1)
		}
	}
}

func TestGenerateMatchesSpreadsAFullVenue(t *testing.T) {
	teams := newGeneratorTeams(8)
	for i := range 4 {
		teams[i].VenueID, teams[i].VenueCapacity = "shared", 2
	}
	matches := generateMatches(generatorParams{Teams: teams, FirstWeekNo: 1, WeekCount: 14, Seed: 1})

	hosted := map[int]int{}
	for _, match := range matches {
		if match.HomeTeamID <= "team-04" {
			hosted[match.WeekNo]++
		}
	}
	for weekNo, count := range hosted {
		if count > 2 {
			t.Errorf("week %d puts %d matches in a venue for 2", weekNo, count)
		}
	}
}

func TestGenerateMatchesNeedsTwoTeams(t *testing.T) {
	if matches := generateMatches(generatorParams{Teams: newGeneratorTeams(1), FirstWeekNo: 1, WeekCount: 10}); matches != nil {
		t.Errorf("matches = %v, want none", matches)
	}
}
