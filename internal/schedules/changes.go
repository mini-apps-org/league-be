package schedules

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
)

// seasonPlan is a published season after a change, and how it differs from the season now.
type seasonPlan struct {
	Change       SeasonChange
	KeptWeekNo   int       // 0: no week is kept
	KeptUntil    time.Time // the last calendar date left as it is
	NightCount   int
	Seed         int64
	Weeks        []ScheduleWeek
	Matches      []ScheduleMatch
	Teams        []SeasonTeam // those the season is planned for, after the change
	Changes      []matchChange
	AllowedModes []SeasonChangeMode
}

// planSeasonChange works a change out from the season as it is. It is pure: applying a preview
// runs it again and compares the hashes.
func planSeasonChange(season seasonState, change SeasonChange, venue *ScheduleVenue) (*seasonPlan, error) {
	plan := newSeasonPlan(season, change)

	var err error
	switch change.Kind {
	case SeasonChangeRebuild:
		plan.NightCount = change.NightCount
		err = plan.rebuild(season)
	case SeasonChangeTeamLeave:
		err = plan.removeTeam(season)
	case SeasonChangeTeamJoin:
		err = plan.addTeam(season)
	case SeasonChangeTeamVenue:
		err = plan.moveTeamVenue(season, venue)
	default:
		err = invalidScheduleError("change.kind must be REBUILD, TEAM_LEAVE, TEAM_JOIN or TEAM_VENUE")
	}
	if err != nil {
		return nil, err
	}
	plan.Changes = diffMatches(season.Matches, plan.Matches)
	return plan, nil
}

// newSeasonPlan starts from the season unchanged. A week is kept once it, or a later one, has a
// started match or a date of today or earlier. A no-play night that has passed is kept too, so a
// rebuild never puts a week on a past date.
func newSeasonPlan(season seasonState, change SeasonChange) *seasonPlan {
	plan := &seasonPlan{
		Change:     change,
		NightCount: int(season.Schedule.NightCount),
		Seed:       season.Schedule.Seed,
		Weeks:      season.Weeks,
		Matches:    slices.Clone(season.Matches),
	}
	for _, match := range season.Matches {
		if match.isLocked() {
			plan.KeptWeekNo = max(plan.KeptWeekNo, int(match.WeekNo))
		}
	}
	for _, week := range season.Weeks {
		if week.WeekNo != nil && !week.PlayDate.After(season.Today) {
			plan.KeptWeekNo = max(plan.KeptWeekNo, int(*week.WeekNo))
		}
	}
	for _, week := range season.Weeks {
		isKeptWeek := week.WeekNo != nil && int(*week.WeekNo) <= plan.KeptWeekNo
		if (isKeptWeek || !week.PlayDate.After(season.Today)) && week.PlayDate.After(plan.KeptUntil) {
			plan.KeptUntil = week.PlayDate
		}
	}

	// A team added to the division plays only once it joins the season.
	playing := map[string]bool{}
	for _, match := range season.Matches {
		for _, teamID := range match.teamIDs() {
			playing[teamID] = true
		}
	}
	for _, team := range season.Teams {
		if team.Status == TeamStatusActive && playing[team.ID] {
			plan.Teams = append(plan.Teams, team)
		}
	}
	return plan
}

func (p *seasonPlan) isKept(match ScheduleMatch) bool { return int(match.WeekNo) <= p.KeptWeekNo }

