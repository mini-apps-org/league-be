package schedules

import (
	"context"
	"errors"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

// GetPlayerSchedule is the caller's teams in the active session, their next match, and what
// each team does in the 7 days from today, which hold exactly one league night per division.
func (s *service) GetPlayerSchedule(ctx context.Context, userID string) (*PlayerSchedule, error) {
	session, err := s.repo.GetActiveSession(ctx)
	if errors.Is(err, ErrNoActiveSession) {
		return &PlayerSchedule{}, nil
	}
	if err != nil {
		return nil, err
	}
	location, err := loadLocation(session.Timezone)
	if err != nil {
		return nil, err
	}

	schedule := &PlayerSchedule{Session: session, Location: location}
	if schedule.Teams, err = s.repo.ListPlayerTeamsByUserID(ctx, session.ID, userID); err != nil {
		return nil, err
	}
	if len(schedule.Teams) == 0 {
		return schedule, nil
	}
	teamIDs := make([]string, 0, len(schedule.Teams))
	for _, team := range schedule.Teams {
		teamIDs = append(teamIDs, team.ID)
	}

	today := localDate(s.now(), location)
	schedule.NextMatch, err = s.repo.GetNextMatchByTeamIDs(ctx, teamIDs, today, session.Timezone)
	if err != nil && !errors.Is(err, ErrNoNextMatch) {
		return nil, err
	}
	if schedule.ThisWeek, err = s.repo.ListTeamWeeks(ctx, teamIDs, today, today.AddDate(0, 0, daysPerWeek-1)); err != nil {
		return nil, err
	}
	return schedule, nil
}

// GetDivisionSeason answers the same for a draft as for no schedule, so a player can't tell
// that a draft exists.
func (s *service) GetDivisionSeason(ctx context.Context, divisionID string) (*DivisionSeason, error) {
	division, err := s.repo.GetSchedulingDivisionByID(ctx, divisionID)
	if err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	location, err := loadLocation(division.Timezone)
	if err != nil {
		return nil, err
	}
	season := &DivisionSeason{DivisionID: division.ID, Location: location}

	schedule, err := s.repo.GetScheduleByDivisionID(ctx, divisionID)
	if err != nil && !errors.Is(err, ErrScheduleNotFound) {
		return nil, err
	}
	if schedule == nil || schedule.Status != ScheduleStatusPublished {
		return season, nil
	}
	season.IsPublished = true

	if season.Weeks, err = s.repo.ListScheduleWeeksByDivisionID(ctx, divisionID); err != nil {
		return nil, err
	}
	if season.Matches, err = s.repo.ListScheduleMatchesByDivisionID(ctx, divisionID); err != nil {
		return nil, err
	}

	today := localDate(s.now(), location)
	for _, week := range season.Weeks {
		if week.Kind != WeekKindRegular {
			continue
		}
		season.CurrentWeekNo = common.OptionalInt(week.WeekNo)
		if !week.PlayDate.Before(today) {
			break
		}
	}
	return season, nil
}
