package divisions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	testDivisionID = "11111111-1111-4111-8111-111111111111"
	testSessionID  = "22222222-2222-4222-8222-222222222222"
)

var testLogger = slog.New(slog.DiscardHandler)

// fakeTransactor runs fn in place and counts the transactions opened.
type fakeTransactor struct{ calls int }

func (f *fakeTransactor) RunInTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	f.calls++
	return fn(ctx)
}

// fakeRepository answers from fields and records, in order, the calls that reach it.
type fakeRepository struct {
	Repository
	division         *Division // what Get… returns; nil means not found
	hasMatches       bool
	hasClashPlayers  bool
	isPublished      bool // whether its schedule is published
	softDeletes      fakeBulkDeletes
	permanentDeletes fakeBulkDeletes
	calls            []string
	listed           *ListDivisionsServiceParams
	created          *CreateDivisionServiceParams
	updated          *UpdateDivisionServiceParams
}

func (f *fakeRepository) ListDivisions(_ context.Context, params ListDivisionsServiceParams) ([]Division, error) {
	f.calls = append(f.calls, "ListDivisions")
	f.listed = &params
	return []Division{}, nil
}

func (f *fakeRepository) GetDivisionByID(context.Context, string) (*Division, error) {
	f.calls = append(f.calls, "GetDivisionByID")
	if f.division == nil {
		return nil, ErrDivisionNotFound
	}
	division := *f.division
	return &division, nil
}

func (f *fakeRepository) LockDivisionByID(context.Context, string) error {
	f.calls = append(f.calls, "LockDivisionByID")
	if f.division == nil {
		return ErrDivisionNotFound
	}
	return nil
}

func (f *fakeRepository) HasMatchesByID(context.Context, string) (bool, error) {
	f.calls = append(f.calls, "HasMatchesByID")
	return f.hasMatches, nil
}

func (f *fakeRepository) HasPublishedScheduleByID(context.Context, string) (bool, error) {
	f.calls = append(f.calls, "HasPublishedScheduleByID")
	return f.isPublished, nil
}

func (f *fakeRepository) HasClashPlayersByPlayDay(context.Context, string, int16) (bool, error) {
	f.calls = append(f.calls, "HasClashPlayersByPlayDay")
	return f.hasClashPlayers, nil
}

func (f *fakeRepository) CreateDivision(_ context.Context, params CreateDivisionServiceParams) (*Division, error) {
	f.calls = append(f.calls, "CreateDivision")
	f.created = &params
	return &Division{ID: testDivisionID, Name: params.Name}, nil
}

func (f *fakeRepository) UpdateDivisionByID(_ context.Context, id string, params UpdateDivisionServiceParams) (*Division, error) {
	f.calls = append(f.calls, "UpdateDivisionByID")
	f.updated = &params
	return &Division{ID: id}, nil
}

// fakeBulkDeletes answers a bulk delete: an id in failures fails with that sentinel, any
// other is deleted; err fails the whole call. The ids of the last call are recorded.
type fakeBulkDeletes struct {
	failures map[string]error
	err      error
	called   []string
}

func (f *fakeBulkDeletes) delete(ids []string) (*BulkDeleteDivisionsResult, error) {
	f.called = ids
	if f.err != nil {
		return nil, f.err
	}
	var deletedIDs []string
	for _, id := range ids {
		if f.failures[id] == nil {
			deletedIDs = append(deletedIDs, id)
		}
	}
	return newBulkDeleteDivisionsResult(ids, deletedIDs, func(id string) error { return f.failures[id] }), nil
}

func (f *fakeRepository) BulkSoftDeleteDivisions(_ context.Context, ids []string) (*BulkDeleteDivisionsResult, error) {
	f.calls = append(f.calls, "BulkSoftDeleteDivisions")
	return f.softDeletes.delete(ids)
}

func (f *fakeRepository) BulkPermanentDeleteDivisions(_ context.Context, ids []string) (*BulkDeleteDivisionsResult, error) {
	f.calls = append(f.calls, "BulkPermanentDeleteDivisions")
	return f.permanentDeletes.delete(ids)
}

