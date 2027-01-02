package schedules

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

type fakeTransactor struct{}

func (fakeTransactor) RunInTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	return fn(ctx)
}

// fakeRepository keeps one division's schedule. A method the tests don't reach panics.
type fakeRepository struct {
	Repository
	division    SchedulingDivision
	teams       []ScheduleTeam
	noPlay      []DivisionNoPlayDate
	schedule    *DivisionSchedule
	weeks       []ScheduleWeek
	matches     []ScheduleMatch
	isPublished bool
	isDeleted   bool
	change      *scheduleChange
	sessionList []SessionNoPlayDate
	changed     []time.Time
}

func (f *fakeRepository) LockDivisionByID(context.Context, string) error { return nil }

func (f *fakeRepository) GetSchedulingDivisionByID(context.Context, string) (*SchedulingDivision, error) {
	return &f.division, nil
}

func (f *fakeRepository) ListActiveTeamsByDivisionID(context.Context, string) ([]ScheduleTeam, error) {
	return f.teams, nil
}

func (f *fakeRepository) GetScheduleByDivisionID(context.Context, string) (*DivisionSchedule, error) {
	if f.schedule == nil {
		return nil, ErrScheduleNotFound
	}
	return f.schedule, nil
}

func (f *fakeRepository) ListScheduleWeeksByDivisionID(context.Context, string) ([]ScheduleWeek, error) {
	return f.weeks, nil
}

func (f *fakeRepository) ListScheduleMatchesByDivisionID(context.Context, string) ([]ScheduleMatch, error) {
	return f.matches, nil
}

func (f *fakeRepository) ListVenueOverloadsByDivisionID(context.Context, string) ([]VenueLoad, error) {
	return nil, nil
}

func (f *fakeRepository) ListDivisionNoPlayDates(context.Context, string) ([]DivisionNoPlayDate, error) {
	return f.noPlay, nil
}

func (f *fakeRepository) DeleteDraftRows(context.Context, string) error {
	f.weeks, f.matches = nil, nil
	return nil
}

func (f *fakeRepository) DeleteSchedule(context.Context, string) error {
	f.isDeleted = true
	return nil
}

func (f *fakeRepository) UpsertDraftSchedule(_ context.Context, schedule DivisionSchedule) error {
	schedule.Status, schedule.Version = ScheduleStatusDraft, 1
	if f.schedule != nil {
		schedule.Version = f.schedule.Version + 1
	}
	f.schedule = &schedule
	return nil
}

func (f *fakeRepository) CreateScheduleWeeks(_ context.Context, _ string, weeks []ScheduleWeek) error {
	f.weeks = append(f.weeks, weeks...)
	return nil
}

func (f *fakeRepository) CreateScheduleMatches(_ context.Context, _ string, matches []ScheduleMatch) ([]string, error) {
	f.matches = append(f.matches, matches...)
	return make([]string, len(matches)), nil
}

func (f *fakeRepository) PublishSchedule(context.Context, string, string) error {
	f.isPublished = true
	return nil
}

func (f *fakeRepository) CreateScheduleChange(_ context.Context, change scheduleChange) error {
	f.change = &change
	return nil
}

func (f *fakeRepository) LockSessionByID(context.Context, string) (*SessionPeriod, error) {
	return &SessionPeriod{StartsOn: f.division.SessionStartsOn, EndsOn: f.division.SessionEndsOn}, nil
}

func (f *fakeRepository) ListSessionNoPlayDates(context.Context, string) ([]SessionNoPlayDate, error) {
	return f.sessionList, nil
}

func (f *fakeRepository) ReplaceSessionNoPlayDates(_ context.Context, _, _ string, dates []SessionNoPlayDate) error {
	f.sessionList = dates
	return nil
}

func (f *fakeRepository) ListAffectedDivisions(_ context.Context, _ string, changedDates []time.Time) ([]AffectedDivision, error) {
	f.changed = changedDates
	return nil, nil
}

