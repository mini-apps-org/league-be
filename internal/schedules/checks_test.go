package schedules

import (
	"slices"
	"testing"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
)

func mustDate(t *testing.T, value string) time.Time {
	t.Helper()
	date, err := time.Parse(time.DateOnly, value)
	if err != nil {
		t.Fatal(err)
	}
	return date
}

func mustSaigon(t *testing.T) *time.Location {
	t.Helper()
	location, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	return location
}

func testMatch(id string, weekNo int16, start time.Time, home, away string) ScheduleMatch {
	match := ScheduleMatch{ID: id, WeekNo: weekNo, Status: MatchStatusDraft, ScheduledAt: start, HomeTeamID: home}
	if away != "" {
		match.AwayTeamID, match.VenueID = &away, common.Pointer("venue")
	}
	return match
}

// validInput is a clean 2-week draft of teams a to d, Tuesdays 12 and 19 January 2027 at 19:30.
func validInput(t *testing.T) scheduleCheckInput {
	location := mustSaigon(t)
	first, second := mustDate(t, "2027-01-12"), mustDate(t, "2027-01-19")
	at := func(date time.Time) time.Time {
		start, err := localInstant(date, "19:30", location)
		if err != nil {
			t.Fatal(err)
		}
		return start
	}
	return scheduleCheckInput{
		Division: SchedulingDivision{
			PlayDay: common.Pointer[int16](2), StartTime: common.Pointer("19:30"),
			SessionStartsOn: mustDate(t, "2027-01-11"), SessionEndsOn: mustDate(t, "2027-04-25"),
		},
		Schedule: DivisionSchedule{Status: ScheduleStatusDraft, PlayDay: 2, StartTime: "19:30"},
		Weeks: []ScheduleWeek{
			{Kind: WeekKindRegular, WeekNo: common.Pointer[int16](1), PlayDate: first},
			{Kind: WeekKindRegular, WeekNo: common.Pointer[int16](2), PlayDate: second},
		},
		Matches: []ScheduleMatch{
			testMatch("m1", 1, at(first), "a", "b"), testMatch("m2", 1, at(first), "c", "d"),
			testMatch("m3", 2, at(second), "b", "c"), testMatch("m4", 2, at(second), "d", "a"),
		},
		ActiveTeams:   []ScheduleTeam{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}},
		NoPlayReasons: map[time.Time]string{},
		Location:      location,
		Today:         mustDate(t, "2027-01-01"),
	}
}

func issueCodes(issues []ScheduleIssue) []IssueCode {
	codes := []IssueCode{}
	for _, issue := range issues {
		codes = append(codes, issue.Code)
	}
	return codes
}