func (f *fakeRepository) called(name string) bool {
	for _, call := range f.calls {
		if call == name {
			return true
		}
	}
	return false
}

func newTestService(repo *fakeRepository) (Service, *fakeTransactor) {
	transactor := &fakeTransactor{}
	return NewService(repo, transactor, testLogger), transactor
}

// wantAPIError fails unless err is an APIError with code whose message contains text.
func wantAPIError(t *testing.T, err error, code handler.ErrorCode, text string) {
	t.Helper()
	var apiErr *handler.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an APIError %d", err, code)
	}
	if apiErr.Code != code || !strings.Contains(apiErr.Message, text) {
		t.Fatalf("err = %d %q, want %d containing %q", apiErr.Code, apiErr.Message, code, text)
	}
}

func validCreateParams() CreateDivisionServiceParams {
	return CreateDivisionServiceParams{
		SessionID:        testSessionID,
		Name:             "415 · Tuesday 8-Ball",
		Format:           DivisionFormat8Ball,
		RosterMinPlayers: 5,
		RosterMaxPlayers: 8,
		SkillLevelCap:    23,
	}
}

// A malformed session_id reaching Postgres fails the uuid cast and serves a 500.
func TestListDivisions(t *testing.T) {
	repo := &fakeRepository{}
	service, _ := newTestService(repo)

	_, err := service.ListDivisions(context.Background(), ListDivisionsServiceParams{SessionID: "not-a-uuid"})

	wantAPIError(t, err, handler.CodeValidationFailed, "session_id")
	if repo.called("ListDivisions") {
		t.Error("a malformed session_id reached the repository")
	}
}

func TestCreateDivision(t *testing.T) {
	// An untrimmed name lets "Tuesday" and "Tuesday " both pass the unique-name constraint.
	t.Run("trims the name", func(t *testing.T) {
		repo := &fakeRepository{}
		service, _ := newTestService(repo)
		params := validCreateParams()
		params.Name = "  415 · Tuesday 8-Ball "

		if _, err := service.CreateDivision(context.Background(), params); err != nil {
			t.Fatal(err)
		}
		if repo.created.Name != "415 · Tuesday 8-Ball" {
			t.Errorf("created name = %q, want it trimmed", repo.created.Name)
		}
	})

	// Counting bytes would refuse a 100-character Vietnamese name, at 2-3 bytes a letter.
	t.Run("counts the name in characters, not bytes", func(t *testing.T) {
		service, _ := newTestService(&fakeRepository{})
		params := validCreateParams()
		params.Name = strings.Repeat("Đ", maxDivisionNameLength)

		if _, err := service.CreateDivision(context.Background(), params); err != nil {
			t.Fatalf("a %d-character name was refused: %v", maxDivisionNameLength, err)
		}
	})

	// The schema checks none of these, so each one the service misses is stored as is.
	tests := []struct {
		name   string
		modify func(*CreateDivisionServiceParams)
		want   string
	}{
		{"session id not a uuid", func(p *CreateDivisionServiceParams) { p.SessionID = "415" }, "session_id"},
		{"blank name", func(p *CreateDivisionServiceParams) { p.Name = "   " }, "name is required"},
		{"name too long", func(p *CreateDivisionServiceParams) { p.Name = strings.Repeat("a", maxDivisionNameLength+1) }, "name must be at most"},
		{"unknown format", func(p *CreateDivisionServiceParams) { p.Format = "snooker" }, "format must be one of"},
		{"play day 0", func(p *CreateDivisionServiceParams) { p.PlayDay = common.Pointer[int16](0) }, "play_day"},
		{"play day 8", func(p *CreateDivisionServiceParams) { p.PlayDay = common.Pointer[int16](8) }, "play_day"},
		{"start time not HH:MM", func(p *CreateDivisionServiceParams) {
			p.PlayDay = common.Pointer[int16](2)
			p.StartTime = common.Pointer("7:30pm")
		}, "start_time must be HH:MM"},
		{"start time 24:00", func(p *CreateDivisionServiceParams) {
			p.PlayDay = common.Pointer[int16](2)
			p.StartTime = common.Pointer("24:00")
		}, "start_time must be HH:MM"},
		{"start time without play day", func(p *CreateDivisionServiceParams) { p.StartTime = common.Pointer("19:30") }, "start_time needs a play_day"},
		{"max teams 0", func(p *CreateDivisionServiceParams) { p.MaxTeams = common.Pointer[int16](0) }, "max_teams"},
		{"roster min 0", func(p *CreateDivisionServiceParams) { p.RosterMinPlayers = 0 }, "roster_min_players must be at least 1"},
		{"roster max 0", func(p *CreateDivisionServiceParams) { p.RosterMaxPlayers = 0 }, "roster_max_players must be at least 1"},
		{"roster min above max", func(p *CreateDivisionServiceParams) { p.RosterMinPlayers = 9 }, "roster_min_players must be at most"},
		{"skill level cap 0", func(p *CreateDivisionServiceParams) { p.SkillLevelCap = 0 }, "skill_level_cap"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			service, _ := newTestService(repo)
			params := validCreateParams()
			tt.modify(&params)

			_, err := service.CreateDivision(context.Background(), params)

			wantAPIError(t, err, handler.CodeValidationFailed, tt.want)
			if repo.called("CreateDivision") {
				t.Error("an invalid division reached the repository")
			}
		})
	}
}