// newTestService has 5 teams playing Tuesdays 19:30 in Saigon, in a session of 11 January to
// 25 April 2027, and no schedule.
func newTestService(t *testing.T) (*service, *fakeRepository) {
	repository := &fakeRepository{division: SchedulingDivision{
		ID: "division", PlayDay: common.Pointer[int16](2), StartTime: common.Pointer("19:30"), Timezone: "Asia/Ho_Chi_Minh",
		SessionStartsOn: mustDate(t, "2027-01-11"), SessionEndsOn: mustDate(t, "2027-04-25"),
	}}
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		repository.teams = append(repository.teams, ScheduleTeam{ID: id, VenueID: common.Pointer("venue " + id)})
	}
	return &service{
		repo: repository, transactor: fakeTransactor{}, logger: slog.New(slog.DiscardHandler),
		now: func() time.Time { return time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) },
	}, repository
}

func wantErrorCode(t *testing.T, err error, want handler.ErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want code %d", want)
	}
	if got := handler.AsAPIError(err).Code; got != want {
		t.Fatalf("error code = %d (%v), want %d", got, err, want)
	}
}

func TestGenerateSchedule(t *testing.T) {
	params := GenerateScheduleServiceParams{FirstPlayDate: "2027-01-12", NightCount: 10, Seed: 1}

	t.Run("a first draft has no issues that block it", func(t *testing.T) {
		service, repository := newTestService(t)
		repository.noPlay = []DivisionNoPlayDate{{PlayDate: mustDate(t, "2027-02-02"), Reason: common.Pointer("Tết")}}

		detail, err := service.GenerateSchedule(t.Context(), "division", params)
		if err != nil {
			t.Fatal(err)
		}
		if hasBlockingIssue(detail.Issues) {
			t.Errorf("issues = %+v, want none blocking", detail.Issues)
		}
		if len(repository.weeks) != 11 || len(repository.matches) != 30 {
			t.Errorf("%d nights and %d rows, want 11 (one no-play) and 30 (2 matches and a bye a week)", len(repository.weeks), len(repository.matches))
		}
		for _, match := range repository.matches {
			if match.isBye() {
				if match.VenueID != nil {
					t.Errorf("a bye has venue %s", *match.VenueID)
				}
				continue
			}
			if *match.VenueID != "venue "+match.HomeTeamID {
				t.Errorf("%s hosts at %s", match.HomeTeamID, *match.VenueID)
			}
		}
		if want := time.Date(2027, 1, 12, 12, 30, 0, 0, time.UTC); !repository.matches[0].ScheduledAt.Equal(want) {
			t.Errorf("first match at %v, want %v", repository.matches[0].ScheduledAt, want)
		}
	})

	t.Run("versions", func(t *testing.T) {
		tests := []struct {
			name     string
			schedule *DivisionSchedule
			version  *int32
			want     handler.ErrorCode
		}{
			{"a version when there is no draft", nil, common.Pointer[int32](1), handler.CodeScheduleVersionStale},
			{"no version when there is a draft", &DivisionSchedule{Status: ScheduleStatusDraft, Version: 2}, nil, handler.CodeScheduleVersionStale},
			{"an old version", &DivisionSchedule{Status: ScheduleStatusDraft, Version: 2}, common.Pointer[int32](1), handler.CodeScheduleVersionStale},
			{"published", &DivisionSchedule{Status: ScheduleStatusPublished, Version: 2}, common.Pointer[int32](2), handler.CodeConflict},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				service, repository := newTestService(t)
				repository.schedule = tt.schedule
				versioned := params
				versioned.Version = tt.version
				_, err := service.GenerateSchedule(t.Context(), "division", versioned)
				wantErrorCode(t, err, tt.want)
			})
		}
	})

	t.Run("invalid inputs", func(t *testing.T) {
		tests := []struct {
			name    string
			change  func(params *GenerateScheduleServiceParams, repository *fakeRepository)
			message string
		}{
			{"not a date", func(p *GenerateScheduleServiceParams, _ *fakeRepository) { p.FirstPlayDate = "12/01/2027" }, "first_play_date"},
			{"no nights", func(p *GenerateScheduleServiceParams, _ *fakeRepository) { p.NightCount = 0 }, "night_count"},
			{"no start time", func(_ *GenerateScheduleServiceParams, r *fakeRepository) { r.division.StartTime = nil }, "start_time"},
			{"one team", func(_ *GenerateScheduleServiceParams, r *fakeRepository) { r.teams = r.teams[:1] }, "at least 2"},
			{"another weekday", func(p *GenerateScheduleServiceParams, _ *fakeRepository) { p.FirstPlayDate = "2027-01-13" }, "play_day"},
			{"before the session", func(p *GenerateScheduleServiceParams, _ *fakeRepository) { p.FirstPlayDate = "2027-01-05" }, "inside the session"},
			{"a no-play first night", func(_ *GenerateScheduleServiceParams, r *fakeRepository) {
				r.noPlay = []DivisionNoPlayDate{{PlayDate: mustDate(t, "2027-01-12")}}
			}, "no-play"},
			{"one night too many", func(p *GenerateScheduleServiceParams, _ *fakeRepository) { p.NightCount = 16 }, "only 15 nights fit"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				service, repository := newTestService(t)
				changed := params
				tt.change(&changed, repository)
				_, err := service.GenerateSchedule(t.Context(), "division", changed)
				wantErrorCode(t, err, handler.CodeValidationFailed)
				if !strings.Contains(handler.AsAPIError(err).Message, tt.message) {
					t.Errorf("message = %q, want it to mention %q", handler.AsAPIError(err).Message, tt.message)
				}
				if repository.schedule != nil {
					t.Error("a draft was stored")
				}
			})
		}
	})
}

