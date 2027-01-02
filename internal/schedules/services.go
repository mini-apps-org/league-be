package schedules

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/db"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	maxNightCount       = 60
	minTeamsPerSchedule = 2
)

type Service interface {
	ListSessionSchedules(ctx context.Context, sessionID string) ([]ScheduleDetail, error)
	GetScheduleByDivisionID(ctx context.Context, divisionID string) (*ScheduleDetail, error)
	GenerateSchedule(ctx context.Context, divisionID string, params GenerateScheduleServiceParams) (*ScheduleDetail, error)
	DeleteDraftSchedule(ctx context.Context, divisionID string, version int32) error
	PublishSchedule(ctx context.Context, userID, divisionID string, version int32) (*ScheduleDetail, error)

	CreateMatch(ctx context.Context, userID, divisionID string, params CreateMatchServiceParams) (*ScheduleDetail, error)
	UpdateMatchByID(ctx context.Context, userID, divisionID, matchID string, params UpdateMatchServiceParams) (*ScheduleDetail, error)
	DeleteMatchByID(ctx context.Context, userID, divisionID, matchID string, version int32, reason string) (*ScheduleDetail, error)
	CheckMatchUpdate(ctx context.Context, divisionID, matchID string, params UpdateMatchServiceParams) (*MatchEditChecks, *time.Location, error)
	PreviewSeasonChange(ctx context.Context, divisionID string, version int32, change SeasonChange) (*SeasonChangePreview, error)
	ApplySeasonChange(ctx context.Context, userID, divisionID string, params ApplySeasonChangeServiceParams) (*ScheduleDetail, error)
	ListScheduleChangesByDivisionID(ctx context.Context, params ListScheduleChangesServiceParams) (*model.CursorResponse[ScheduleChange], error)

	ListSessionNoPlayDates(ctx context.Context, sessionID string) ([]SessionNoPlayDate, error)
	ReplaceSessionNoPlayDates(ctx context.Context, userID, sessionID string, params []NoPlayDateServiceParams) (*SessionNoPlayDatesResult, error)
	ListDivisionNoPlayDates(ctx context.Context, divisionID string) ([]DivisionNoPlayDate, error)
	ReplaceDivisionNoPlayDates(ctx context.Context, userID, divisionID string, params []NoPlayDateServiceParams) ([]DivisionNoPlayDate, error)

	GetPlayerSchedule(ctx context.Context, userID string) (*PlayerSchedule, error)
	GetDivisionSeason(ctx context.Context, divisionID string) (*DivisionSeason, error)
}

type service struct {
	repo       Repository
	transactor db.Transactor
	logger     *slog.Logger
	now        func() time.Time
}

func NewService(repo Repository, transactor db.Transactor, logger *slog.Logger) Service {
	return &service{
		repo:       repo,
		transactor: transactor,
		logger:     logger.With(slog.String("component", "schedules.service")),
		now:        time.Now,
	}
}