func TestUpdateDivisionByID(t *testing.T) {
	stored := func() *Division {
		return &Division{ID: testDivisionID, Format: DivisionFormat8Ball, PlayDay: common.Pointer[int16](2), TeamCount: 6}
	}

	// Without the lock first, a team created between the read and the write slips past
	// the max_teams check; reading before locking leaves the same gap.
	t.Run("locks the division, then reads, checks and writes in one transaction", func(t *testing.T) {
		repo := &fakeRepository{division: stored()}
		service, transactor := newTestService(repo)

		_, err := service.UpdateDivisionByID(context.Background(), testDivisionID, UpdateDivisionServiceParams{
			Format:  common.Pointer(DivisionFormat9Ball),
			PlayDay: common.Pointer[int16](3),
		})
		if err != nil {
			t.Fatal(err)
		}

		want := []string{"LockDivisionByID", "GetDivisionByID", "HasMatchesByID", "HasPublishedScheduleByID", "HasClashPlayersByPlayDay", "UpdateDivisionByID"}
		if strings.Join(repo.calls, ",") != strings.Join(want, ",") {
			t.Errorf("calls = %v, want %v", repo.calls, want)
		}
		if transactor.calls != 1 {
			t.Errorf("transactions = %d, want 1", transactor.calls)
		}
	})

	// An empty PATCH would otherwise bump updated_at and answer 200 for a no-op.
	t.Run("an empty update is refused before any query", func(t *testing.T) {
		repo := &fakeRepository{division: stored()}
		service, transactor := newTestService(repo)

		_, err := service.UpdateDivisionByID(context.Background(), testDivisionID, UpdateDivisionServiceParams{})

		wantAPIError(t, err, handler.CodeValidationFailed, "supply at least one of")
		if len(repo.calls) != 0 || transactor.calls != 0 {
			t.Errorf("calls = %v, transactions = %d, want none", repo.calls, transactor.calls)
		}
	})

	// Sending only {"start_time": null} must count as a change, or a time can't be cleared.
	t.Run("clearing a nullable field alone is an update", func(t *testing.T) {
		repo := &fakeRepository{division: stored()}
		service, _ := newTestService(repo)

		_, err := service.UpdateDivisionByID(context.Background(), testDivisionID, UpdateDivisionServiceParams{
			StartTime: common.Nullable[string]{Set: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !repo.called("UpdateDivisionByID") {
			t.Error("clearing start_time did not reach the repository")
		}
	})

	t.Run("a published schedule fixes the night and start time only", func(t *testing.T) {
		update := func(params UpdateDivisionServiceParams) error {
			service, _ := newTestService(&fakeRepository{division: stored(), isPublished: true})
			_, err := service.UpdateDivisionByID(context.Background(), testDivisionID, params)
			return err
		}
		wantAPIError(t, update(UpdateDivisionServiceParams{PlayDay: common.Pointer[int16](3)}), handler.CodeScheduleIsPublished, "published")
		wantAPIError(t, update(UpdateDivisionServiceParams{StartTime: common.Nullable[string]{Set: true, Value: common.Pointer("20:00")}}), handler.CodeScheduleIsPublished, "published")
		if err := update(UpdateDivisionServiceParams{PlayDay: common.Pointer[int16](2), Name: common.Pointer("Open")}); err != nil {
			t.Errorf("sending the stored play_day: %v", err)
		}
	})

	t.Run("bye_points are limited by the format after the update", func(t *testing.T) {
		tests := []struct {
			current DivisionFormat
			sent    *DivisionFormat
			points  int16
			isValid bool
		}{
			{DivisionFormat8Ball, nil, 15, true},
			{DivisionFormat8Ball, nil, 16, false},
			{DivisionFormat9Ball, nil, 100, true},
			{DivisionFormat9Ball, nil, 101, false},
			{DivisionFormat8Ball, common.Pointer(DivisionFormat9Ball), 60, true},
			{DivisionFormat9Ball, common.Pointer(DivisionFormat8Ball), 60, false},
		}
		for _, tt := range tests {
			err := checkByePointsLimit(tt.current, UpdateDivisionServiceParams{
				Format: tt.sent, ByePoints: common.Nullable[int16]{Set: true, Value: &tt.points},
			})
			if (err == nil) != tt.isValid {
				t.Errorf("%s to %v with %d points: error = %v, want valid %v", tt.current, tt.sent, tt.points, err, tt.isValid)
			}
		}
	})

	t.Run("a new format resets bye_points unless they are sent", func(t *testing.T) {
		for _, tt := range []struct {
			name   string
			params UpdateDivisionServiceParams
			want   *int16
		}{
			{"9-ball", UpdateDivisionServiceParams{Format: common.Pointer(DivisionFormat9Ball)}, common.Pointer[int16](60)},
			{"10-ball", UpdateDivisionServiceParams{Format: common.Pointer(DivisionFormat10Ball)}, nil},
			{"9-ball with bye_points", UpdateDivisionServiceParams{Format: common.Pointer(DivisionFormat9Ball), ByePoints: common.Nullable[int16]{Set: true, Value: common.Pointer[int16](40)}}, common.Pointer[int16](40)},
		} {
			repo := &fakeRepository{division: stored()}
			service, _ := newTestService(repo)
			if _, err := service.UpdateDivisionByID(context.Background(), testDivisionID, tt.params); err != nil {
				t.Fatal(err)
			}
			got := repo.updated.ByePoints
			if !got.Set || (got.Value == nil) != (tt.want == nil) || (got.Value != nil && *got.Value != *tt.want) {
				t.Errorf("%s: bye_points = %+v, want %v", tt.name, got, tt.want)
			}
		}
	})

	t.Run("trims the name", func(t *testing.T) {
		repo := &fakeRepository{division: stored()}
		service, _ := newTestService(repo)

		if _, err := service.UpdateDivisionByID(context.Background(), testDivisionID, UpdateDivisionServiceParams{Name: common.Pointer(" Open 9-Ball ")}); err != nil {
			t.Fatal(err)
		}
		if *repo.updated.Name != "Open 9-Ball" {
			t.Errorf("updated name = %q, want it trimmed", *repo.updated.Name)
		}
	})

	t.Run("a missing division is a 404", func(t *testing.T) {
		service, _ := newTestService(&fakeRepository{})

		_, err := service.UpdateDivisionByID(context.Background(), testDivisionID, UpdateDivisionServiceParams{Name: common.Pointer("Open")})

		wantAPIError(t, err, handler.CodeNotFound, "division not found")
	})

	// A field check the service misses is stored as is: the schema checks none of these.
	invalid := []struct {
		name   string
		params UpdateDivisionServiceParams
		want   string
	}{
		{"blank name", UpdateDivisionServiceParams{Name: common.Pointer("  ")}, "name is required"},
		{"negative bye points", UpdateDivisionServiceParams{ByePoints: common.Nullable[int16]{Set: true, Value: common.Pointer[int16](-1)}}, "bye_points must be at least 0"},
		{"unknown format", UpdateDivisionServiceParams{Format: common.Pointer[DivisionFormat]("snooker")}, "format must be one of"},
		{"unknown status", UpdateDivisionServiceParams{Status: common.Pointer[DivisionStatus]("ARCHIVED")}, "status must be one of"},
		{"lower-case status", UpdateDivisionServiceParams{Status: common.Pointer[DivisionStatus]("open")}, "status must be one of"},
		{"max teams 0", UpdateDivisionServiceParams{MaxTeams: common.Nullable[int16]{Set: true, Value: common.Pointer[int16](0)}}, "max_teams must be at least 1"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{division: stored()}
			service, _ := newTestService(repo)

			_, err := service.UpdateDivisionByID(context.Background(), testDivisionID, tt.params)

			wantAPIError(t, err, handler.CodeValidationFailed, tt.want)
			if len(repo.calls) != 0 {
				t.Errorf("calls = %v, want none for an invalid field", repo.calls)
			}
		})
	}

	// Each stored rule protects data the schema can't: a refused change must not be written.
	refused := []struct {
		name   string
		repo   *fakeRepository
		params UpdateDivisionServiceParams
		code   handler.ErrorCode
		want   string
	}{
		{
			"max teams below the team count",
			&fakeRepository{division: stored()},
			UpdateDivisionServiceParams{MaxTeams: common.Nullable[int16]{Set: true, Value: common.Pointer[int16](5)}},
			handler.CodeValidationFailed, "below the division's 6 teams",
		},
		{
			"format change once the division has matches",
			&fakeRepository{division: stored(), hasMatches: true},
			UpdateDivisionServiceParams{Format: common.Pointer(DivisionFormat9Ball)},
			handler.CodeValidationFailed, "format can't change",
		},
		{
			"a night some players already play elsewhere",
			&fakeRepository{division: stored(), hasClashPlayers: true},
			UpdateDivisionServiceParams{PlayDay: common.Pointer[int16](3)},
			handler.CodeConflict, "already play that night",
		},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			service, _ := newTestService(tt.repo)

			_, err := service.UpdateDivisionByID(context.Background(), testDivisionID, tt.params)

			wantAPIError(t, err, tt.code, tt.want)
			if tt.repo.called("UpdateDivisionByID") {
				t.Error("a refused update was written")
			}
		})
	}

	// The checks only run when the value changes: re-sending the stored format or night
	// must not be refused because of matches or players that were already fine.
	allowed := []struct {
		name    string
		repo    *fakeRepository
		params  UpdateDivisionServiceParams
		skipped string
	}{
		{
			"max teams equal to the team count",
			&fakeRepository{division: stored()},
			UpdateDivisionServiceParams{MaxTeams: common.Nullable[int16]{Set: true, Value: common.Pointer[int16](6)}},
			"",
		},
		{
			"max teams cleared on a division with teams",
			&fakeRepository{division: stored()},
			UpdateDivisionServiceParams{MaxTeams: common.Nullable[int16]{Set: true}},
			"",
		},
		{
			"the same format with matches",
			&fakeRepository{division: stored(), hasMatches: true},
			UpdateDivisionServiceParams{Format: common.Pointer(DivisionFormat8Ball)},
			"HasMatchesByID",
		},
		{
			"the same night with clashes elsewhere",
			&fakeRepository{division: stored(), hasClashPlayers: true},
			UpdateDivisionServiceParams{PlayDay: common.Pointer[int16](2)},
			"HasClashPlayersByPlayDay",
		},
	}
	for _, tt := range allowed {
		t.Run(tt.name, func(t *testing.T) {
			service, _ := newTestService(tt.repo)

			if _, err := service.UpdateDivisionByID(context.Background(), testDivisionID, tt.params); err != nil {
				t.Fatalf("refused: %v", err)
			}
			if tt.skipped != "" && tt.repo.called(tt.skipped) {
				t.Errorf("%s ran for an unchanged value", tt.skipped)
			}
		})
	}

	// A division that had no night yet still has to be checked when it gets one.
	t.Run("a first night is checked for clashes", func(t *testing.T) {
		division := stored()
		division.PlayDay = nil
		repo := &fakeRepository{division: division, hasClashPlayers: true}
		service, _ := newTestService(repo)

		_, err := service.UpdateDivisionByID(context.Background(), testDivisionID, UpdateDivisionServiceParams{PlayDay: common.Pointer[int16](2)})

		wantAPIError(t, err, handler.CodeConflict, "already play that night")
	})
}

