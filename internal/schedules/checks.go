package schedules

import (
	"cmp"
	"reflect"
	"slices"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
)

const (
	maxSideDifference = 2

	makeupWindowDays    = 21 // R-157: a make-up is played within 3 weeks of the first date
	makeupLastWeeksDays = 14 // R-157: and not in the session's last 2 weeks
	makeupNotice        = 24 * time.Hour
)

// scheduleCheckInput is everything findScheduleIssues looks at. Matches are in week order.
type scheduleCheckInput struct {
	Division      SchedulingDivision
	Schedule      DivisionSchedule
	Weeks         []ScheduleWeek
	Matches       []ScheduleMatch
	ActiveTeams   []ScheduleTeam
	NoPlayReasons map[time.Time]string
	VenueLoads    []VenueLoad
	Location      *time.Location
	Today         time.Time
}

// findScheduleIssues lists what is wrong with a whole schedule, blocking issues first, then by
// week. Nothing is stored: it runs on every read.
func findScheduleIssues(input scheduleCheckInput) []ScheduleIssue {
	issues := slices.Concat(
		findTeamCountIssues(input),
		findTeamClashIssues(input),
		findMatchIssues(input),
		findSettingsIssues(input),
		findNoPlayIssues(input),
		findVenueLoadIssues(input),
		findHomeAwayIssues(input),
	)
	slices.SortStableFunc(issues, func(first, second ScheduleIssue) int {
		return cmp.Or(
			cmp.Compare(first.Severity, second.Severity),
			cmp.Compare(weekNoOrZero(first), weekNoOrZero(second)),
			cmp.Compare(first.Code, second.Code),
		)
	})
	return issues
}

func weekNoOrZero(issue ScheduleIssue) int {
	if issue.WeekNo == nil {
		return 0
	}
	return *issue.WeekNo
}

func hasBlockingIssue(issues []ScheduleIssue) bool {
	return slices.ContainsFunc(issues, func(issue ScheduleIssue) bool { return issue.Severity == IssueSeverityBlocking })
}

// findTeamCountIssues checks that each active team has exactly one match or bye a week, and that
// a week has at most one bye.
func findTeamCountIssues(input scheduleCheckInput) []ScheduleIssue {
	rowCounts := map[int]map[string]int{} // week number, team id
	byeTeamIDs := map[int][]string{}
	firstWeekNos := map[string]int{}
	for _, match := range input.Matches {
		weekNo := int(match.WeekNo)
		if rowCounts[weekNo] == nil {
			rowCounts[weekNo] = map[string]int{}
		}
		for _, teamID := range match.teamIDs() {
			rowCounts[weekNo][teamID]++
			if firstWeekNo, ok := firstWeekNos[teamID]; !ok || weekNo < firstWeekNo {
				firstWeekNos[teamID] = weekNo
			}
		}
		if match.isBye() {
			byeTeamIDs[weekNo] = append(byeTeamIDs[weekNo], match.HomeTeamID)
		}
	}

	var issues []ScheduleIssue
	for _, week := range input.Weeks {
		if week.WeekNo == nil {
			continue
		}
		weekNo := int(*week.WeekNo)
		for _, teamID := range sortedKeys(rowCounts[weekNo]) {
			if rowCounts[weekNo][teamID] > 1 {
				issues = append(issues, newWeekIssue(IssueTeamTwice, weekNo, teamID))
			}
		}
		if len(byeTeamIDs[weekNo]) > 1 {
			issues = append(issues, newWeekIssue(IssueTwoByes, weekNo, byeTeamIDs[weekNo]...))
		}
		for _, team := range input.ActiveTeams {
			firstWeekNo, isScheduled := firstWeekNos[team.ID]
			// A team that joined a published season late is missing only from its first week on. One
			// with no row at all is SETTINGS_CHANGED in a draft, and not in the season otherwise.
			joinedLater := input.Schedule.Status == ScheduleStatusPublished && weekNo < firstWeekNo
			if isScheduled && !joinedLater && rowCounts[weekNo][team.ID] == 0 {
				issues = append(issues, newWeekIssue(IssueTeamMissing, weekNo, team.ID))
			}
		}
	}
	return issues
}

