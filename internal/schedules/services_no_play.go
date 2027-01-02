package schedules

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

const (
	maxNoPlayDates        = 100
	maxNoPlayReasonLength = 100
)

func (s *service) ListSessionNoPlayDates(ctx context.Context, sessionID string) ([]SessionNoPlayDate, error) {
	if _, err := s.repo.GetSessionPeriodByID(ctx, sessionID); err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	return s.repo.ListSessionNoPlayDates(ctx, sessionID)
}

// ReplaceSessionNoPlayDates never moves a schedule: a draft or published one that no longer
// matches the list gets a NO_PLAY_CHANGED issue.
func (s *service) ReplaceSessionNoPlayDates(ctx context.Context, userID, sessionID string, params []NoPlayDateServiceParams) (*SessionNoPlayDatesResult, error) {
	var result SessionNoPlayDatesResult
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		period, err := s.repo.LockSessionByID(txCtx, sessionID)
		if err != nil {
			return err
		}
		entries, err := parseNoPlayDates(params, *period)
		if err != nil {
			return err
		}
		dates := make([]SessionNoPlayDate, 0, len(entries))
		for _, entry := range entries {
			dates = append(dates, SessionNoPlayDate{PlayDate: entry.PlayDate, Reason: *entry.Reason})
		}

		before, err := s.repo.ListSessionNoPlayDates(txCtx, sessionID)
		if err != nil {
			return err
		}
		if err := s.repo.ReplaceSessionNoPlayDates(txCtx, sessionID, userID, dates); err != nil {
			return err
		}
		result.Dates = dates
		result.AffectedDivisions, err = s.repo.ListAffectedDivisions(txCtx, sessionID, changedPlayDates(before, dates))
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	return &result, nil
}

// changedPlayDates is the dates on only one of the two lists.
func changedPlayDates(before, after []SessionNoPlayDate) []time.Time {
	missingFrom := func(dates, others []SessionNoPlayDate) []time.Time {
		missing := []time.Time{}
		for _, date := range dates {
			if !slices.ContainsFunc(others, func(other SessionNoPlayDate) bool { return other.PlayDate.Equal(date.PlayDate) }) {
				missing = append(missing, date.PlayDate)
			}
		}
		return missing
	}
	return append(missingFrom(before, after), missingFrom(after, before)...)
}

func (s *service) ListDivisionNoPlayDates(ctx context.Context, divisionID string) ([]DivisionNoPlayDate, error) {
	if _, err := s.repo.GetSchedulingDivisionByID(ctx, divisionID); err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	return s.repo.ListDivisionNoPlayDates(ctx, divisionID)
}

func (s *service) ReplaceDivisionNoPlayDates(ctx context.Context, userID, divisionID string, params []NoPlayDateServiceParams) ([]DivisionNoPlayDate, error) {
	var merged []DivisionNoPlayDate
	err := s.transactor.RunInTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.LockDivisionByID(txCtx, divisionID); err != nil {
			return err
		}
		division, err := s.repo.GetSchedulingDivisionByID(txCtx, divisionID)
		if err != nil {
			return err
		}
		dates, err := parseNoPlayDates(params, SessionPeriod{StartsOn: division.SessionStartsOn, EndsOn: division.SessionEndsOn})
		if err != nil {
			return err
		}
		if err := s.repo.ReplaceDivisionNoPlayDates(txCtx, divisionID, userID, dates); err != nil {
			return err
		}
		merged, err = s.repo.ListDivisionNoPlayDates(txCtx, divisionID)
		return err
	})
	if err != nil {
		return nil, handler.MapFeatureError(err, scheduleErrorMappings)
	}
	return merged, nil
}

// parseNoPlayDates checks a list and returns it in date order. A reason is required unless the
// entry lets the division play.
func parseNoPlayDates(params []NoPlayDateServiceParams, period SessionPeriod) ([]DivisionNoPlayDate, error) {
	invalid := func(message string) error {
		return handler.ErrorWithMessage(handler.CodeValidationFailed, message, nil)
	}
	if len(params) > maxNoPlayDates {
		return nil, invalid(fmt.Sprintf("dates must hold at most %d entries", maxNoPlayDates))
	}

	dates := make([]DivisionNoPlayDate, 0, len(params))
	for index, param := range params {
		field := fmt.Sprintf("dates[%d]", index)
		playDate, err := parseDate(field+".play_date", param.PlayDate)
		if err != nil {
			return nil, err
		}
		if playDate.Before(period.StartsOn) || playDate.After(period.EndsOn) {
			return nil, invalid(field + ".play_date must be inside the session")
		}
		if slices.ContainsFunc(dates, func(date DivisionNoPlayDate) bool { return date.PlayDate.Equal(playDate) }) {
			return nil, invalid(field + ".play_date is in the list twice")
		}

		reason := strings.TrimSpace(param.Reason)
		if reason == "" && !param.IsPlayAllowed {
			return nil, invalid(field + ".reason is required")
		}
		if utf8.RuneCountInString(reason) > maxNoPlayReasonLength {
			return nil, invalid(fmt.Sprintf("%s.reason must be at most %d characters", field, maxNoPlayReasonLength))
		}
		date := DivisionNoPlayDate{PlayDate: playDate, IsPlayAllowed: param.IsPlayAllowed}
		if reason != "" {
			date.Reason = &reason
		}
		dates = append(dates, date)
	}
	slices.SortFunc(dates, func(first, second DivisionNoPlayDate) int { return first.PlayDate.Compare(second.PlayDate) })
	return dates, nil
}