// A malformed request is a client bug and is refused whole, before any division is touched.
func TestBulkDeleteDivisionsRequestIsValidated(t *testing.T) {
	uniqueIDs := func(n int) []string {
		ids := make([]string, n)
		for i := range ids {
			ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		}
		return ids
	}

	tests := []struct {
		name        string
		ids         []string
		wantCode    handler.ErrorCode
		wantReached int
	}{
		{"no ids", nil, handler.CodeValidationFailed, 0},
		{"one not a uuid", []string{testDivisionID, "abc"}, handler.CodeValidationFailed, 0},
		{"over the limit", uniqueIDs(maxBulkDivisionIDs + 1), handler.CodeValidationFailed, 0},
		{"at the limit", uniqueIDs(maxBulkDivisionIDs), 0, maxBulkDivisionIDs},
		{"repeats count once", append(uniqueIDs(maxBulkDivisionIDs), uniqueIDs(maxBulkDivisionIDs)...), 0, maxBulkDivisionIDs},
		{"a repeat in upper case counts once", []string{testDivisionID, strings.ToUpper(testDivisionID)}, 0, 1},
	}
	for _, tt := range tests {
		for _, permanent := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/permanent=%t", tt.name, permanent), func(t *testing.T) {
				repo := &fakeRepository{}
				service, _ := newTestService(repo)

				var err error
				reached := &repo.softDeletes
				if permanent {
					_, err = service.BulkPermanentDeleteDivisions(context.Background(), tt.ids)
					reached = &repo.permanentDeletes
				} else {
					_, err = service.BulkSoftDeleteDivisions(context.Background(), tt.ids)
				}

				if tt.wantCode == 0 && err != nil {
					t.Fatalf("err = %v, want none", err)
				}
				if tt.wantCode != 0 {
					wantAPIError(t, err, tt.wantCode, "")
				}
				if len(reached.called) != tt.wantReached {
					t.Errorf("divisions reaching the repository = %d, want %d", len(reached.called), tt.wantReached)
				}
			})
		}
	}

	t.Run("ids reach the repository canonical", func(t *testing.T) {
		repo := &fakeRepository{}
		service, _ := newTestService(repo)

		if _, err := service.BulkSoftDeleteDivisions(context.Background(), []string{strings.ToUpper(testDivisionID)}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(repo.softDeletes.called, ","); got != testDivisionID {
			t.Errorf("ids = %s, want %s", got, testDivisionID)
		}
	})
}

