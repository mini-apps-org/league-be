package schedules

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// newTestSeason is a published season of Tuesdays from 12 January 2027 at 19:30, with every week
// dated today or earlier played.
func newTestSeason(t *testing.T, teamCount, nightCount int, today string) seasonState {
	t.Helper()
	season := seasonState{
		Division: SchedulingDivision{
			ID: "division", PlayDay: common.Pointer[int16](2), StartTime: common.Pointer("19:30"),
			SessionStartsOn: mustDate(t, "2027-01-11"), SessionEndsOn: mustDate(t, "2027-05-30"),
		},
		Schedule: DivisionSchedule{
			DivisionID: "division", Status: ScheduleStatusPublished, FirstPlayDate: mustDate(t, "2027-01-12"),
			NightCount: int16(nightCount), PlayDay: 2, StartTime: "19:30", Seed: 1, Version: 2,
		},
		NoPlayReasons: map[time.Time]string{},
		Location:      mustSaigon(t),
		Today:         mustDate(t, today),
	}
	teams := newGeneratorTeams(teamCount)
	for _, team := range teams {
		season.Teams = append(season.Teams, newTestSeasonTeam(team.ID))
	}

	nights := buildCalendar(season.Schedule.FirstPlayDate, 1, nightCount, nil)
	season.Weeks = newScheduleWeeks(nights)
	starts, err := getStartsByWeekNo(nights, "19:30", season.Location)
	if err != nil {
		t.Fatal(err)
	}
	for index, plan := range generateMatches(generatorParams{Teams: teams, FirstWeekNo: 1, WeekCount: nightCount, Seed: 1}) {
		start := starts[plan.WeekNo]
		match := ScheduleMatch{ID: fmt.Sprintf("match-%03d", index), WeekNo: int16(plan.WeekNo), Status: MatchStatusBye, ScheduledAt: start}
		home, _ := season.findTeam(plan.HomeTeamID)
		match.setHomeTeam(home)
		if !plan.isBye() {
			away, _ := season.findTeam(plan.AwayTeamID)
			match.setAwayTeam(away)
			match.setVenue(home.venue())
			match.Status, match.OriginalScheduledAt = MatchStatusScheduled, &start
			if !localDate(start, season.Location).After(season.Today) {
				match.Status = MatchStatusPublished
			}
		}
		season.Matches = append(season.Matches, match)
	}
	return season
}

func newTestSeasonTeam(id string) SeasonTeam {
	return SeasonTeam{ID: id, Code: id, Name: id, Status: TeamStatusActive, VenueID: common.Pointer("venue of " + id), VenueName: common.Pointer("venue")}
}

func mustPlan(t *testing.T, season seasonState, change SeasonChange) *seasonPlan {
	t.Helper()
	plan, err := planSeasonChange(season, change, nil)
	if err != nil {
		t.Fatalf("plan %+v: %v", change, err)
	}
	return plan
}

func wantSoundSeason(t *testing.T, season seasonState, plan seasonPlan) {
	t.Helper()
	for _, issue := range findPlanIssues(season, plan, nil) {
		if issue.Severity == IssueSeverityBlocking {
			t.Errorf("issue after the change: %+v", issue)
		}
	}
}