// rebuild plans every week after the kept ones again, for p.Teams and p.NightCount.
func (p *seasonPlan) rebuild(season seasonState) error {
	if p.NightCount < max(p.KeptWeekNo, 1) || p.NightCount > maxNightCount {
		return invalidScheduleError(fmt.Sprintf("night_count must be between %d and %d", max(p.KeptWeekNo, 1), maxNightCount))
	}
	if len(p.Teams) < minTeamsPerSchedule {
		return invalidScheduleError(fmt.Sprintf("the season needs at least %d active teams", minTeamsPerSchedule))
	}
	p.Seed = p.Change.Seed

	firstDate := season.Schedule.FirstPlayDate
	if !p.KeptUntil.IsZero() {
		firstDate = p.KeptUntil.AddDate(0, 0, daysPerWeek)
	}
	weekCount := p.NightCount - p.KeptWeekNo
	if fitting := countFittingWeeks(firstDate, season.Division.SessionEndsOn, season.NoPlayReasons); weekCount > fitting {
		return tooManyNightsError(p.KeptWeekNo + fitting)
	}
	nights := buildCalendar(firstDate, p.KeptWeekNo+1, weekCount, season.NoPlayReasons)
	keptWeeks := slices.DeleteFunc(slices.Clone(season.Weeks), func(week ScheduleWeek) bool { return week.PlayDate.After(p.KeptUntil) })
	p.Weeks = slices.Concat(keptWeeks, newScheduleWeeks(nights))

	kept := slices.DeleteFunc(slices.Clone(p.Matches), func(match ScheduleMatch) bool { return !p.isKept(match) })
	generatorTeams := make([]generatorTeam, 0, len(p.Teams))
	for _, team := range p.Teams {
		generatorTeams = append(generatorTeams, newGeneratorTeam(team.scheduleTeam()))
	}
	planned := generateMatches(generatorParams{
		Teams: generatorTeams, FirstWeekNo: p.KeptWeekNo + 1, WeekCount: weekCount, History: newPlannedMatches(kept), Seed: p.Seed,
	})
	rebuilt, err := p.newRebuiltMatches(season, planned, nights)
	if err != nil {
		return err
	}
	p.Matches = slices.Concat(kept, rebuilt)
	return nil
}

// newRebuiltMatches reuses the row of a week's match that comes out with the same two sides, so
// it keeps its id.
func (p *seasonPlan) newRebuiltMatches(season seasonState, planned []plannedMatch, nights []calendarNight) ([]ScheduleMatch, error) {
	existing := map[plannedMatch]ScheduleMatch{}
	for _, match := range season.Matches {
		if !p.isKept(match) {
			existing[newPlannedMatch(match)] = match
		}
	}
	startsByWeekNo, err := getStartsByWeekNo(nights, season.Schedule.StartTime, season.Location)
	if err != nil {
		return nil, err
	}

	rebuilt := make([]ScheduleMatch, 0, len(planned))
	for _, plan := range planned {
		start := startsByWeekNo[plan.WeekNo]
		home, _ := season.findTeam(plan.HomeTeamID)

		match := existing[plan]
		match.WeekNo = int16(plan.WeekNo) //nolint:gosec // G115: at most maxNightCount
		if !match.ScheduledAt.Equal(start) {
			match.ScheduledAt = start
		}
		match.setHomeTeam(home)
		if plan.isBye() {
			match.Status = MatchStatusBye
			rebuilt = append(rebuilt, match)
			continue
		}
		away, _ := season.findTeam(plan.AwayTeamID)
		match.setAwayTeam(away)
		match.setVenue(home.venue())
		match.Status = MatchStatusScheduled
		if match.OriginalScheduledAt == nil || !match.OriginalScheduledAt.Equal(start) {
			match.OriginalScheduledAt = &start
		}
		rebuilt = append(rebuilt, match)
	}
	return rebuilt, nil
}

func newPlannedMatch(match ScheduleMatch) plannedMatch {
	planned := plannedMatch{WeekNo: int(match.WeekNo), HomeTeamID: match.HomeTeamID}
	if !match.isBye() {
		planned.AwayTeamID = *match.AwayTeamID
	}
	return planned
}

func newPlannedMatches(matches []ScheduleMatch) []plannedMatch {
	planned := make([]plannedMatch, 0, len(matches))
	for _, match := range matches {
		planned = append(planned, newPlannedMatch(match))
	}
	return planned
}