func TestPublishSchedule(t *testing.T) {
	generate := func(t *testing.T) (*service, *fakeRepository) {
		service, repository := newTestService(t)
		if _, err := service.GenerateSchedule(t.Context(), "division", GenerateScheduleServiceParams{FirstPlayDate: "2027-01-12", NightCount: 10, Seed: 1}); err != nil {
			t.Fatal(err)
		}
		return service, repository
	}

	t.Run("publishes and logs it", func(t *testing.T) {
		service, repository := generate(t)
		if _, err := service.PublishSchedule(t.Context(), "admin", "division", 1); err != nil {
			t.Fatal(err)
		}
		if !repository.isPublished || repository.change == nil || repository.change.Action != scheduleActionPublish || repository.change.ChangedBy != "admin" {
			t.Errorf("published %v, logged %+v", repository.isPublished, repository.change)
		}
	})

	t.Run("a blocking issue stops it", func(t *testing.T) {
		service, repository := generate(t)
		repository.teams = append(repository.teams, ScheduleTeam{ID: "late"})
		_, err := service.PublishSchedule(t.Context(), "admin", "division", 1)
		wantErrorCode(t, err, handler.CodeScheduleHasIssues)
		if repository.isPublished {
			t.Error("the schedule was published")
		}
	})

	t.Run("a team's new venue stops it until the draft is regenerated", func(t *testing.T) {
		service, repository := generate(t)
		repository.teams[0].VenueID = common.Pointer("new venue")
		_, err := service.PublishSchedule(t.Context(), "admin", "division", 1)
		wantErrorCode(t, err, handler.CodeScheduleHasIssues)

		detail, err := service.GenerateSchedule(t.Context(), "division", GenerateScheduleServiceParams{
			Version: common.Pointer[int32](1), FirstPlayDate: "2027-01-12", NightCount: 10, Seed: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.PublishSchedule(t.Context(), "admin", "division", detail.Schedule.Version); err != nil {
			t.Errorf("after regenerating: %v", err)
		}
	})

	t.Run("an old version stops it", func(t *testing.T) {
		service, _ := generate(t)
		_, err := service.PublishSchedule(t.Context(), "admin", "division", 9)
		wantErrorCode(t, err, handler.CodeScheduleVersionStale)
	})

	t.Run("nothing to publish", func(t *testing.T) {
		service, _ := newTestService(t)
		_, err := service.PublishSchedule(t.Context(), "admin", "division", 1)
		wantErrorCode(t, err, handler.CodeNotFound)
	})
}

func TestDeleteDraftSchedule(t *testing.T) {
	service, repository := newTestService(t)
	wantErrorCode(t, service.DeleteDraftSchedule(t.Context(), "division", 1), handler.CodeNotFound)

	repository.schedule = &DivisionSchedule{Status: ScheduleStatusPublished, Version: 1}
	wantErrorCode(t, service.DeleteDraftSchedule(t.Context(), "division", 1), handler.CodeConflict)

	repository.schedule.Status = ScheduleStatusDraft
	if err := service.DeleteDraftSchedule(t.Context(), "division", 1); err != nil || !repository.isDeleted {
		t.Errorf("error %v, deleted %v", err, repository.isDeleted)
	}
}

func TestGetDivisionSeason(t *testing.T) {
	service, repository := newTestService(t)
	none, err := service.GetDivisionSeason(t.Context(), "division")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.GenerateSchedule(t.Context(), "division", GenerateScheduleServiceParams{FirstPlayDate: "2027-01-12", NightCount: 10}); err != nil {
		t.Fatal(err)
	}
	draft, err := service.GetDivisionSeason(t.Context(), "division")
	if err != nil {
		t.Fatal(err)
	}
	if none.IsPublished || draft.IsPublished || len(draft.Matches) != 0 || len(draft.Weeks) != 0 || draft.CurrentWeekNo != nil {
		t.Errorf("a draft is visible to players: %+v", draft)
	}

	repository.schedule.Status = ScheduleStatusPublished
	for today, want := range map[string]int{"2027-01-01": 1, "2027-01-12": 1, "2027-01-13": 2, "2027-12-01": 10} {
		service.now = func() time.Time { return mustDate(t, today) }
		season, err := service.GetDivisionSeason(t.Context(), "division")
		if err != nil {
			t.Fatal(err)
		}
		if season.CurrentWeekNo == nil || *season.CurrentWeekNo != want {
			t.Errorf("current week on %s = %v, want %d", today, season.CurrentWeekNo, want)
		}
	}
}

func TestReplaceSessionNoPlayDates(t *testing.T) {
	service, repository := newTestService(t)
	repository.sessionList = []SessionNoPlayDate{{PlayDate: mustDate(t, "2027-02-02"), Reason: "Tết"}, {PlayDate: mustDate(t, "2027-02-09"), Reason: "Tết"}}

	if _, err := service.ReplaceSessionNoPlayDates(t.Context(), "admin", "session", []NoPlayDateServiceParams{
		{PlayDate: "2027-03-02", Reason: " Holiday "}, {PlayDate: "2027-02-09", Reason: "Tết"},
	}); err != nil {
		t.Fatal(err)
	}
	if len(repository.changed) != 2 || !repository.changed[0].Equal(mustDate(t, "2027-02-02")) || !repository.changed[1].Equal(mustDate(t, "2027-03-02")) {
		t.Errorf("changed dates = %v, want the removed and the added one", repository.changed)
	}
	if repository.sessionList[1].Reason != "Holiday" {
		t.Errorf("reason = %q, want it trimmed", repository.sessionList[1].Reason)
	}

	for name, dates := range map[string][]NoPlayDateServiceParams{
		"no reason":           {{PlayDate: "2027-02-02"}},
		"a long reason":       {{PlayDate: "2027-02-02", Reason: strings.Repeat("ế", 101)}},
		"outside the session": {{PlayDate: "2027-05-04", Reason: "Holiday"}},
		"twice":               {{PlayDate: "2027-02-02", Reason: "x"}, {PlayDate: "2027-02-02", Reason: "y"}},
	} {
		_, err := service.ReplaceSessionNoPlayDates(t.Context(), "admin", "session", dates)
		if err == nil || handler.AsAPIError(err).Code != handler.CodeValidationFailed {
			t.Errorf("%s: error = %v, want 400001", name, err)
		}
	}
}