func matchIDs(matches []ScheduleMatch, weekNo int) []string {
	ids := []string{}
	for _, match := range matches {
		if int(match.WeekNo) == weekNo {
			ids = append(ids, match.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func TestRebuildKeepsPlayedWeeks(t *testing.T) {
	season := newTestSeason(t, 10, 16, "2027-02-16") // week 6 is today
	season.NoPlayReasons[mustDate(t, "2027-03-02")] = "Holiday"

	plan := mustPlan(t, season, SeasonChange{Kind: SeasonChangeRebuild, NightCount: 15, Seed: 9})

	if plan.KeptWeekNo != 6 {
		t.Fatalf("kept through week %d, want 6", plan.KeptWeekNo)
	}
	for _, change := range plan.Changes {
		if (change.Before != nil && change.Before.WeekNo <= 6) || (change.After != nil && change.After.WeekNo <= 6) {
			t.Errorf("a kept week changed: %+v", change)
		}
	}
	if len(plan.Matches) != 15*5 || len(plan.Weeks) != 16 {
		t.Errorf("%d matches and %d nights, want 75 and 16 (one no-play)", len(plan.Matches), len(plan.Weeks))
	}
	wantSoundSeason(t, season, *plan)
}

func TestRebuildWithTheSameResultChangesNothing(t *testing.T) {
	season := newTestSeason(t, 9, 16, "2027-01-01")
	plan := mustPlan(t, season, SeasonChange{Kind: SeasonChangeRebuild, NightCount: 16, Seed: 1})
	if len(plan.Changes) != 0 {
		t.Errorf("%d rows change, want none: an identical match keeps its row", len(plan.Changes))
	}
}

func TestRebuildKeepsWeeksBeforeAStartedMatch(t *testing.T) {
	season := newTestSeason(t, 4, 6, "2027-01-01")
	index := slices.IndexFunc(season.Matches, func(match ScheduleMatch) bool { return match.WeekNo == 3 })
	season.Matches[index].Status = "IN_PROGRESS"

	if plan := mustPlan(t, season, SeasonChange{Kind: SeasonChangeRebuild, NightCount: 6, Seed: 5}); plan.KeptWeekNo != 3 {
		t.Errorf("kept through week %d, want 3", plan.KeptWeekNo)
	}
	if _, err := planSeasonChange(season, SeasonChange{Kind: SeasonChangeRebuild, NightCount: 2, Seed: 5}, nil); err == nil {
		t.Error("a rebuild may not drop kept weeks")
	}
}

// A no-play night that has passed stays closed even when it was taken off the list since.
func TestRebuildNeverUsesAPastDate(t *testing.T) {
	season := newTestSeason(t, 4, 6, "2027-01-01")
	for index := range season.Weeks[2:] {
		season.Weeks[index+2].PlayDate = season.Weeks[index+2].PlayDate.AddDate(0, 0, 7)
	}
	season.Weeks = slices.Insert(season.Weeks, 2, ScheduleWeek{Kind: WeekKindNoPlay, PlayDate: mustDate(t, "2027-01-26")})
	season.Today = mustDate(t, "2027-01-28")

	plan := mustPlan(t, season, SeasonChange{Kind: SeasonChangeRebuild, NightCount: 6, Seed: 5})
	if plan.KeptWeekNo != 2 {
		t.Fatalf("kept through week %d, want 2", plan.KeptWeekNo)
	}
	if next := plan.Weeks[3]; next.WeekNo == nil || *next.WeekNo != 3 || !next.PlayDate.Equal(mustDate(t, "2027-02-02")) {
		t.Errorf("week after the kept ones = %+v, want week 3 on 2 February", next)
	}
}

func TestRebuildReportsAMakeupOnANewNight(t *testing.T) {
	season := newTestSeason(t, 4, 6, "2027-01-19")
	index := slices.IndexFunc(season.Matches, func(match ScheduleMatch) bool { return match.WeekNo == 2 })
	makeup := &season.Matches[index]
	makeup.Status, makeup.ScheduledAt = MatchStatusScheduled, makeup.ScheduledAt.AddDate(0, 0, 14)

	plan := mustPlan(t, season, SeasonChange{Kind: SeasonChangeRebuild, NightCount: 6, Seed: 5})
	if !slices.Contains(issueCodes(findPlanIssues(season, *plan, nil)), IssueTeamClash) {
		t.Error("the make-up falls on its teams' new night, so the preview must show TEAM_CLASH")
	}
}

func TestTeamLeaveWithByes(t *testing.T) {
	season := newTestSeason(t, 10, 16, "2027-02-16")
	plan := mustPlan(t, season, SeasonChange{Kind: SeasonChangeTeamLeave, TeamID: "team-03", Mode: SeasonChangeModeByes})

	if len(plan.Changes) != 10 {
		t.Fatalf("%d rows change, want one for each of the 10 weeks left", len(plan.Changes))
	}
	for _, change := range plan.Changes {
		if change.Before == nil || change.After == nil || change.Before.ID != change.After.ID || !change.After.isBye() ||
			change.After.Status != MatchStatusBye || change.After.VenueID != nil || change.After.HomeTeamID == "team-03" {
			t.Errorf("change = %+v, want the opponent's bye in the same row", change)
		}
	}
	if !slices.Equal(plan.AllowedModes, []SeasonChangeMode{SeasonChangeModeByes, SeasonChangeModeRebuild}) {
		t.Errorf("allowed modes = %v", plan.AllowedModes)
	}
	wantSoundSeason(t, season, *plan)
}

func TestTeamLeaveNeedsARebuildWhenWeeksHaveByes(t *testing.T) {
	season := newTestSeason(t, 9, 16, "2027-02-16")
	leave := SeasonChange{Kind: SeasonChangeTeamLeave, TeamID: "team-03", Mode: SeasonChangeModeByes, Seed: 4}
	if _, err := planSeasonChange(season, leave, nil); !errors.Is(err, ErrRebuildRequired) {
		t.Fatalf("error = %v, want ErrRebuildRequired", err)
	}

	leave.Mode = SeasonChangeModeRebuild
	plan := mustPlan(t, season, leave)
	for _, match := range plan.Matches {
		if match.WeekNo > 6 && slices.Contains(match.teamIDs(), "team-03") {
			t.Errorf("the team that left still plays in week %d", match.WeekNo)
		}
	}
	if !slices.Equal(plan.AllowedModes, []SeasonChangeMode{SeasonChangeModeRebuild}) {
		t.Errorf("allowed modes = %v, want REBUILD only", plan.AllowedModes)
	}
	wantSoundSeason(t, season, *plan)
}

func TestTeamJoinFillsByes(t *testing.T) {
	season := newTestSeason(t, 9, 16, "2027-02-16")
	season.Teams = append(season.Teams, newTestSeasonTeam("team-late"))
	join := SeasonChange{Kind: SeasonChangeTeamJoin, TeamID: "team-late", Mode: SeasonChangeModeFillByes}

	plan := mustPlan(t, season, join)
	if len(plan.Changes) != 10 {
		t.Fatalf("%d rows change, want one for each of the 10 weeks left", len(plan.Changes))
	}
	for _, change := range plan.Changes {
		after := change.After
		if after.isBye() || after.Status != MatchStatusScheduled || !slices.Contains(after.teamIDs(), "team-late") ||
			*after.VenueID != "venue of "+after.HomeTeamID || after.OriginalScheduledAt == nil {
			t.Errorf("week %d: %+v, want the late team's match in place of the bye", after.WeekNo, after)
		}
	}
	wantSoundSeason(t, season, *plan)
	for _, issue := range findPlanIssues(season, *plan, nil) {
		if (issue.Code == IssueLongRun || issue.Code == IssueHomeAwayUneven) && slices.Contains(issue.TeamIDs, "team-late") {
			t.Errorf("the late team's sides are uneven: %+v", issue)
		}
	}

	if again, err := planSeasonChange(season, SeasonChange{Kind: SeasonChangeTeamJoin, TeamID: "team-01", Mode: SeasonChangeModeFillByes}, nil); err == nil {
		t.Errorf("a team already playing joined again: %+v", again.Changes)
	}
}

func TestTeamJoinNeedsARebuildWithoutByes(t *testing.T) {
	season := newTestSeason(t, 10, 16, "2027-02-16")
	season.Teams = append(season.Teams, newTestSeasonTeam("team-late"))
	join := SeasonChange{Kind: SeasonChangeTeamJoin, TeamID: "team-late", Mode: SeasonChangeModeFillByes}
	if _, err := planSeasonChange(season, join, nil); !errors.Is(err, ErrRebuildRequired) {
		t.Fatalf("error = %v, want ErrRebuildRequired", err)
	}
	join.Mode = SeasonChangeModeRebuild
	plan := mustPlan(t, season, join)
	wantSoundSeason(t, season, *plan)
	if len(matchIDs(plan.Matches, 7)) != 6 {
		t.Errorf("week 7 has %d rows, want 5 matches and a bye", len(matchIDs(plan.Matches, 7)))
	}
}

// A team added to the division waits for TEAM_JOIN; a rebuild for another reason leaves it out.
func TestRebuildLeavesOutATeamThatHasNotJoined(t *testing.T) {
	season := newTestSeason(t, 4, 6, "2027-01-01")
	season.Teams = append(season.Teams, newTestSeasonTeam("team-late"))
	plan := mustPlan(t, season, SeasonChange{Kind: SeasonChangeRebuild, NightCount: 6, Seed: 5})
	for _, match := range plan.Matches {
		if slices.Contains(match.teamIDs(), "team-late") {
			t.Fatal("the team was scheduled without joining")
		}
	}
}

func TestTeamVenueMovesHomeMatchesToCome(t *testing.T) {
	season := newTestSeason(t, 10, 16, "2027-02-16")
	venue := &ScheduleVenue{ID: "new venue", Name: "New"}
	plan, err := planSeasonChange(season, SeasonChange{Kind: SeasonChangeTeamVenue, TeamID: "team-03", VenueID: venue.ID}, venue)
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, match := range season.Matches {
		if match.HomeTeamID == "team-03" && match.WeekNo > 6 {
			want++
		}
	}
	if len(plan.Changes) != want || want == 0 {
		t.Fatalf("%d rows change, want %d", len(plan.Changes), want)
	}
	for _, change := range plan.Changes {
		if change.After.HomeTeamID != "team-03" || *change.After.VenueID != venue.ID || !change.After.ScheduledAt.Equal(change.Before.ScheduledAt) {
			t.Errorf("change = %+v", change.After)
		}
	}
}

func TestHashSeasonPlan(t *testing.T) {
	season := newTestSeason(t, 9, 16, "2027-02-16")
	rebuild := SeasonChange{Kind: SeasonChangeRebuild, NightCount: 16, Seed: 3}
	hash := func() string {
		value, err := hashSeasonPlan(*mustPlan(t, season, rebuild))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	first := hash()
	if first != hash() {
		t.Error("the same change gave two hashes")
	}
	index := slices.IndexFunc(season.Matches, func(match ScheduleMatch) bool { return match.WeekNo == 7 && !match.isBye() })
	season.Matches[index].Status = "IN_PROGRESS"
	if first == hash() {
		t.Error("a night that started since must change the hash")
	}
}

func TestPlanMatchUpdateSwapsTeams(t *testing.T) {
	season := newTestSeason(t, 5, 6, "2027-01-01")
	week := slices.DeleteFunc(slices.Clone(season.Matches), func(match ScheduleMatch) bool { return match.WeekNo != 1 })
	bye := week[slices.IndexFunc(week, ScheduleMatch.isBye)]
	played := slices.DeleteFunc(week, ScheduleMatch.isBye)
	first, second := played[0], played[1]

	t.Run("with another match", func(t *testing.T) {
		changes, err := planMatchUpdate(season, first.ID, UpdateMatchServiceParams{HomeTeamID: &second.HomeTeamID}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(changes) != 2 || changes[0].After.HomeTeamID != second.HomeTeamID || changes[1].After.HomeTeamID != first.HomeTeamID {
			t.Fatalf("changes = %+v", changes)
		}
		for _, change := range changes {
			if *change.After.VenueID != "venue of "+change.After.HomeTeamID {
				t.Errorf("%s hosts at %s", change.After.HomeTeamID, *change.After.VenueID)
			}
		}
	})

	t.Run("with the bye", func(t *testing.T) {
		changes, err := planMatchUpdate(season, first.ID, UpdateMatchServiceParams{AwayTeamID: &bye.HomeTeamID}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(changes) != 2 || changes[1].After.HomeTeamID != *first.AwayTeamID || !changes[1].After.isBye() || changes[1].After.VenueID != nil {
			t.Fatalf("changes = %+v, want the replaced team on the bye", changes)
		}
	})

	t.Run("sides only", func(t *testing.T) {
		changes, err := planMatchUpdate(season, first.ID, UpdateMatchServiceParams{HomeTeamID: first.AwayTeamID, AwayTeamID: &first.HomeTeamID}, nil)
		if err != nil || len(changes) != 1 {
			t.Fatalf("changes = %+v, error = %v; want the match alone", changes, err)
		}
	})

	t.Run("a started match is locked, on either side of the swap", func(t *testing.T) {
		started := season
		started.Matches = slices.Clone(season.Matches)
		index := slices.IndexFunc(started.Matches, func(match ScheduleMatch) bool { return match.ID == second.ID })
		started.Matches[index].Status = "IN_PROGRESS"
		if _, err := planMatchUpdate(started, first.ID, UpdateMatchServiceParams{HomeTeamID: &second.HomeTeamID}, nil); !errors.Is(err, ErrMatchLocked) {
			t.Errorf("swap: error = %v, want ErrMatchLocked", err)
		}
		if _, err := planMatchUpdate(started, second.ID, UpdateMatchServiceParams{StartTime: common.Pointer("20:00")}, nil); !errors.Is(err, ErrMatchLocked) {
			t.Errorf("edit: error = %v, want ErrMatchLocked", err)
		}
	})

	t.Run("a draft changes only what was sent", func(t *testing.T) {
		draft := season
		draft.Schedule.Status = ScheduleStatusDraft
		changes, err := planMatchUpdate(draft, first.ID, UpdateMatchServiceParams{HomeTeamID: &second.HomeTeamID}, nil)
		if err != nil || len(changes) != 1 {
			t.Fatalf("changes = %+v, error = %v; want one", changes, err)
		}
	})

	t.Run("refused", func(t *testing.T) {
		for name, params := range map[string]UpdateMatchServiceParams{
			"nothing sent":     {},
			"nothing changes":  {HomeTeamID: &first.HomeTeamID, StartTime: common.Pointer("19:30")},
			"one team twice":   {HomeTeamID: first.AwayTeamID},
			"two new teams":    {HomeTeamID: &second.HomeTeamID, AwayTeamID: second.AwayTeamID},
			"an unknown team":  {HomeTeamID: common.Pointer("nobody")},
			"not a date":       {ScheduledDate: common.Pointer("4/3")},
			"not a time":       {StartTime: common.Pointer("7pm")},
			"25 hours a night": {StartTime: common.Pointer("25:00")},
		} {
			_, err := planMatchUpdate(season, first.ID, params, nil)
			if err == nil || handler.AsAPIError(err).Code != handler.CodeValidationFailed {
				t.Errorf("%s: error = %v, want 400001", name, err)
			}
		}
	})
}

func TestTeamsOnNewDate(t *testing.T) {
	season := newTestSeason(t, 4, 3, "2027-01-01")
	first, second := season.Matches[0], season.Matches[1]
	second.ScheduledAt = second.ScheduledAt.AddDate(0, 0, 2)
	season.Matches[1] = second

	changes, err := planMatchUpdate(season, first.ID, UpdateMatchServiceParams{HomeTeamID: &second.HomeTeamID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := teamsOnNewDate(changes, *changes[0].After, season.Location); !slices.Equal(got, []string{second.HomeTeamID}) {
		t.Errorf("match: %v, want the team swapped in from the make-up", got)
	}
	if got := teamsOnNewDate(changes, *changes[1].After, season.Location); !slices.Equal(got, []string{first.HomeTeamID}) {
		t.Errorf("make-up: %v, want the team swapped into it", got)
	}

	changes, err = planMatchUpdate(season, first.ID, UpdateMatchServiceParams{StartTime: common.Pointer("20:00")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := teamsOnNewDate(changes, *changes[0].After, season.Location); len(got) != 0 {
		t.Errorf("a new time on the same date: %v, want none", got)
	}
}

func TestPlanMatchCreate(t *testing.T) {
	season := newTestSeason(t, 5, 6, "2027-01-20")
	season.Teams = append(season.Teams, newTestSeasonTeam("team-late"))
	bye := season.Matches[slices.IndexFunc(season.Matches, ScheduleMatch.isBye)]

	changes, err := planMatchCreate(season, CreateMatchServiceParams{
		WeekNo: 1, HomeTeamID: "team-late", AwayTeamID: &bye.HomeTeamID, ScheduledDate: common.Pointer("2027-01-28"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	added := changes[0].After
	if len(changes) != 2 || changes[1].After != nil || changes[1].Before.ID != bye.ID {
		t.Fatalf("changes = %+v, want the match to replace the bye", changes)
	}
	if !added.isMakeup(season.Location) || added.Status != MatchStatusScheduled || *added.VenueID != "venue of team-late" {
		t.Errorf("added = %+v, want a make-up at the home team's venue", added)
	}

	if _, err := planMatchCreate(season, CreateMatchServiceParams{WeekNo: 1, HomeTeamID: "team-late", AwayTeamID: &season.Matches[0].HomeTeamID}, nil); !errors.Is(err, ErrTeamHasMatch) && season.Matches[0].ID != bye.ID {
		t.Errorf("against a team that plays: error = %v, want ErrTeamHasMatch", err)
	}
	if _, err := planMatchCreate(season, CreateMatchServiceParams{WeekNo: 1, HomeTeamID: "team-late"}, nil); !errors.Is(err, ErrRebuildRequired) {
		t.Errorf("a second bye: error = %v, want ErrRebuildRequired", err)
	}
	if _, err := planMatchCreate(season, CreateMatchServiceParams{WeekNo: 7, HomeTeamID: "team-late"}, nil); err == nil {
		t.Error("a week outside the season was accepted")
	}
}

func TestCheckMatchMoveForAnAddedMatch(t *testing.T) {
	season := newTestSeason(t, 5, 6, "2027-01-20")
	night, _, err := season.weekNight(1)
	if err != nil {
		t.Fatal(err)
	}
	now := night.AddDate(0, 0, 8)
	move := matchMove{IsNew: true, CurrentStart: night, OriginalStart: night, NewStart: night,
		SessionStartsOn: season.Division.SessionStartsOn, SessionEndsOn: season.Division.SessionEndsOn, CaptainsAgreed: true}
	if blocks, _ := checkMatchMove(move, now, season.Location); !slices.Equal(blocks, []MoveCheckCode{MoveDateInPast}) {
		t.Errorf("on its past night: blocks = %v, want DATE_IN_PAST", blocks)
	}
	move.NewStart = night.AddDate(0, 0, 10)
	if blocks, warnings := checkMatchMove(move, now, season.Location); len(blocks)+len(warnings) != 0 {
		t.Errorf("as a make-up: blocks %v, warnings %v, want none (it has no start to give notice of)", blocks, warnings)
	}
}

func TestMatchLogEntryKeepsOnlyWhatChanged(t *testing.T) {
	season := newTestSeason(t, 4, 3, "2027-01-01")
	before := season.Matches[0]
	after := before
	after.ScheduledAt = after.ScheduledAt.AddDate(0, 0, 2)

	loggedBefore, loggedAfter := matchLogEntry(matchChange{Before: &before, After: &after})
	if len(loggedBefore) != 1 || len(loggedAfter) != 1 || loggedAfter["scheduled_at"] == loggedBefore["scheduled_at"] {
		t.Errorf("before %v, after %v, want scheduled_at alone", loggedBefore, loggedAfter)
	}
}