// One division that can't go must not stop the rest, and each failure is served with the
// public code and message of its sentinel: an unmapped one would read as a 500.
func TestBulkDeleteDivisionsIsBestEffort(t *testing.T) {
	const (
		missingID = "55555555-5555-4555-8555-555555555555"
		liveID    = "66666666-6666-4666-8666-666666666666"
		resultsID = "77777777-7777-4777-8777-777777777777"
	)

	t.Run("soft delete", func(t *testing.T) {
		repo := &fakeRepository{}
		repo.softDeletes.failures = map[string]error{missingID: ErrDivisionNotFound, liveID: ErrDivisionHasTeams}
		service, _ := newTestService(repo)

		result, err := service.BulkSoftDeleteDivisions(context.Background(), []string{testDivisionID, missingID, liveID})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(result.DeletedIDs, ","); got != testDivisionID {
			t.Errorf("deleted = %s, want %s", got, testDivisionID)
		}
		want := []BulkDeleteDivisionFailureResponse{
			{ID: missingID, Code: handler.CodeNotFound, Message: "division not found"},
			{ID: liveID, Code: handler.CodeConflict, Message: "the division still has teams"},
		}
		if got := newBulkDeleteDivisionsResponse(*result).Failed; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("failed = %+v\nwant     %+v", got, want)
		}
	})

	t.Run("permanent delete", func(t *testing.T) {
		repo := &fakeRepository{}
		repo.permanentDeletes.failures = map[string]error{
			liveID:    ErrDivisionNotSoftDeleted,
			resultsID: ErrDivisionHasResults,
		}
		service, _ := newTestService(repo)

		result, err := service.BulkPermanentDeleteDivisions(context.Background(), []string{liveID, testDivisionID, resultsID})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(result.DeletedIDs, ","); got != testDivisionID {
			t.Errorf("deleted = %s, want %s", got, testDivisionID)
		}
		want := []BulkDeleteDivisionFailureResponse{
			{ID: liveID, Code: handler.CodeConflict, Message: "delete the division before deleting it permanently"},
			{ID: resultsID, Code: handler.CodeConflict, Message: "the division has matches or stats, so it can't be deleted permanently"},
		}
		if got := newBulkDeleteDivisionsResponse(*result).Failed; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("failed = %+v\nwant     %+v", got, want)
		}
	})

	t.Run("a failed statement fails the request", func(t *testing.T) {
		repo := &fakeRepository{}
		repo.permanentDeletes.err = ErrDivisionHasResults
		service, _ := newTestService(repo)

		_, err := service.BulkPermanentDeleteDivisions(context.Background(), []string{testDivisionID})

		wantAPIError(t, err, handler.CodeConflict, "matches or stats")
	})
}