// isUpcoming is whether a match or bye is still to come, today's included.
func isUpcoming(match ScheduleMatch, season seasonState) bool {
	return !match.isLocked() && !localDate(match.ScheduledAt, season.Location).Before(season.Today)
}

// removeTeam gives the leaving team's opponents byes, in kept weeks too when a make-up is still to
// come. Mode REBUILD then plans the later weeks again.
func (p *seasonPlan) removeTeam(season seasonState) error {
	leaving, ok := season.findTeam(p.Change.TeamID)
	if !ok || leaving.Status != TeamStatusActive {
		return invalidScheduleError("change.team_id must be an active team of the division")
	}
	p.Teams = slices.DeleteFunc(p.Teams, func(team SeasonTeam) bool { return team.ID == leaving.ID })

	matches := make([]ScheduleMatch, 0, len(p.Matches))
	changedWeekNos := map[int16]bool{}
	for _, match := range p.Matches {
		if !slices.Contains(match.teamIDs(), leaving.ID) || !isUpcoming(match, season) {
			matches = append(matches, match)
			continue
		}
		if match.isBye() {
			continue
		}
		night, _, err := season.weekNight(match.WeekNo)
		if err != nil {
			return err
		}
		opponentID := match.HomeTeamID
		if opponentID == leaving.ID {
			opponentID = *match.AwayTeamID
		}
		match.setBye(opponentID, night)
		changedWeekNos[match.WeekNo] = true
		matches = append(matches, match)
	}
	p.Matches = matches

	canUseByes := !hasTwoByes(matches, changedWeekNos)
	if canUseByes {
		p.AllowedModes = append(p.AllowedModes, SeasonChangeModeByes)
	}
	if len(p.Teams) >= minTeamsPerSchedule {
		p.AllowedModes = append(p.AllowedModes, SeasonChangeModeRebuild)
	}

	switch p.Change.Mode {
	case SeasonChangeModeByes:
		if !canUseByes {
			return ErrRebuildRequired
		}
		return nil
	case SeasonChangeModeRebuild:
		return p.rebuild(season)
	default:
		return invalidScheduleError("change.mode must be BYES or REBUILD")
	}
}

func hasTwoByes(matches []ScheduleMatch, weekNos map[int16]bool) bool {
	byes := map[int16]int{}
	for _, match := range matches {
		if match.isBye() && weekNos[match.WeekNo] {
			byes[match.WeekNo]++
			if byes[match.WeekNo] > 1 {
				return true
			}
		}
	}
	return false
}

// addTeam puts a team that isn't in the later weeks into them: into their byes, or by a rebuild.
func (p *seasonPlan) addTeam(season seasonState) error {
	joining, ok := season.findTeam(p.Change.TeamID)
	if !ok {
		return invalidScheduleError("change.team_id must be a team of the division")
	}
	if slices.ContainsFunc(season.Matches, func(match ScheduleMatch) bool {
		return slices.Contains(match.teamIDs(), joining.ID) && (!p.isKept(match) || isUpcoming(match, season))
	}) {
		return invalidScheduleError("change.team_id is already in the coming weeks")
	}
	joining.Status = TeamStatusActive
	p.Teams = slices.DeleteFunc(p.Teams, func(team SeasonTeam) bool { return team.ID == joining.ID })
	p.Teams = append(p.Teams, joining)
	slices.SortFunc(p.Teams, func(first, second SeasonTeam) int { return compareTeamCodes(first, second) })

	filled, canFillByes := p.fillByes(joining)
	if canFillByes {
		p.AllowedModes = append(p.AllowedModes, SeasonChangeModeFillByes)
	}
	p.AllowedModes = append(p.AllowedModes, SeasonChangeModeRebuild)

	switch p.Change.Mode {
	case SeasonChangeModeFillByes:
		if !canFillByes {
			return ErrRebuildRequired
		}
		p.Matches = filled
		return nil
	case SeasonChangeModeRebuild:
		return p.rebuild(season)
	default:
		return invalidScheduleError("change.mode must be FILL_BYES or REBUILD")
	}
}

