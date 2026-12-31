package schedules

import (
	"fmt"
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

const daysPerWeek = 7

// calendarNight is one league night. PlayDate, like every date in this package, is midnight UTC
// of the league-local day, which is how pgx reads a DATE.
type calendarNight struct {
	Kind     WeekKind
	WeekNo   int // 0 for a no-play night
	PlayDate time.Time
	Reason   string // why nobody plays
}

// buildCalendar gives weekCount regular nights, a week apart from firstDate. A no-play night
// takes a date but no week number, so the weeks after it move back 7 days.
func buildCalendar(firstDate time.Time, firstWeekNo, weekCount int, noPlayReasons map[time.Time]string) []calendarNight {
	nights := make([]calendarNight, 0, weekCount)
	date := firstDate
	for weekNo := firstWeekNo; weekNo < firstWeekNo+weekCount; date = date.AddDate(0, 0, daysPerWeek) {
		if reason, isNoPlay := noPlayReasons[date]; isNoPlay {
			nights = append(nights, calendarNight{Kind: WeekKindNoPlay, PlayDate: date, Reason: reason})
			continue
		}
		nights = append(nights, calendarNight{Kind: WeekKindRegular, WeekNo: weekNo, PlayDate: date})
		weekNo++
	}
	return nights
}

// countFittingWeeks is how many regular nights fit from firstDate up to lastDate, inclusive.
func countFittingWeeks(firstDate, lastDate time.Time, noPlayReasons map[time.Time]string) int {
	count := 0
	for date := firstDate; !date.After(lastDate); date = date.AddDate(0, 0, daysPerWeek) {
		if _, isNoPlay := noPlayReasons[date]; !isNoPlay {
			count++
		}
	}
	return count
}

// localDate is the day of instant in the league's time zone.
func localDate(instant time.Time, location *time.Location) time.Time {
	year, month, day := instant.In(location).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// localInstant is when a clock in the league's time zone shows startTime ("HH:MM") on date.
func localInstant(date time.Time, startTime string, location *time.Location) (time.Time, error) {
	clock, err := time.Parse(startTimeLayout, startTime)
	if err != nil {
		return time.Time{}, fmt.Errorf("schedules: parse start time %q: %w", startTime, err)
	}
	return time.Date(date.Year(), date.Month(), date.Day(), clock.Hour(), clock.Minute(), 0, 0, location), nil
}

func parseDate(field, value string) (time.Time, error) {
	date, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return time.Time{}, handler.ErrorWithMessage(handler.CodeValidationFailed, field+" must be a date, YYYY-MM-DD", err)
	}
	return date, nil
}

// isoWeekday is 1 for Monday to 7 for Sunday, as divisions.play_day stores it.
func isoWeekday(date time.Time) int16 {
	if date.Weekday() == time.Sunday {
		return daysPerWeek
	}
	return int16(date.Weekday())
}
