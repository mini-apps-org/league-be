package schedules

import (
	"fmt"
	"reflect"
	"slices"
	"time"
)

// seasonState is a division's schedule with everything planning a change to it needs, read
// under the division's lock.
type seasonState struct {
	Division      SchedulingDivision
	Schedule      DivisionSchedule
	Weeks         []ScheduleWeek
	Matches       []ScheduleMatch // in week order
	Teams         []SeasonTeam    // of the division, by code, inactive ones too
	NoPlayReasons map[time.Time]string
	Location      *time.Location
	Today         time.Time
}

func (s seasonState) isPublished() bool { return s.Schedule.Status == ScheduleStatusPublished }

func (s seasonState) findTeam(teamID string) (SeasonTeam, bool) {
	index := slices.IndexFunc(s.Teams, func(team SeasonTeam) bool { return team.ID == teamID })
	if index < 0 {
		return SeasonTeam{}, false
	}
	return s.Teams[index], true
}

// weekNight is when weekNo's matches start unless one is moved.
func (s seasonState) weekNight(weekNo int16) (time.Time, bool, error) {
	index := slices.IndexFunc(s.Weeks, func(week ScheduleWeek) bool { return week.WeekNo != nil && *week.WeekNo == weekNo })
	if index < 0 {
		return time.Time{}, false, nil
	}
	night, err := localInstant(s.Weeks[index].PlayDate, s.Schedule.StartTime, s.Location)
	return night, true, err
}

// matchChange is one row before and after: a nil Before is added, a nil After removed.
type matchChange struct {
	Before *ScheduleMatch
	After  *ScheduleMatch
}

// planMatchUpdate is the change to the match, then, in a published schedule, the change to the
// match or bye it swaps a team with. A draft takes any change as sent.
func planMatchUpdate(season seasonState, matchID string, params UpdateMatchServiceParams, venue *ScheduleVenue) ([]matchChange, error) {
	match, err := findEditableMatch(season, matchID)
	if err != nil {
		return nil, err
	}
	if match.isBye() {
		return nil, invalidScheduleError("a bye has no date, venue or opponent to change; add a match for the team instead")
	}

	after := match
	if after.ScheduledAt, err = moveStart(match.ScheduledAt, params.ScheduledDate, params.StartTime, season.Location); err != nil {
		return nil, err
	}
	if params.HomeTeamID != nil {
		team, err := findPlayingTeam(season, "home_team_id", *params.HomeTeamID, match)
		if err != nil {
			return nil, err
		}
		after.setHomeTeam(team)
	}
	if params.AwayTeamID != nil {
		team, err := findPlayingTeam(season, "away_team_id", *params.AwayTeamID, match)
		if err != nil {
			return nil, err
		}
		after.setAwayTeam(team)
	}
	if after.HomeTeamID == *after.AwayTeamID {
		return nil, invalidScheduleError("home_team_id and away_team_id must be two teams")
	}
	switch {
	case venue != nil:
		after.setVenue(venue)
	case after.HomeTeamID != match.HomeTeamID:
		home, _ := season.findTeam(after.HomeTeamID)
		after.setVenue(home.venue())
	}

	if reflect.DeepEqual(match, after) {
		return nil, invalidScheduleError("supply at least one change to the match")
	}
	changes := []matchChange{{Before: &match, After: &after}}
	if !season.isPublished() {
		return changes, nil
	}
	swap, err := planTeamSwap(season, match, after)
	if err != nil {
		return nil, err
	}
	if swap != nil {
		changes = append(changes, *swap)
	}
	return changes, nil
}

func findEditableMatch(season seasonState, matchID string) (ScheduleMatch, error) {
	index := slices.IndexFunc(season.Matches, func(match ScheduleMatch) bool { return match.ID == matchID })
	if index < 0 {
		return ScheduleMatch{}, ErrMatchNotFound
	}
	if season.Matches[index].isLocked() {
		return ScheduleMatch{}, ErrMatchLocked
	}
	return season.Matches[index], nil
}

// findPlayingTeam is a team that may be put in a match: an active one, or one already in it.
func findPlayingTeam(season seasonState, field, teamID string, current ScheduleMatch) (SeasonTeam, error) {
	team, ok := season.findTeam(teamID)
	if !ok || (team.Status != TeamStatusActive && !slices.Contains(current.teamIDs(), teamID)) {
		return SeasonTeam{}, invalidScheduleError(field + " must be an active team of the division")
	}
	return team, nil
}