func compareTeamCodes(first, second SeasonTeam) int {
	switch {
	case first.Code < second.Code:
		return -1
	case first.Code > second.Code:
		return 1
	default:
		return 0
	}
}

// fillByes gives joining the bye of each week after the kept ones, choosing the sides as the
// generator does. It is false when a week has no bye, or no week is left.
func (p *seasonPlan) fillByes(joining SeasonTeam) ([]ScheduleMatch, bool) {
	teams := make([]generatorTeam, 0, len(p.Teams))
	teamByID := make(map[string]SeasonTeam, len(p.Teams))
	for _, team := range p.Teams {
		teams = append(teams, newGeneratorTeam(team.scheduleTeam()))
		teamByID[team.ID] = team
	}
	planner := newSchedulePlanner(teams, nil)

	matches := slices.Clone(p.Matches)
	hasLaterWeek := false
	for weekNo := 1; weekNo <= p.NightCount; weekNo++ {
		byeIndex := -1
		hosted := map[string]int{}
		for index, match := range matches {
			if int(match.WeekNo) != weekNo {
				continue
			}
			if _, isPlaying := teamByID[match.HomeTeamID]; match.isBye() && isPlaying && !p.isKept(match) {
				byeIndex = index
				continue
			}
			planner.record(newPlannedMatch(match))
			if !match.isBye() {
				planner.recordVenue(match.HomeTeamID, hosted)
			}
		}
		if weekNo <= p.KeptWeekNo {
			continue
		}
		hasLaterWeek = true
		if byeIndex < 0 {
			return nil, false
		}

		sides := planner.assignSides(teamPair{matches[byeIndex].HomeTeamID, joining.ID}, hosted)
		planner.record(sides)
		home := teamByID[sides.HomeTeamID]
		match := &matches[byeIndex]
		match.setHomeTeam(home)
		match.setAwayTeam(teamByID[sides.AwayTeamID])
		match.setVenue(home.venue())
		match.Status, match.OriginalScheduledAt = MatchStatusScheduled, common.Pointer(match.ScheduledAt)
	}
	return matches, hasLaterWeek
}

// moveTeamVenue moves the team's home matches still to come, wherever each one is now.
func (p *seasonPlan) moveTeamVenue(season seasonState, venue *ScheduleVenue) error {
	index := slices.IndexFunc(p.Teams, func(team SeasonTeam) bool { return team.ID == p.Change.TeamID })
	if index < 0 {
		return invalidScheduleError("change.team_id must be an active team in the schedule")
	}
	if venue == nil {
		return invalidScheduleError("change.venue_id must be a venue")
	}
	if current := p.Teams[index].VenueID; current != nil && *current == venue.ID {
		return invalidScheduleError("change.venue_id is already the team's venue")
	}
	p.Teams = slices.Clone(p.Teams)
	team := &p.Teams[index]
	team.VenueID, team.VenueName, team.VenueAddress, team.VenueMatchesPerNight = &venue.ID, &venue.Name, venue.Address, venue.MatchesPerNight

	for index := range p.Matches {
		match := &p.Matches[index]
		if match.HomeTeamID == p.Change.TeamID && !match.isBye() && isUpcoming(*match, season) {
			match.setVenue(venue)
		}
	}
	return nil
}

// findPlanIssues checks the season as it would be after the plan.
func findPlanIssues(season seasonState, plan seasonPlan, venueLoads []VenueLoad) []ScheduleIssue {
	teams := make([]ScheduleTeam, 0, len(plan.Teams))
	for _, team := range plan.Teams {
		teams = append(teams, team.scheduleTeam())
	}
	return findScheduleIssues(scheduleCheckInput{
		Division:      season.Division,
		Schedule:      season.Schedule,
		Weeks:         plan.Weeks,
		Matches:       plan.Matches,
		ActiveTeams:   teams,
		NoPlayReasons: season.NoPlayReasons,
		VenueLoads:    venueLoads,
		Location:      season.Location,
		Today:         season.Today,
	})
}