func TestFindScheduleIssues(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, input *scheduleCheckInput)
		want   []IssueCode
	}{
		{"a clean draft has none", func(*testing.T, *scheduleCheckInput) {}, []IssueCode{}},
		{"a team twice in a week, and one left out", func(_ *testing.T, input *scheduleCheckInput) {
			input.Matches[1].HomeTeamID = "a"
		}, []IssueCode{IssueTeamMissing, IssueTeamTwice}},
		{"a deleted match leaves both teams out", func(_ *testing.T, input *scheduleCheckInput) {
			input.Matches = input.Matches[1:]
		}, []IssueCode{IssueTeamMissing, IssueTeamMissing}},
		{"a match moved onto another week's night", func(_ *testing.T, input *scheduleCheckInput) {
			input.Matches[0].ScheduledAt = input.Matches[2].ScheduledAt
		}, []IssueCode{IssueTeamClash, IssueTeamClash}},
		{"two byes", func(_ *testing.T, input *scheduleCheckInput) {
			input.Matches[0].AwayTeamID = nil
			input.Matches = append(input.Matches, testMatch("m5", 1, input.Matches[0].ScheduledAt, "b", ""))
		}, []IssueCode{IssueTwoByes}},
		{"no venue", func(_ *testing.T, input *scheduleCheckInput) {
			input.Matches[0].VenueID = nil
		}, []IssueCode{IssueVenueMissing}},
		{"after the session's last day", func(t *testing.T, input *scheduleCheckInput) {
			input.Division.SessionEndsOn = mustDate(t, "2027-01-18")
		}, []IssueCode{IssueOutsideSession, IssueOutsideSession}},
		{"on the session's last day", func(t *testing.T, input *scheduleCheckInput) {
			input.Division.SessionEndsOn = mustDate(t, "2027-01-19")
		}, []IssueCode{}},
		{"a new start time", func(_ *testing.T, input *scheduleCheckInput) {
			input.Division.StartTime = common.Pointer("20:00")
		}, []IssueCode{IssueSettingsChanged}},
		{"a cleared start time", func(_ *testing.T, input *scheduleCheckInput) {
			input.Division.StartTime = nil
		}, []IssueCode{IssueSettingsChanged}},
		{"a team added since", func(_ *testing.T, input *scheduleCheckInput) {
			input.ActiveTeams = append(input.ActiveTeams, ScheduleTeam{ID: "e"})
		}, []IssueCode{IssueSettingsChanged}},
		{"a team removed since", func(_ *testing.T, input *scheduleCheckInput) {
			input.ActiveTeams = input.ActiveTeams[:3]
		}, []IssueCode{IssueSettingsChanged}},
		{"a team's venue changed since", func(_ *testing.T, input *scheduleCheckInput) {
			input.Schedule.TeamVenueIDs = map[string]*string{"a": common.Pointer("old")}
			input.ActiveTeams[0].VenueID = common.Pointer("new")
		}, []IssueCode{IssueSettingsChanged}},
		{"a team's venue removed since", func(_ *testing.T, input *scheduleCheckInput) {
			input.Schedule.TeamVenueIDs = map[string]*string{"a": common.Pointer("old")}
		}, []IssueCode{IssueSettingsChanged}},
		{"one match moved to another venue on purpose", func(_ *testing.T, input *scheduleCheckInput) {
			input.Schedule.TeamVenueIDs = map[string]*string{"a": common.Pointer("home")}
			input.ActiveTeams[0].VenueID = common.Pointer("home")
			input.Matches[0].VenueID = common.Pointer("elsewhere")
		}, []IssueCode{}},
		{"a draft from before venues were recorded", func(_ *testing.T, input *scheduleCheckInput) {
			input.ActiveTeams[0].VenueID = common.Pointer("new")
		}, []IssueCode{}},
		{"a team added after publishing waits for TEAM_JOIN", func(_ *testing.T, input *scheduleCheckInput) {
			input.Schedule.Status = ScheduleStatusPublished
			input.ActiveTeams = append(input.ActiveTeams, ScheduleTeam{ID: "e"})
		}, []IssueCode{}},
		{"a new holiday", func(t *testing.T, input *scheduleCheckInput) {
			input.NoPlayReasons[mustDate(t, "2027-01-19")] = "Holiday"
		}, []IssueCode{IssueNoPlayChanged}},
		{"a holiday on a night already played", func(t *testing.T, input *scheduleCheckInput) {
			input.Schedule.Status = ScheduleStatusPublished
			input.Today = mustDate(t, "2027-01-19")
			input.NoPlayReasons[mustDate(t, "2027-01-19")] = "Holiday"
		}, []IssueCode{}},
		{"a venue at its limit", func(_ *testing.T, input *scheduleCheckInput) {
			input.VenueLoads = []VenueLoad{{VenueID: "venue", WeekNo: 1, MatchCount: 2, MatchesPerNight: 2}}
		}, []IssueCode{}},
		{"a venue over its limit", func(_ *testing.T, input *scheduleCheckInput) {
			input.VenueLoads = []VenueLoad{{VenueID: "venue", WeekNo: 1, MatchCount: 3, MatchesPerNight: 2}}
		}, []IssueCode{IssueVenueOverCapacity}},
		{"a started match can't be fixed", func(_ *testing.T, input *scheduleCheckInput) {
			input.Matches[0].VenueID = nil
			input.Matches[0].Status = "IN_PROGRESS"
		}, []IssueCode{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := validInput(t)
			tt.change(t, &input)
			if got := issueCodes(findScheduleIssues(input)); !slices.Equal(got, tt.want) {
				t.Errorf("issues = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFindHomeAwayIssues(t *testing.T) {
	season := func(sides string) scheduleCheckInput {
		input := scheduleCheckInput{}
		for index, side := range sides {
			weekNo := int16(index + 1)
			switch side {
			case 'H':
				input.Matches = append(input.Matches, testMatch("m", weekNo, time.Time{}, "a", string(rune('b'+index))))
			case 'A':
				input.Matches = append(input.Matches, testMatch("m", weekNo, time.Time{}, string(rune('b'+index)), "a"))
			case '-':
				input.Matches = append(input.Matches, testMatch("m", weekNo, time.Time{}, "a", ""))
			}
		}
		return input
	}
	tests := []struct {
		sides string
		want  []IssueCode
	}{
		{"HHAA", []IssueCode{}},
		{"HHHA", []IssueCode{IssueLongRun}},
		{"AAAHH", []IssueCode{IssueLongRun}},
		{"HH-HAA", []IssueCode{}},
		{"HHHHA", []IssueCode{IssueLongRun, IssueHomeAwayUneven}},
	}
	for _, tt := range tests {
		if got := issueCodes(findHomeAwayIssues(season(tt.sides))); !slices.Equal(got, tt.want) {
			t.Errorf("%s: issues = %v, want %v", tt.sides, got, tt.want)
		}
	}
}

func TestCheckMatchMove(t *testing.T) {
	location := mustSaigon(t)
	at := func(value string) time.Time {
		instant, err := time.ParseInLocation("2006-01-02 15:04", value, location)
		if err != nil {
			t.Fatal(err)
		}
		return instant
	}
	base := matchMove{
		CurrentStart: at("2027-02-02 19:30"), OriginalStart: at("2027-02-02 19:30"), NewStart: at("2027-02-04 19:30"),
		SessionStartsOn: mustDate(t, "2027-01-11"), SessionEndsOn: mustDate(t, "2027-04-25"), CaptainsAgreed: true,
	}
	now := at("2027-01-20 09:00")

	tests := []struct {
		name         string
		change       func(move *matchMove)
		now          time.Time
		wantBlocks   []MoveCheckCode
		wantWarnings []MoveCheckCode
	}{
		{"a make-up within the rules", func(*matchMove) {}, now, nil, nil},
		{"exactly 21 days later", func(m *matchMove) { m.NewStart = at("2027-02-23 23:59") }, now, nil, nil},
		{"22 days later", func(m *matchMove) { m.NewStart = at("2027-02-24 00:00") }, now, nil, []MoveCheckCode{MoveMakeupWindow}},
		{"moved twice, counted from the first date", func(m *matchMove) {
			m.CurrentStart, m.NewStart = at("2027-02-20 19:30"), at("2027-02-25 19:30")
		}, now, nil, []MoveCheckCode{MoveMakeupWindow}},
		{"14 days before the session ends", func(m *matchMove) {
			m.CurrentStart, m.OriginalStart, m.NewStart = at("2027-04-06 19:30"), at("2027-04-06 19:30"), at("2027-04-11 19:30")
		}, now, nil, nil},
		{"13 days before the session ends", func(m *matchMove) {
			m.CurrentStart, m.OriginalStart, m.NewStart = at("2027-04-06 19:30"), at("2027-04-06 19:30"), at("2027-04-12 19:30")
		}, now, nil, []MoveCheckCode{MoveMakeupLastWeeks}},
		{"24 hours before the start", func(*matchMove) {}, at("2027-02-01 19:30"), nil, nil},
		{"a minute less than 24 hours", func(*matchMove) {}, at("2027-02-01 19:31"), nil, []MoveCheckCode{MoveMakeupNotice}},
		{"captains did not agree", func(m *matchMove) { m.CaptainsAgreed = false }, now, nil, []MoveCheckCode{MoveCaptainsNotAgreed}},
		{"a player is busy", func(m *matchMove) { m.HasPlayerClash = true }, now, nil, []MoveCheckCode{MovePlayerClash}},
		{"a team is busy", func(m *matchMove) { m.HasTeamClash = true }, now, []MoveCheckCode{MoveTeamClash}, nil},
		{"the venue is full", func(m *matchMove) { m.IsVenueOverLimit = true }, now, nil, []MoveCheckCode{MoveVenueOverCapacity}},
		// 00:30 on the 20th in Saigon is still the 19th in UTC.
		{"yesterday in the league's zone", func(m *matchMove) { m.NewStart = at("2027-01-19 23:00") }, at("2027-01-20 00:30"),
			[]MoveCheckCode{MoveDateInPast}, nil},
		{"after the session", func(m *matchMove) {
			m.CurrentStart, m.OriginalStart, m.NewStart = at("2027-04-20 19:30"), at("2027-04-20 19:30"), at("2027-04-26 19:30")
		}, now, []MoveCheckCode{MoveOutsideSession}, []MoveCheckCode{MoveMakeupLastWeeks}},
		{"another time on the same night", func(m *matchMove) {
			m.NewStart, m.CaptainsAgreed = at("2027-02-02 20:30"), false
		}, at("2027-02-02 18:00"), nil, nil},
		{"a new team whose player is busy, on the same night", func(m *matchMove) {
			m.NewStart, m.HasPlayerClash = m.CurrentStart, true
		}, now, nil, []MoveCheckCode{MovePlayerClash}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			move := base
			tt.change(&move)
			blocks, warnings := checkMatchMove(move, tt.now, location)
			if !slices.Equal(blocks, tt.wantBlocks) || !slices.Equal(warnings, tt.wantWarnings) {
				t.Errorf("blocks %v, warnings %v; want %v, %v", blocks, warnings, tt.wantBlocks, tt.wantWarnings)
			}
		})
	}
}

func TestBuildCalendar(t *testing.T) {
	noPlay := map[time.Time]string{
		mustDate(t, "2027-02-02"): "Tết",
		mustDate(t, "2027-02-09"): "Tết",
		mustDate(t, "2027-02-10"): "not a Tuesday",
	}
	first := mustDate(t, "2027-01-19")
	nights := buildCalendar(first, 1, 4, noPlay)

	want := []calendarNight{
		{WeekKindRegular, 1, first, ""},
		{WeekKindRegular, 2, mustDate(t, "2027-01-26"), ""},
		{WeekKindNoPlay, 0, mustDate(t, "2027-02-02"), "Tết"},
		{WeekKindNoPlay, 0, mustDate(t, "2027-02-09"), "Tết"},
		{WeekKindRegular, 3, mustDate(t, "2027-02-16"), ""},
		{WeekKindRegular, 4, mustDate(t, "2027-02-23"), ""},
	}
	if !slices.Equal(nights, want) {
		t.Errorf("nights = %v, want %v", nights, want)
	}
	if got := countFittingWeeks(first, mustDate(t, "2027-02-23"), noPlay); got != 4 {
		t.Errorf("weeks that fit = %d, want 4", got)
	}
}

func TestLocalDatesAroundMidnight(t *testing.T) {
	location := mustSaigon(t)
	// 17:00 UTC is midnight in Saigon.
	if got := localDate(time.Date(2027, 1, 12, 16, 59, 0, 0, time.UTC), location); !got.Equal(mustDate(t, "2027-01-12")) {
		t.Errorf("a minute before midnight = %v, want 12 January", got)
	}
	if got := localDate(time.Date(2027, 1, 12, 17, 0, 0, 0, time.UTC), location); !got.Equal(mustDate(t, "2027-01-13")) {
		t.Errorf("midnight = %v, want 13 January", got)
	}
	start, err := localInstant(mustDate(t, "2027-01-12"), "19:30", location)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2027, 1, 12, 12, 30, 0, 0, time.UTC); !start.Equal(want) {
		t.Errorf("start = %v, want %v", start, want)
	}
	if isoWeekday(mustDate(t, "2027-01-17")) != 7 || isoWeekday(mustDate(t, "2027-01-11")) != 1 {
		t.Error("Sunday must be 7 and Monday 1")
	}
}
