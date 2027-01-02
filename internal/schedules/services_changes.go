package schedules

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	minReasonLength = 5
	maxReasonLength = 300
)

func (s *service) UpdateMatchByID(ctx context.Context, userID, divisionID, matchID string, params UpdateMatchServiceParams) (*ScheduleDetail, error) {
	if err := validateMatchIDs(params.HomeTeamID, params.AwayTeamID, params.VenueID); err != nil {
		return nil, err
	}
	reason, err := parseReason(params.Reason)
	if err != nil {
		return nil, err
	}

	return s.changeSchedule(ctx, divisionID, params.Version, func(txCtx context.Context, season seasonState) (*DivisionSchedule, error) {
		changes, err := s.planMatchUpdate(txCtx, season, matchID, params)
		if err != nil {
			return nil, err
		}
		checks, err := s.checkMatchChanges(txCtx, season, changes, params.CaptainsAgreed)
		if err != nil {
			return nil, err
		}
		if err := requireAllowedEdit(*checks, reason); err != nil {
			return nil, err
		}
		return &season.Schedule, s.saveMatchChanges(txCtx, season, changes, matchChangeLog{
			Action: scheduleActionMatchUpdate, Reason: reason, Warnings: checks.Warnings, UserID: userID,
		})
	})
}

// CheckMatchUpdate answers what UpdateMatchByID would refuse or ask a reason for, and saves nothing.
func (s *service) CheckMatchUpdate(ctx context.Context, divisionID, matchID string, params UpdateMatchServiceParams) (*MatchEditChecks, *time.Location, error) {
	if err := validateMatchIDs(params.HomeTeamID, params.AwayTeamID, params.VenueID); err != nil {
		return nil, nil, err
	}
	season, err := s.loadSeason(ctx, divisionID, params.Version)
	if err != nil {
		return nil, nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	changes, err := s.planMatchUpdate(ctx, *season, matchID, params)
	if err != nil {
		return nil, nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	checks, err := s.checkMatchChanges(ctx, *season, changes, params.CaptainsAgreed)
	return checks, season.Location, err
}

func (s *service) planMatchUpdate(ctx context.Context, season seasonState, matchID string, params UpdateMatchServiceParams) ([]matchChange, error) {
	venue, err := s.getRequestedVenue(ctx, "venue_id", params.VenueID)
	if err != nil {
		return nil, err
	}
	return planMatchUpdate(season, matchID, params, venue)
}

func (s *service) CreateMatch(ctx context.Context, userID, divisionID string, params CreateMatchServiceParams) (*ScheduleDetail, error) {
	if err := validateMatchIDs(&params.HomeTeamID, params.AwayTeamID, params.VenueID); err != nil {
		return nil, err
	}
	if params.WeekNo < 1 || params.WeekNo > maxNightCount {
		return nil, invalidScheduleError("week_no must be a week of the schedule")
	}
	reason, err := parseReason(params.Reason)
	if err != nil {
		return nil, err
	}

	return s.changeSchedule(ctx, divisionID, params.Version, func(txCtx context.Context, season seasonState) (*DivisionSchedule, error) {
		venue, err := s.getRequestedVenue(txCtx, "venue_id", params.VenueID)
		if err != nil {
			return nil, err
		}
		changes, err := planMatchCreate(season, params, venue)
		if err != nil {
			return nil, err
		}
		checks, err := s.checkMatchChanges(txCtx, season, changes, params.CaptainsAgreed)
		if err != nil {
			return nil, err
		}
		if err := requireAllowedEdit(*checks, reason); err != nil {
			return nil, err
		}
		return &season.Schedule, s.saveMatchChanges(txCtx, season, changes, matchChangeLog{
			Action: scheduleActionMatchAdd, Reason: reason, Warnings: checks.Warnings, UserID: userID,
		})
	})
}

func (s *service) DeleteMatchByID(ctx context.Context, userID, divisionID, matchID string, version int32, rawReason string) (*ScheduleDetail, error) {
	reason, err := parseReason(rawReason)
	if err != nil {
		return nil, err
	}
	return s.changeSchedule(ctx, divisionID, version, func(txCtx context.Context, season seasonState) (*DivisionSchedule, error) {
		changes, err := planMatchDelete(season, matchID)
		if err != nil {
			return nil, err
		}
		if season.isPublished() && reason == "" {
			return nil, ErrReasonRequired
		}
		return &season.Schedule, s.saveMatchChanges(txCtx, season, changes, matchChangeLog{
			Action: scheduleActionMatchDelete, Reason: reason, UserID: userID,
		})
	})
}

// changeSchedule runs one change with the division and its matches locked, then adds 1 to the
// version. The match locks make a night that is starting wait, or be seen as started.
func (s *service) changeSchedule(ctx context.Context, divisionID string, version int32,
	change func(txCtx context.Context, season seasonState) (*DivisionSchedule, error),
) (*ScheduleDetail, error) {
	var detail *ScheduleDetail
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.LockDivisionByID(txCtx, divisionID); err != nil {
			return err
		}
		if err := s.repo.LockMatchesByDivisionID(txCtx, divisionID); err != nil {
			return err
		}
		season, err := s.loadSeason(txCtx, divisionID, version)
		if err != nil {
			return err
		}
		schedule, err := change(txCtx, *season)
		if err != nil {
			return err
		}
		if err := s.repo.UpdateScheduleByDivisionID(txCtx, *schedule); err != nil {
			return err
		}
		detail, err = s.getScheduleDetail(txCtx, divisionID)
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	return detail, nil
}

func (s *service) loadSeason(ctx context.Context, divisionID string, version int32) (*seasonState, error) {
	division, err := s.repo.GetSchedulingDivisionByID(ctx, divisionID)
	if err != nil {
		return nil, err
	}
	schedule, err := s.repo.GetScheduleByDivisionID(ctx, divisionID)
	if err != nil {
		return nil, err
	}
	if schedule.Version != version {
		return nil, ErrScheduleVersionStale
	}

	season := &seasonState{Division: *division, Schedule: *schedule}
	if season.Location, err = loadLocation(division.Timezone); err != nil {
		return nil, err
	}
	season.Today = localDate(s.now(), season.Location)
	if season.Weeks, err = s.repo.ListScheduleWeeksByDivisionID(ctx, divisionID); err != nil {
		return nil, err
	}
	if season.Matches, err = s.repo.ListScheduleMatchesByDivisionID(ctx, divisionID); err != nil {
		return nil, err
	}
	if season.Teams, err = s.repo.ListSeasonTeamsByDivisionID(ctx, divisionID); err != nil {
		return nil, err
	}
	season.NoPlayReasons, err = s.getNoPlayReasons(ctx, divisionID)
	return season, err
}

// checkMatchChanges holds an edit of a published match to the make-up rules; a draft has none.
// changes[0] is the match itself.
func (s *service) checkMatchChanges(ctx context.Context, season seasonState, changes []matchChange, captainsAgreed bool) (*MatchEditChecks, error) {
	checks := &MatchEditChecks{}
	if !season.isPublished() {
		return checks, nil
	}
	if len(changes) > 1 && changes[0].Before != nil {
		checks.Swap = &changes[1]
	}
	match := *changes[0].After
	if match.isBye() {
		return checks, nil
	}

	night, _, err := season.weekNight(match.WeekNo)
	if err != nil {
		return nil, err
	}
	move := matchMove{
		IsNew:           changes[0].Before == nil,
		CurrentStart:    night,
		OriginalStart:   night,
		NewStart:        match.ScheduledAt,
		SessionStartsOn: season.Division.SessionStartsOn,
		SessionEndsOn:   season.Division.SessionEndsOn,
		CaptainsAgreed:  captainsAgreed,
		HasTeamClash:    hasTeamClash(season, changes),
	}
	if before := changes[0].Before; before != nil {
		move.CurrentStart = before.ScheduledAt
		if before.OriginalScheduledAt != nil {
			move.OriginalStart = *before.OriginalScheduledAt
		}
	}
	if move.IsVenueOverLimit, err = s.isVenueOverLimit(ctx, season, changes); err != nil {
		return nil, err
	}
	if checks.ClashingPlayers, err = s.listClashingPlayers(ctx, season, changes); err != nil {
		return nil, err
	}
	move.HasPlayerClash = len(checks.ClashingPlayers) > 0
	checks.Blocks, checks.Warnings = checkMatchMove(move, s.now(), season.Location)
	return checks, nil
}

// listClashingPlayers is the players of any team the changes give a new date, who play for another
// team that date.
func (s *service) listClashingPlayers(ctx context.Context, season seasonState, changes []matchChange) ([]ClashingPlayer, error) {
	var clashing []ClashingPlayer
	for _, change := range changes {
		if change.After == nil || change.After.isBye() {
			continue
		}
		teamIDs := teamsOnNewDate(changes, *change.After, season.Location)
		if len(teamIDs) == 0 {
			continue
		}
		players, err := s.repo.ListClashingPlayers(ctx, teamIDs, localDate(change.After.ScheduledAt, season.Location))
		if err != nil {
			return nil, err
		}
		for _, player := range players {
			if !slices.Contains(clashing, player) {
				clashing = append(clashing, player)
			}
		}
	}
	return clashing, nil
}

// isVenueOverLimit is whether a changed match is on a night its venue can't host, counting every
// division.
func (s *service) isVenueOverLimit(ctx context.Context, season seasonState, changes []matchChange) (bool, error) {
	loads, err := s.getPlannedVenueLoads(ctx, season, applyMatchChanges(season.Matches, changes))
	if err != nil {
		return false, err
	}
	for _, change := range changes {
		if change.After == nil || change.After.VenueID == nil {
			continue
		}
		date := localDate(change.After.ScheduledAt, season.Location)
		if slices.ContainsFunc(loads, func(load VenueLoad) bool {
			return load.VenueID == *change.After.VenueID && load.PlayDate.Equal(date) && load.MatchCount > int64(load.MatchesPerNight)
		}) {
			return true, nil
		}
	}
	return false, nil
}

func (s *service) getPlannedVenueLoads(ctx context.Context, season seasonState, matches []ScheduleMatch) ([]VenueLoad, error) {
	venueIDs := []string{}
	for _, match := range matches {
		if match.VenueID != nil && !slices.Contains(venueIDs, *match.VenueID) {
			venueIDs = append(venueIDs, *match.VenueID)
		}
	}
	venues, err := s.repo.ListScheduleVenuesByIDs(ctx, venueIDs)
	if err != nil {
		return nil, err
	}
	otherNights, err := s.repo.ListOtherVenueNights(ctx, season.Division.ID, venueIDs)
	if err != nil {
		return nil, err
	}
	return newPlanVenueLoads(matches, venues, otherNights, season.Location), nil
}

func requireAllowedEdit(checks MatchEditChecks, reason string) error {
	for _, block := range checks.Blocks {
		switch block {
		case MoveTeamClash:
			return ErrTeamHasMatch
		case MoveDateInPast:
			return invalidScheduleError("scheduled_date can't be in the past")
		default:
			return invalidScheduleError("scheduled_date must be inside the session")
		}
	}
	if len(checks.Warnings) > 0 && reason == "" {
		return handler.ErrorWithMessage(handler.CodeScheduleReasonRequired,
			"a reason is required: "+common.JoinStrings(checks.Warnings, ", "), ErrReasonRequired)
	}
	return nil
}

type matchChangeLog struct {
	Action   string
	Reason   string
	Warnings []MoveCheckCode
	UserID   string
}

// saveMatchChanges writes the rows and, once published, a log line for each.
func (s *service) saveMatchChanges(ctx context.Context, season seasonState, changes []matchChange, log matchChangeLog) error {
	addedIDs, err := s.writeMatchChanges(ctx, season.Division.ID, changes)
	if err != nil || !season.isPublished() {
		return err
	}

	warnings := []string{}
	for _, warning := range log.Warnings {
		warnings = append(warnings, string(warning))
	}
	for _, change := range changes {
		// A bye that an added match replaces is part of that match's line.
		if log.Action == scheduleActionMatchAdd && change.After == nil {
			continue
		}
		before, after := matchLogEntry(change)
		entry := scheduleChange{
			DivisionID: season.Division.ID, Action: log.Action, Before: before, After: after,
			Reason: log.Reason, OverriddenWarnings: warnings, ChangedBy: log.UserID,
		}
		if change.Before != nil {
			entry.TeamMatchID = &change.Before.ID
		} else {
			entry.TeamMatchID = &addedIDs[0]
		}
		if err := s.repo.CreateScheduleChange(ctx, entry); err != nil {
			return err
		}
	}
	return nil
}

// writeMatchChanges returns the ids of the added rows, in no order.
func (s *service) writeMatchChanges(ctx context.Context, divisionID string, changes []matchChange) ([]string, error) {
	var (
		removedIDs     []string
		updated, added []ScheduleMatch
	)
	for _, change := range changes {
		switch {
		case change.After == nil:
			removedIDs = append(removedIDs, change.Before.ID)
		case change.Before == nil:
			added = append(added, *change.After)
		default:
			updated = append(updated, *change.After)
		}
	}
	if err := s.repo.DeleteScheduleMatchesByIDs(ctx, divisionID, removedIDs); err != nil {
		return nil, err
	}
	if err := s.repo.UpdateScheduleMatches(ctx, divisionID, updated); err != nil {
		return nil, err
	}
	return s.repo.CreateScheduleMatches(ctx, divisionID, added)
}

func (s *service) PreviewSeasonChange(ctx context.Context, divisionID string, version int32, change SeasonChange) (*SeasonChangePreview, error) {
	if err := validateSeasonChange(&change); err != nil {
		return nil, err
	}
	season, err := s.loadSeason(ctx, divisionID, version)
	if err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	preview, err := s.planSeasonChange(ctx, *season, change)
	if err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	return preview, nil
}

func (s *service) planSeasonChange(ctx context.Context, season seasonState, change SeasonChange) (*SeasonChangePreview, error) {
	if !season.isPublished() {
		return nil, ErrScheduleNotPublished
	}
	var venue *ScheduleVenue
	if change.Kind == SeasonChangeTeamVenue {
		var err error
		if venue, err = s.getRequestedVenue(ctx, "change.venue_id", &change.VenueID); err != nil {
			return nil, err
		}
	}
	plan, err := planSeasonChange(season, change, venue)
	if err != nil {
		return nil, err
	}
	venueLoads, err := s.getPlannedVenueLoads(ctx, season, plan.Matches)
	if err != nil {
		return nil, err
	}
	hash, err := hashSeasonPlan(*plan)
	if err != nil {
		return nil, err
	}
	return &SeasonChangePreview{Plan: *plan, Issues: findPlanIssues(season, *plan, venueLoads), Hash: hash, Location: season.Location}, nil
}

// ApplySeasonChange works the change out again under the locks and saves it only when it comes out
// as previewed.
func (s *service) ApplySeasonChange(ctx context.Context, userID, divisionID string, params ApplySeasonChangeServiceParams) (*ScheduleDetail, error) {
	if err := validateSeasonChange(&params.Change); err != nil {
		return nil, err
	}
	reason, err := parseReason(params.Reason)
	if err != nil {
		return nil, err
	}

	return s.changeSchedule(ctx, divisionID, params.Version, func(txCtx context.Context, season seasonState) (*DivisionSchedule, error) {
		preview, err := s.planSeasonChange(txCtx, season, params.Change)
		if err != nil {
			return nil, err
		}
		if preview.Hash != params.PreviewHash {
			return nil, ErrPreviewStale
		}
		// A kept make-up can land on a team's new night; it has to be moved first.
		if slices.ContainsFunc(preview.Issues, func(issue ScheduleIssue) bool { return issue.Code == IssueTeamClash }) {
			return nil, ErrTeamHasMatch
		}
		if err := s.saveSeasonPlan(txCtx, season, preview.Plan); err != nil {
			return nil, err
		}

		before, after := seasonLogEntry(season, preview.Plan)
		if err := s.repo.CreateScheduleChange(txCtx, scheduleChange{
			DivisionID: divisionID, Action: string(params.Change.Kind), Before: before, After: after,
			Reason: reason, OverriddenWarnings: distinctIssueCodes(preview.Issues), ChangedBy: userID,
		}); err != nil {
			return nil, err
		}
		schedule := season.Schedule
		schedule.NightCount = int16(preview.Plan.NightCount) //nolint:gosec // G115: at most maxNightCount
		schedule.Seed = preview.Plan.Seed
		return &schedule, nil
	})
}

func (s *service) saveSeasonPlan(ctx context.Context, season seasonState, plan seasonPlan) error {
	divisionID := season.Division.ID
	switch plan.Change.Kind {
	case SeasonChangeTeamLeave:
		if err := s.repo.UpdateTeamStatus(ctx, divisionID, plan.Change.TeamID, TeamStatusInactive); err != nil {
			return err
		}
	case SeasonChangeTeamJoin:
		if err := s.repo.UpdateTeamStatus(ctx, divisionID, plan.Change.TeamID, TeamStatusActive); err != nil {
			return err
		}
	case SeasonChangeTeamVenue:
		if err := s.repo.UpdateTeamVenue(ctx, divisionID, plan.Change.TeamID, plan.Change.VenueID); err != nil {
			return err
		}
	}

	if plan.Change.Kind == SeasonChangeRebuild || plan.Change.Mode == SeasonChangeModeRebuild {
		if err := s.repo.DeleteScheduleWeeksAfter(ctx, divisionID, plan.KeptUntil); err != nil {
			return err
		}
		laterWeeks := slices.DeleteFunc(slices.Clone(plan.Weeks), func(week ScheduleWeek) bool { return !week.PlayDate.After(plan.KeptUntil) })
		if err := s.repo.CreateScheduleWeeks(ctx, divisionID, laterWeeks); err != nil {
			return err
		}
	}
	_, err := s.writeMatchChanges(ctx, divisionID, plan.Changes)
	return err
}

func (s *service) ListScheduleChangesByDivisionID(ctx context.Context, params ListScheduleChangesServiceParams) (*model.CursorResponse[ScheduleChange], error) {
	if err := params.Page.Normalise(scheduleChangeSort); err != nil {
		return nil, err
	}
	if after := params.Page.After; after != nil {
		if _, err := time.Parse(time.RFC3339Nano, after.LastValue); err != nil || common.ValidateUUID(after.LastID) != nil {
			return nil, model.InvalidCursorError()
		}
	}
	if _, err := s.repo.GetSchedulingDivisionByID(ctx, params.DivisionID); err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}

	changes, err := s.repo.ListScheduleChangesByDivisionID(ctx, params)
	if err != nil {
		return nil, err
	}
	return model.NewCursorResponse(changes, params.Page.Limit, func(change ScheduleChange) model.Cursor {
		return model.Cursor{Sort: scheduleChangeSort.String(), LastValue: change.CreatedAt.Format(time.RFC3339Nano), LastID: change.ID}
	}), nil
}

// getRequestedVenue is nil when no venue was sent.
func (s *service) getRequestedVenue(ctx context.Context, field string, venueID *string) (*ScheduleVenue, error) {
	if venueID == nil {
		return nil, nil
	}
	venues, err := s.repo.ListScheduleVenuesByIDs(ctx, []string{*venueID})
	if err != nil {
		return nil, err
	}
	if len(venues) == 0 {
		return nil, invalidScheduleError(field + " must be a venue")
	}
	return &venues[0], nil
}

// parseReason allows no reason; whether one is needed depends on the change.
func parseReason(raw string) (string, error) {
	reason := strings.TrimSpace(raw)
	if length := utf8.RuneCountInString(reason); reason != "" && (length < minReasonLength || length > maxReasonLength) {
		return "", invalidScheduleError(fmt.Sprintf("reason must be %d to %d characters", minReasonLength, maxReasonLength))
	}
	return reason, nil
}

// normaliseID checks *id in place, so it compares equal to an id read from the database.
func normaliseID(field string, id *string) error {
	normalised, err := common.NormaliseUUID(*id)
	if err != nil {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, field+" must be a valid uuid", err)
	}
	*id = normalised
	return nil
}

func validateMatchIDs(homeTeamID, awayTeamID, venueID *string) error {
	for _, param := range []struct {
		field string
		id    *string
	}{{"home_team_id", homeTeamID}, {"away_team_id", awayTeamID}, {"venue_id", venueID}} {
		if param.id == nil {
			continue
		}
		if err := normaliseID(param.field, param.id); err != nil {
			return err
		}
	}
	return nil
}

func validateSeasonChange(change *SeasonChange) error {
	if change.Kind != SeasonChangeRebuild {
		if err := normaliseID("change.team_id", &change.TeamID); err != nil {
			return err
		}
	}
	if change.Kind == SeasonChangeTeamVenue {
		return normaliseID("change.venue_id", &change.VenueID)
	}
	return nil
}