// moveStart changes the date, the time or both of start.
func moveStart(start time.Time, date, clock *string, location *time.Location) (time.Time, error) {
	if date == nil && clock == nil {
		return start, nil
	}
	newDate, newClock := localDate(start, location), start.In(location).Format(startTimeLayout)
	if date != nil {
		parsed, err := parseDate("scheduled_date", *date)
		if err != nil {
			return time.Time{}, err
		}
		newDate = parsed
	}
	if clock != nil {
		if _, err := time.Parse(startTimeLayout, *clock); err != nil {
			return time.Time{}, invalidScheduleError("start_time must be HH:MM, 24-hour")
		}
		newClock = *clock
	}
	moved, err := localInstant(newDate, newClock, location)
	if err != nil {
		return time.Time{}, err
	}
	if moved.Equal(start) {
		return start, nil
	}
	return moved, nil
}

// planTeamSwap gives the team that left the match the newcomer's place that week, so no team is
// left in two matches. It is nil when the teams only changed sides, or the newcomer was free.
func planTeamSwap(season seasonState, before, after ScheduleMatch) (*matchChange, error) {
	newcomers := slices.DeleteFunc(after.teamIDs(), func(teamID string) bool { return slices.Contains(before.teamIDs(), teamID) })
	if len(newcomers) == 0 {
		return nil, nil
	}
	if len(newcomers) > 1 {
		return nil, invalidScheduleError("change one team at a time: each one swaps with another match of the week")
	}
	newcomerID := newcomers[0]
	displacedID := before.HomeTeamID
	if slices.Contains(after.teamIDs(), displacedID) {
		displacedID = *before.AwayTeamID
	}

	index := slices.IndexFunc(season.Matches, func(match ScheduleMatch) bool {
		return match.ID != before.ID && match.WeekNo == before.WeekNo && slices.Contains(match.teamIDs(), newcomerID)
	})
	if index < 0 {
		return nil, nil
	}
	other := season.Matches[index]
	if other.isLocked() {
		return nil, ErrMatchLocked
	}
	displaced, ok := season.findTeam(displacedID)
	if !ok {
		return nil, invalidScheduleError("the team being replaced is no longer in the division, so it can't take the other match")
	}

	swapped := other
	if other.HomeTeamID != newcomerID {
		swapped.setAwayTeam(displaced)
	} else {
		swapped.setHomeTeam(displaced)
		if !other.isBye() {
			swapped.setVenue(displaced.venue())
		}
	}
	return &matchChange{Before: &other, After: &swapped}, nil
}

// planMatchCreate is the added match or bye, then, in a published schedule, the byes it replaces.
func planMatchCreate(season seasonState, params CreateMatchServiceParams, venue *ScheduleVenue) ([]matchChange, error) {
	night, ok, err := season.weekNight(int16(params.WeekNo)) //nolint:gosec // G115: bounded by the caller
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, invalidScheduleError("week_no must be a week of the schedule")
	}

	added := ScheduleMatch{WeekNo: int16(params.WeekNo), Status: MatchStatusDraft, ScheduledAt: night} //nolint:gosec // G115: a stored week_no
	home, err := findPlayingTeam(season, "home_team_id", params.HomeTeamID, ScheduleMatch{})
	if err != nil {
		return nil, err
	}
	added.setHomeTeam(home)

	if params.AwayTeamID == nil {
		if params.ScheduledDate != nil || params.StartTime != nil || venue != nil {
			return nil, invalidScheduleError("a bye has no date, time or venue of its own")
		}
		return planByeCreate(season, added)
	}

	away, err := findPlayingTeam(season, "away_team_id", *params.AwayTeamID, ScheduleMatch{})
	if err != nil {
		return nil, err
	}
	if away.ID == home.ID {
		return nil, invalidScheduleError("home_team_id and away_team_id must be two teams")
	}
	added.setAwayTeam(away)
	added.setVenue(home.venue())
	if venue != nil {
		added.setVenue(venue)
	}
	if added.ScheduledAt, err = moveStart(night, params.ScheduledDate, params.StartTime, season.Location); err != nil {
		return nil, err
	}
	changes := []matchChange{{After: &added}}
	if !season.isPublished() {
		return changes, nil
	}

	added.Status, added.OriginalScheduledAt = MatchStatusScheduled, &night
	for _, match := range season.Matches {
		if match.WeekNo != added.WeekNo || !sharesTeam(match, added) {
			continue
		}
		if !match.isBye() {
			return nil, ErrTeamHasMatch
		}
		changes = append(changes, matchChange{Before: &match})
	}
	return changes, nil
}

func planByeCreate(season seasonState, bye ScheduleMatch) ([]matchChange, error) {
	if !season.isPublished() {
		return []matchChange{{After: &bye}}, nil
	}
	bye.Status = MatchStatusBye
	for _, match := range season.Matches {
		if match.WeekNo != bye.WeekNo {
			continue
		}
		if sharesTeam(match, bye) {
			return nil, ErrTeamHasMatch
		}
		if match.isBye() {
			return nil, ErrRebuildRequired
		}
	}
	return []matchChange{{After: &bye}}, nil
}