// findTeamClashIssues finds a team with matches of different weeks on one date, such as a
// make-up on a regular night. Two rows in the same week are TEAM_TWICE.
func findTeamClashIssues(input scheduleCheckInput) []ScheduleIssue {
	type teamDate struct {
		teamID string
		date   time.Time
	}
	firstWeekNos := map[teamDate]int16{}

	var issues []ScheduleIssue
	for _, match := range input.Matches {
		if match.isBye() {
			continue
		}
		date := localDate(match.ScheduledAt, input.Location)
		for _, teamID := range match.teamIDs() {
			key := teamDate{teamID, date}
			firstWeekNo, ok := firstWeekNos[key]
			if !ok {
				firstWeekNos[key] = match.WeekNo
				continue
			}
			if firstWeekNo != match.WeekNo {
				issue := newMatchIssue(IssueTeamClash, match)
				issue.TeamIDs = []string{teamID}
				issue.PlayDate = &date
				issues = append(issues, issue)
			}
		}
	}
	return issues
}

// findMatchIssues checks each match that can still change.
func findMatchIssues(input scheduleCheckInput) []ScheduleIssue {
	var issues []ScheduleIssue
	for _, match := range input.Matches {
		if match.isBye() || match.isLocked() {
			continue
		}
		if match.VenueID == nil {
			issues = append(issues, newMatchIssue(IssueVenueMissing, match))
		}
		date := localDate(match.ScheduledAt, input.Location)
		if date.Before(input.Division.SessionStartsOn) || date.After(input.Division.SessionEndsOn) {
			issue := newMatchIssue(IssueOutsideSession, match)
			issue.PlayDate = &date
			issues = append(issues, issue)
		}
	}
	return issues
}

// findSettingsIssues compares a draft with the division as it is now. While a schedule is
// published the division and team APIs refuse these changes. A venue is compared with the team's at
// generation, not with its matches': an admin may have moved one of them on purpose.
func findSettingsIssues(input scheduleCheckInput) []ScheduleIssue {
	if input.Schedule.Status != ScheduleStatusDraft {
		return nil
	}

	scheduled := map[string]bool{}
	for _, match := range input.Matches {
		for _, teamID := range match.teamIDs() {
			scheduled[teamID] = true
		}
	}
	changedTeamIDs := []string{}
	for _, team := range input.ActiveTeams {
		if !scheduled[team.ID] || hasNewVenue(input.Schedule, team) {
			changedTeamIDs = append(changedTeamIDs, team.ID)
		}
		delete(scheduled, team.ID)
	}
	changedTeamIDs = append(changedTeamIDs, sortedKeys(scheduled)...)

	division, schedule := input.Division, input.Schedule
	hasSameNight := division.PlayDay != nil && *division.PlayDay == schedule.PlayDay &&
		division.StartTime != nil && *division.StartTime == schedule.StartTime
	if hasSameNight && len(changedTeamIDs) == 0 {
		return nil
	}
	return []ScheduleIssue{newScheduleIssue(IssueSettingsChanged, changedTeamIDs...)}
}

func hasNewVenue(schedule DivisionSchedule, team ScheduleTeam) bool {
	generatedVenueID, isRecorded := schedule.TeamVenueIDs[team.ID]
	return isRecorded && !reflect.DeepEqual(generatedVenueID, team.VenueID)
}

// findNoPlayIssues compares the nights as applied with the no-play lists as they are now. In a
// published schedule only nights still to come count: a rebuild can't change the others.
func findNoPlayIssues(input scheduleCheckInput) []ScheduleIssue {
	var issues []ScheduleIssue
	for _, week := range input.Weeks {
		if input.Schedule.Status == ScheduleStatusPublished && !week.PlayDate.After(input.Today) {
			continue
		}
		_, isNoPlay := input.NoPlayReasons[week.PlayDate]
		if isNoPlay == (week.Kind == WeekKindNoPlay) {
			continue
		}
		issue := newScheduleIssue(IssueNoPlayChanged)
		issue.PlayDate = &week.PlayDate
		issue.WeekNo = common.OptionalInt(week.WeekNo)
		issues = append(issues, issue)
	}
	return issues
}

func findVenueLoadIssues(input scheduleCheckInput) []ScheduleIssue {
	var issues []ScheduleIssue
	for _, load := range input.VenueLoads {
		if load.MatchCount <= int64(load.MatchesPerNight) {
			continue
		}
		issue := newWeekIssue(IssueVenueOverCapacity, int(load.WeekNo))
		issue.VenueID = &load.VenueID
		issue.PlayDate = &load.PlayDate
		issues = append(issues, issue)
	}
	return issues
}