// newPlanVenueLoads adds the plan's matches to the other divisions' at each venue with a limit.
func newPlanVenueLoads(matches []ScheduleMatch, venues []ScheduleVenue, otherNights []VenueNight, location *time.Location) []VenueLoad {
	limits := map[string]int16{}
	for _, venue := range venues {
		if venue.MatchesPerNight != nil {
			limits[venue.ID] = *venue.MatchesPerNight
		}
	}
	type venueDate struct {
		venueID string
		date    time.Time
	}
	otherCounts := map[venueDate]int64{}
	for _, night := range otherNights {
		otherCounts[venueDate{night.VenueID, night.PlayDate}] = night.MatchCount
	}

	var loads []VenueLoad
	indexes := map[venueDate]int{}
	for _, match := range matches {
		if match.isBye() || match.VenueID == nil {
			continue
		}
		limit, hasLimit := limits[*match.VenueID]
		if !hasLimit {
			continue
		}
		key := venueDate{*match.VenueID, localDate(match.ScheduledAt, location)}
		index, ok := indexes[key]
		if !ok {
			index = len(loads)
			indexes[key] = index
			loads = append(loads, VenueLoad{
				VenueID: key.venueID, PlayDate: key.date, WeekNo: match.WeekNo, MatchCount: otherCounts[key], MatchesPerNight: limit,
			})
		}
		loads[index].MatchCount++
	}
	return loads
}

// hashSeasonPlan identifies the season a plan ends in. Every row counts, kept ones too, so a night
// that starts between the preview and the apply changes it.
func hashSeasonPlan(plan seasonPlan) (string, error) {
	type hashedMatch struct {
		ID, HomeTeamID        string
		AwayTeamID, VenueID   *string
		WeekNo                int16
		Status                MatchStatus
		ScheduledAt, Original int64
	}
	matches := make([]hashedMatch, 0, len(plan.Matches))
	for _, match := range plan.Matches {
		hashed := hashedMatch{
			ID: match.ID, HomeTeamID: match.HomeTeamID, AwayTeamID: match.AwayTeamID, VenueID: match.VenueID,
			WeekNo: match.WeekNo, Status: match.Status, ScheduledAt: match.ScheduledAt.Unix(),
		}
		if match.OriginalScheduledAt != nil {
			hashed.Original = match.OriginalScheduledAt.Unix()
		}
		matches = append(matches, hashed)
	}
	body, err := json.Marshal([]any{plan.Change, plan.KeptWeekNo, plan.NightCount, plan.Seed, plan.Weeks, matches})
	if err != nil {
		return "", fmt.Errorf("schedules: hash season plan: %w", err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// seasonLogEntry is the season's numbers and each row the plan changes, before and after.
func seasonLogEntry(season seasonState, plan seasonPlan) (before, after map[string]any) {
	beforeMatches, afterMatches := []map[string]any{}, []map[string]any{}
	for _, change := range plan.Changes {
		if change.Before != nil {
			beforeMatches = append(beforeMatches, matchSnapshot(*change.Before))
		}
		if change.After != nil {
			afterMatches = append(afterMatches, matchSnapshot(*change.After))
		}
	}
	before = map[string]any{"night_count": season.Schedule.NightCount, "matches": beforeMatches}
	after = map[string]any{"night_count": plan.NightCount, "matches": afterMatches, "kept_through_week": plan.KeptWeekNo}
	if plan.Change.Mode != "" {
		after["mode"] = plan.Change.Mode
	}
	if team, ok := season.findTeam(plan.Change.TeamID); ok {
		after["team"] = ScheduleTeamResponse{ID: team.ID, Code: team.Code, Name: team.Name}
	}
	return before, after
}