func sharesTeam(first, second ScheduleMatch) bool {
	return slices.ContainsFunc(first.teamIDs(), func(teamID string) bool { return slices.Contains(second.teamIDs(), teamID) })
}

func planMatchDelete(season seasonState, matchID string) ([]matchChange, error) {
	match, err := findEditableMatch(season, matchID)
	if err != nil {
		return nil, err
	}
	if match.isBye() && season.isPublished() {
		return nil, invalidScheduleError("a published bye can't be deleted; add a match for the team instead")
	}
	return []matchChange{{Before: &match}}, nil
}

// applyMatchChanges is matches with changes made, still in week order. Added matches have no id.
func applyMatchChanges(matches []ScheduleMatch, changes []matchChange) []ScheduleMatch {
	afterByID := map[string]*ScheduleMatch{}
	result := make([]ScheduleMatch, 0, len(matches)+1)
	for _, change := range changes {
		if change.Before != nil {
			afterByID[change.Before.ID] = change.After
		}
	}
	for _, match := range matches {
		after, isChanged := afterByID[match.ID]
		if !isChanged {
			result = append(result, match)
		} else if after != nil {
			result = append(result, *after)
		}
	}
	for _, change := range changes {
		if change.Before == nil {
			result = append(result, *change.After)
		}
	}
	slices.SortStableFunc(result, func(first, second ScheduleMatch) int { return int(first.WeekNo) - int(second.WeekNo) })
	return result
}

// hasTeamClash is whether a team of a changed match has another match on its date.
func hasTeamClash(season seasonState, changes []matchChange) bool {
	matches := applyMatchChanges(season.Matches, changes)
	for _, change := range changes {
		if change.After == nil || change.After.isBye() {
			continue
		}
		date := localDate(change.After.ScheduledAt, season.Location)
		sameNight := 0 // the changed match itself, and any other
		for _, match := range matches {
			if !match.isBye() && sharesTeam(match, *change.After) && localDate(match.ScheduledAt, season.Location).Equal(date) {
				sameNight++
			}
		}
		if sameNight > 1 {
			return true
		}
	}
	return false
}

// teamsOnNewDate is the teams of a changed match that didn't play on its date before the changes.
func teamsOnNewDate(changes []matchChange, match ScheduleMatch, location *time.Location) []string {
	date := localDate(match.ScheduledAt, location)
	return slices.DeleteFunc(match.teamIDs(), func(teamID string) bool {
		return slices.ContainsFunc(changes, func(change matchChange) bool {
			before := change.Before
			return before != nil && !before.isBye() && slices.Contains(before.teamIDs(), teamID) &&
				localDate(before.ScheduledAt, location).Equal(date)
		})
	})
}

// diffMatches is what turns before into after, in week order: rows are paired by id, and one
// without an id is added.
func diffMatches(before, after []ScheduleMatch) []matchChange {
	remaining := make(map[string]ScheduleMatch, len(before))
	for _, match := range before {
		remaining[match.ID] = match
	}
	var changes []matchChange
	for _, match := range after {
		previous, ok := remaining[match.ID]
		delete(remaining, match.ID)
		if !ok {
			changes = append(changes, matchChange{After: &match})
		} else if !reflect.DeepEqual(previous, match) {
			changes = append(changes, matchChange{Before: &previous, After: &match})
		}
	}
	for _, match := range before {
		if _, ok := remaining[match.ID]; ok {
			changes = append(changes, matchChange{Before: &match})
		}
	}
	return changes
}

// matchSnapshot is a match as the change log keeps it: with names, so the log still reads after a
// team or the match is gone.
func matchSnapshot(match ScheduleMatch) map[string]any {
	snapshot := map[string]any{
		"week_no":      match.WeekNo,
		"status":       match.Status,
		"scheduled_at": match.ScheduledAt.UTC().Format(time.RFC3339),
		"home_team":    newHomeTeamResponse(match),
		"away_team":    nil,
		"venue":        nil,
	}
	if !match.isBye() {
		snapshot["away_team"] = newAwayTeamResponse(match)
	}
	if match.VenueID != nil {
		snapshot["venue"] = map[string]any{"id": *match.VenueID, "name": *match.VenueName}
	}
	return snapshot
}

// matchLogEntry is an added or deleted match in full, and of a changed one only what changed.
func matchLogEntry(change matchChange) (before, after map[string]any) {
	if change.Before != nil {
		before = matchSnapshot(*change.Before)
	}
	if change.After != nil {
		after = matchSnapshot(*change.After)
	}
	if before == nil || after == nil {
		return before, after
	}
	for key := range before {
		if reflect.DeepEqual(before[key], after[key]) {
			delete(before, key)
			delete(after, key)
		}
	}
	return before, after
}

func tooManyNightsError(fitting int) error {
	return invalidScheduleError(fmt.Sprintf("only %d nights fit before the session ends", fitting))
}