// ListSessionSchedules reads each division's schedule in full, because its issues are worked out
// from the matches. A session has a dozen divisions at most.
func (s *service) ListSessionSchedules(ctx context.Context, sessionID string) ([]ScheduleDetail, error) {
	if _, err := s.repo.GetSessionPeriodByID(ctx, sessionID); err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	divisions, err := s.repo.ListSchedulingDivisionsBySessionID(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	details := make([]ScheduleDetail, 0, len(divisions))
	for _, division := range divisions {
		detail, err := s.loadScheduleDetail(ctx, division)
		if err != nil {
			return nil, err
		}
		details = append(details, *detail)
	}
	return details, nil
}

func (s *service) GetScheduleByDivisionID(ctx context.Context, divisionID string) (*ScheduleDetail, error) {
	detail, err := s.getScheduleDetail(ctx, divisionID)
	return detail, handler.MapFeatureError(err, scheduleErrorMappings)
}

// GenerateSchedule replaces the whole draft, manual edits included.
func (s *service) GenerateSchedule(ctx context.Context, divisionID string, params GenerateScheduleServiceParams) (*ScheduleDetail, error) {
	firstPlayDate, err := parseDate("first_play_date", params.FirstPlayDate)
	if err != nil {
		return nil, err
	}
	if params.NightCount < 1 || params.NightCount > maxNightCount {
		return nil, invalidScheduleError(fmt.Sprintf("night_count must be between 1 and %d", maxNightCount))
	}

	var detail *ScheduleDetail
	err = s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.LockDivisionByID(txCtx, divisionID); err != nil {
			return err
		}
		if err := s.checkDraftVersion(txCtx, divisionID, params.Version); err != nil {
			return err
		}
		if err := s.createDraft(txCtx, divisionID, firstPlayDate, params); err != nil {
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

// checkDraftVersion lets a write through when version is that of the stored draft, or nil and
// nothing is stored yet.
func (s *service) checkDraftVersion(ctx context.Context, divisionID string, version *int32) error {
	schedule, err := s.repo.GetScheduleByDivisionID(ctx, divisionID)
	if errors.Is(err, ErrScheduleNotFound) {
		if version != nil {
			return ErrScheduleVersionStale
		}
		return nil
	}
	if err != nil {
		return err
	}
	if schedule.Status == ScheduleStatusPublished {
		return ErrSchedulePublished
	}
	if version == nil || *version != schedule.Version {
		return ErrScheduleVersionStale
	}
	return nil
}

func (s *service) createDraft(ctx context.Context, divisionID string, firstPlayDate time.Time, params GenerateScheduleServiceParams) error {
	division, err := s.repo.GetSchedulingDivisionByID(ctx, divisionID)
	if err != nil {
		return err
	}
	teams, err := s.repo.ListActiveTeamsByDivisionID(ctx, divisionID)
	if err != nil {
		return err
	}
	noPlayReasons, err := s.getNoPlayReasons(ctx, divisionID)
	if err != nil {
		return err
	}
	if err := checkGenerateInputs(*division, len(teams), firstPlayDate, params.NightCount, noPlayReasons); err != nil {
		return err
	}

	nights := buildCalendar(firstPlayDate, 1, params.NightCount, noPlayReasons)
	planned := generateMatches(generatorParams{
		Teams: newGeneratorTeamsFromSchedule(teams), FirstWeekNo: 1, WeekCount: params.NightCount, Seed: params.Seed,
	})
	matches, err := newDraftMatches(planned, nights, teams, *division)
	if err != nil {
		return err
	}

	if err := s.repo.DeleteDraftRows(ctx, divisionID); err != nil {
		return err
	}
	if err := s.repo.UpsertDraftSchedule(ctx, DivisionSchedule{
		DivisionID:    divisionID,
		FirstPlayDate: firstPlayDate,
		NightCount:    int16(params.NightCount), //nolint:gosec // G115: at most maxNightCount
		PlayDay:       *division.PlayDay,
		StartTime:     *division.StartTime,
		TeamVenueIDs:  getTeamVenueIDs(teams),
		Seed:          params.Seed,
	}); err != nil {
		return err
	}
	if err := s.repo.CreateScheduleWeeks(ctx, divisionID, newScheduleWeeks(nights)); err != nil {
		return err
	}
	_, err = s.repo.CreateScheduleMatches(ctx, divisionID, matches)
	return err
}

func checkGenerateInputs(division SchedulingDivision, teamCount int, firstPlayDate time.Time, nightCount int, noPlayReasons map[time.Time]string) error {
	if division.PlayDay == nil || division.StartTime == nil {
		return invalidScheduleError("set the division's play_day and start_time first")
	}
	if teamCount < minTeamsPerSchedule {
		return invalidScheduleError(fmt.Sprintf("the division needs at least %d active teams", minTeamsPerSchedule))
	}
	if isoWeekday(firstPlayDate) != *division.PlayDay {
		return invalidScheduleError("first_play_date must fall on the division's play_day")
	}
	if firstPlayDate.Before(division.SessionStartsOn) || firstPlayDate.After(division.SessionEndsOn) {
		return invalidScheduleError("first_play_date must be inside the session")
	}
	if _, isNoPlay := noPlayReasons[firstPlayDate]; isNoPlay {
		return invalidScheduleError("first_play_date is a no-play night; pick another first night")
	}
	if fitting := countFittingWeeks(firstPlayDate, division.SessionEndsOn, noPlayReasons); nightCount > fitting {
		return tooManyNightsError(fitting)
	}
	return nil
}

func invalidScheduleError(message string) error {
	return handler.ErrorWithMessage(handler.CodeValidationFailed, message, nil)
}

func newGeneratorTeamsFromSchedule(teams []ScheduleTeam) []generatorTeam {
	generatorTeams := make([]generatorTeam, 0, len(teams))
	for _, team := range teams {
		generatorTeams = append(generatorTeams, newGeneratorTeam(team))
	}
	return generatorTeams
}

func newGeneratorTeam(team ScheduleTeam) generatorTeam {
	generated := generatorTeam{ID: team.ID}
	if team.VenueID != nil {
		generated.VenueID = *team.VenueID
	}
	if team.VenueMatchesPerNight != nil {
		generated.VenueCapacity = int(*team.VenueMatchesPerNight)
	}
	return generated
}

func newScheduleWeeks(nights []calendarNight) []ScheduleWeek {
	weeks := make([]ScheduleWeek, 0, len(nights))
	for _, night := range nights {
		week := ScheduleWeek{Kind: night.Kind, PlayDate: night.PlayDate}
		if night.Kind == WeekKindRegular {
			week.WeekNo = common.Pointer(int16(night.WeekNo)) //nolint:gosec // G115: at most maxNightCount
		}
		if night.Reason != "" {
			week.Reason = &night.Reason
		}
		weeks = append(weeks, week)
	}
	return weeks
}

func getStartsByWeekNo(nights []calendarNight, startTime string, location *time.Location) (map[int]time.Time, error) {
	starts := make(map[int]time.Time, len(nights))
	for _, night := range nights {
		if night.Kind != WeekKindRegular {
			continue
		}
		start, err := localInstant(night.PlayDate, startTime, location)
		if err != nil {
			return nil, err
		}
		starts[night.WeekNo] = start
	}
	return starts, nil
}

func getTeamVenueIDs(teams []ScheduleTeam) map[string]*string {
	venueIDs := make(map[string]*string, len(teams))
	for _, team := range teams {
		venueIDs[team.ID] = team.VenueID
	}
	return venueIDs
}

// newDraftMatches puts each planned match on its week's night, at the home team's venue.
func newDraftMatches(planned []plannedMatch, nights []calendarNight, teams []ScheduleTeam, division SchedulingDivision) ([]ScheduleMatch, error) {
	location, err := loadLocation(division.Timezone)
	if err != nil {
		return nil, err
	}
	startsByWeekNo, err := getStartsByWeekNo(nights, *division.StartTime, location)
	if err != nil {
		return nil, err
	}
	venueIDs := getTeamVenueIDs(teams)

	matches := make([]ScheduleMatch, 0, len(planned))
	for _, plan := range planned {
		match := ScheduleMatch{
			WeekNo:      int16(plan.WeekNo), //nolint:gosec // G115: at most maxNightCount
			Status:      MatchStatusDraft,
			HomeTeamID:  plan.HomeTeamID,
			ScheduledAt: startsByWeekNo[plan.WeekNo],
		}
		if !plan.isBye() {
			match.AwayTeamID = &plan.AwayTeamID
			match.VenueID = venueIDs[plan.HomeTeamID]
		}
		matches = append(matches, match)
	}
	return matches, nil
}

func (s *service) DeleteDraftSchedule(ctx context.Context, divisionID string, version int32) error {
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.LockDivisionByID(txCtx, divisionID); err != nil {
			return err
		}
		if err := s.checkStoredDraft(txCtx, divisionID, version); err != nil {
			return err
		}
		if err := s.repo.DeleteDraftRows(txCtx, divisionID); err != nil {
			return err
		}
		return s.repo.DeleteSchedule(txCtx, divisionID)
	})
	return handler.MapFeatureError(err, scheduleErrorMappings)
}

// checkStoredDraft is checkDraftVersion for a write that needs a draft to exist.
func (s *service) checkStoredDraft(ctx context.Context, divisionID string, version int32) error {
	if _, err := s.repo.GetScheduleByDivisionID(ctx, divisionID); err != nil {
		return err
	}
	return s.checkDraftVersion(ctx, divisionID, &version)
}

// PublishSchedule checks the draft again under the lock, so nothing can break it between the
// check and the publish.
func (s *service) PublishSchedule(ctx context.Context, userID, divisionID string, version int32) (*ScheduleDetail, error) {
	var detail *ScheduleDetail
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.LockDivisionByID(txCtx, divisionID); err != nil {
			return err
		}
		if err := s.checkStoredDraft(txCtx, divisionID, version); err != nil {
			return err
		}
		draft, err := s.getScheduleDetail(txCtx, divisionID)
		if err != nil {
			return err
		}
		if hasBlockingIssue(draft.Issues) {
			return ErrScheduleHasIssues
		}

		if err := s.repo.PublishSchedule(txCtx, divisionID, userID); err != nil {
			return err
		}
		if err := s.repo.CreateScheduleChange(txCtx, scheduleChange{
			DivisionID:         divisionID,
			Action:             scheduleActionPublish,
			OverriddenWarnings: distinctIssueCodes(draft.Issues),
			ChangedBy:          userID,
		}); err != nil {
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

func distinctIssueCodes(issues []ScheduleIssue) []string {
	codes := []string{}
	for _, issue := range issues {
		if !slices.Contains(codes, string(issue.Code)) {
			codes = append(codes, string(issue.Code))
		}
	}
	return codes
}

func (s *service) getScheduleDetail(ctx context.Context, divisionID string) (*ScheduleDetail, error) {
	division, err := s.repo.GetSchedulingDivisionByID(ctx, divisionID)
	if err != nil {
		return nil, err
	}
	return s.loadScheduleDetail(ctx, *division)
}

// loadScheduleDetail reads the schedule and works its issues out.
func (s *service) loadScheduleDetail(ctx context.Context, division SchedulingDivision) (*ScheduleDetail, error) {
	location, err := loadLocation(division.Timezone)
	if err != nil {
		return nil, err
	}
	teams, err := s.repo.ListActiveTeamsByDivisionID(ctx, division.ID)
	if err != nil {
		return nil, err
	}
	detail := &ScheduleDetail{Division: division, TeamCount: len(teams), Location: location}

	schedule, err := s.repo.GetScheduleByDivisionID(ctx, division.ID)
	if errors.Is(err, ErrScheduleNotFound) {
		return detail, nil
	}
	if err != nil {
		return nil, err
	}
	detail.Schedule = schedule

	if detail.Weeks, err = s.repo.ListScheduleWeeksByDivisionID(ctx, division.ID); err != nil {
		return nil, err
	}
	if detail.Matches, err = s.repo.ListScheduleMatchesByDivisionID(ctx, division.ID); err != nil {
		return nil, err
	}
	noPlayReasons, err := s.getNoPlayReasons(ctx, division.ID)
	if err != nil {
		return nil, err
	}
	venueLoads, err := s.repo.ListVenueOverloadsByDivisionID(ctx, division.ID)
	if err != nil {
		return nil, err
	}

	detail.Issues = findScheduleIssues(scheduleCheckInput{
		Division:      division,
		Schedule:      *schedule,
		Weeks:         detail.Weeks,
		Matches:       detail.Matches,
		ActiveTeams:   teams,
		NoPlayReasons: noPlayReasons,
		VenueLoads:    venueLoads,
		Location:      location,
		Today:         localDate(s.now(), location),
	})
	return detail, nil
}

// getNoPlayReasons is the nights the division doesn't play, by date, with why.
func (s *service) getNoPlayReasons(ctx context.Context, divisionID string) (map[time.Time]string, error) {
	dates, err := s.repo.ListDivisionNoPlayDates(ctx, divisionID)
	if err != nil {
		return nil, err
	}
	reasons := make(map[time.Time]string, len(dates))
	for _, date := range dates {
		if date.IsPlayAllowed {
			continue
		}
		reasons[date.PlayDate] = ""
		if date.Reason != nil {
			reasons[date.PlayDate] = *date.Reason
		}
	}
	return reasons, nil
}

func loadLocation(timezone string) (*time.Location, error) {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("schedules: load time zone %q: %w", timezone, err)
	}
	return location, nil
}