// The state query explains a division a bulk delete left; the order of the checks decides
// which reason a client sees when several hold.
func TestDivisionDeleteStateFailures(t *testing.T) {
	tests := []struct {
		name          string
		state         divisionDeleteState
		wantSoft      error
		wantPermanent error
	}{
		{"missing", divisionDeleteState{}, ErrDivisionNotFound, ErrDivisionNotFound},
		{"live with teams", divisionDeleteState{DivisionExists: true, HasTeams: true, HasResults: true}, ErrDivisionHasTeams, ErrDivisionNotSoftDeleted},
		{"deleted with results", divisionDeleteState{DivisionExists: true, IsDeleted: true, HasResults: true}, ErrDivisionNotFound, ErrDivisionHasResults},
		{"deleted with a live team", divisionDeleteState{DivisionExists: true, IsDeleted: true, HasTeams: true}, ErrDivisionNotFound, ErrDivisionHasTeams},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.state.softDeleteFailure(); !errors.Is(got, tt.wantSoft) {
				t.Errorf("soft delete failure = %v, want %v", got, tt.wantSoft)
			}
			if got := tt.state.permanentDeleteFailure(); !errors.Is(got, tt.wantPermanent) {
				t.Errorf("permanent delete failure = %v, want %v", got, tt.wantPermanent)
			}
		})
	}
}

// With no limit the query would run as LIMIT 1 (0 + the lookahead row), serving one
// division a page.
func TestListDivisionsAppliesTheDefaultLimit(t *testing.T) {
	repo := &fakeRepository{}
	service, _ := newTestService(repo)

	if _, err := service.ListDivisions(context.Background(), ListDivisionsServiceParams{SessionID: testSessionID}); err != nil {
		t.Fatal(err)
	}
	if repo.listed.Page.Limit != model.DefaultLimit {
		t.Errorf("limit = %d, want the default %d", repo.listed.Page.Limit, model.DefaultLimit)
	}
}