// findHomeAwayIssues reports each run of home or away nights at its first night over the limit,
// and each team whose home and away totals are too far apart. A bye ends a run.
func findHomeAwayIssues(input scheduleCheckInput) []ScheduleIssue {
	runs := map[string]int{}
	differences := map[string]int{}

	var issues []ScheduleIssue
	for _, match := range input.Matches {
		if match.isBye() {
			runs[match.HomeTeamID] = 0
			continue
		}
		for index, teamID := range match.teamIDs() {
			side := 1 - 2*index // home 1, away -1
			differences[teamID] += side
			runs[teamID] = extendRun(runs[teamID], side)
			if runs[teamID]*side == maxSideRun+1 {
				issues = append(issues, newWeekIssue(IssueLongRun, int(match.WeekNo), teamID))
			}
		}
	}
	for _, teamID := range sortedKeys(differences) {
		if difference := differences[teamID]; max(difference, -difference) > maxSideDifference {
			issues = append(issues, newScheduleIssue(IssueHomeAwayUneven, teamID))
		}
	}
	return issues
}

func newScheduleIssue(code IssueCode, teamIDs ...string) ScheduleIssue {
	return ScheduleIssue{Code: code, Severity: code.severity(), TeamIDs: append([]string{}, teamIDs...)}
}

func newWeekIssue(code IssueCode, weekNo int, teamIDs ...string) ScheduleIssue {
	issue := newScheduleIssue(code, teamIDs...)
	issue.WeekNo = &weekNo
	return issue
}

func newMatchIssue(code IssueCode, match ScheduleMatch) ScheduleIssue {
	issue := newWeekIssue(code, int(match.WeekNo), match.teamIDs()...)
	if match.ID != "" { // a preview's new match has no id yet
		issue.MatchID = &match.ID
	}
	return issue
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// matchMove is a new date, time or venue for a published match. The database answers the three
// Has… and Is… fields for the new date.
type matchMove struct {
	IsNew            bool // a match being added; CurrentStart is then its week's night
	CurrentStart     time.Time
	OriginalStart    time.Time
	NewStart         time.Time
	SessionStartsOn  time.Time
	SessionEndsOn    time.Time
	CaptainsAgreed   bool
	HasTeamClash     bool // either team has another match that date
	HasPlayerClash   bool // a player of either team has a match with another team that date
	IsVenueOverLimit bool
}

// checkMatchMove holds a move of a published match to the make-up rules. A block can't be
// overridden; a warning needs a reason. Moving only the time, or the venue, leaves the make-up
// rules out.
func checkMatchMove(move matchMove, now time.Time, location *time.Location) (blocks, warnings []MoveCheckCode) {
	if move.HasTeamClash {
		blocks = append(blocks, MoveTeamClash)
	}
	if move.IsVenueOverLimit {
		warnings = append(warnings, MoveVenueOverCapacity)
	}
	if move.HasPlayerClash {
		warnings = append(warnings, MovePlayerClash)
	}

	newDate := localDate(move.NewStart, location)
	isSameDate := newDate.Equal(localDate(move.CurrentStart, location))
	if !isSameDate || move.IsNew {
		if newDate.Before(localDate(now, location)) {
			blocks = append(blocks, MoveDateInPast)
		}
		if newDate.Before(move.SessionStartsOn) || newDate.After(move.SessionEndsOn) {
			blocks = append(blocks, MoveOutsideSession)
		}
	}
	if isSameDate {
		return blocks, warnings
	}

	if newDate.After(localDate(move.OriginalStart, location).AddDate(0, 0, makeupWindowDays)) {
		warnings = append(warnings, MoveMakeupWindow)
	}
	if newDate.After(move.SessionEndsOn.AddDate(0, 0, -makeupLastWeeksDays)) {
		warnings = append(warnings, MoveMakeupLastWeeks)
	}
	if !move.IsNew && move.CurrentStart.Sub(now) < makeupNotice {
		warnings = append(warnings, MoveMakeupNotice)
	}
	if !move.CaptainsAgreed {
		warnings = append(warnings, MoveCaptainsNotAgreed)
	}
	return blocks, warnings
}
