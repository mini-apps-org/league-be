package teams

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	testDivisionID = "00000000-0000-4000-8000-000000000000"
	testTeamID     = "11111111-1111-4111-8111-111111111111"
	testOtherTeam  = "22222222-2222-4222-8222-222222222222"
	testCaptainID  = "33333333-3333-4333-8333-333333333333"
	testPlayerID   = "44444444-4444-4444-8444-444444444444"
)

// testLogger discards: the tests assert on results, not on log lines.
var testLogger = slog.New(slog.DiscardHandler)

// fakeRepository records the writes that reach it.
type fakeRepository struct {
	Repository
	activePlayerIDs  map[string]bool
	created          *CreateTeamServiceParams
	listedTeams      *ListTeamsServiceParams
	teamRows         []Team
	countCalls       int
	softDeletes      fakeBulkDeletes
	permanentDeletes fakeBulkDeletes
	updated          bool
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{activePlayerIDs: map[string]bool{testCaptainID: true, testPlayerID: true}}
}

func (f *fakeRepository) CreateTeam(_ context.Context, params CreateTeamServiceParams) (*Team, error) {
	f.created = &params
	return &Team{TeamCode: params.TeamCode}, nil
}

func (f *fakeRepository) IsActiveTeamPlayer(_ context.Context, _, playerID string) (bool, error) {
	return f.activePlayerIDs[playerID], nil
}

func (f *fakeRepository) UpdateTeamByID(_ context.Context, id string, _ UpdateTeamServiceParams) (*Team, error) {
	f.updated = true
	return &Team{ID: id}, nil
}

func (f *fakeRepository) ListTeams(_ context.Context, params ListTeamsServiceParams) ([]Team, error) {
	f.listedTeams = &params
	return f.teamRows, nil
}

func (f *fakeRepository) CountTeams(context.Context, ListTeamsServiceParams) (int64, error) {
	f.countCalls++
	return 42, nil
}

// fakeBulkDeletes answers BulkSoftDeleteTeams and BulkPermanentDeleteTeams: an id in
// failures fails with that sentinel, any other is deleted; err fails the whole statement.
// The ids of the last call are recorded.
type fakeBulkDeletes struct {
	failures map[string]error
	err      error
	called   []string
}

func (f *fakeBulkDeletes) delete(ids []string) (*BulkDeleteTeamsResult, error) {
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
	return newBulkDeleteTeamsResult(ids, deletedIDs, func(id string) error { return f.failures[id] }), nil
}

func (f *fakeRepository) BulkSoftDeleteTeams(_ context.Context, ids []string) (*BulkDeleteTeamsResult, error) {
	return f.softDeletes.delete(ids)
}

func (f *fakeRepository) BulkPermanentDeleteTeams(_ context.Context, ids []string) (*BulkDeleteTeamsResult, error) {
	return f.permanentDeletes.delete(ids)
}

func errorCode(err error) handler.ErrorCode {
	var apiErr *handler.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return 0
}

// A captain off the roster could not be put up in a match; the service is the only
// place this is checked, since the schema's FK accepts any player.
func TestUpdateTeamCaptainMustBeOnRoster(t *testing.T) {
	tests := []struct {
		name     string
		playerID string
		wantCode handler.ErrorCode
		wantSave bool
	}{
		{"on roster", testPlayerID, 0, true},
		{"not on roster", "55555555-5555-4555-8555-555555555555", handler.CodeValidationFailed, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			_, err := NewService(repo, testLogger).UpdateTeamByID(context.Background(), testTeamID, UpdateTeamServiceParams{
				CaptainPlayerID: &tt.playerID,
			})

			if got := errorCode(err); got != tt.wantCode {
				t.Fatalf("error code = %d, want %d (err: %v)", got, tt.wantCode, err)
			}
			if details := handler.AsAPIError(err).Details; err != nil &&
				(len(details) != 1 || details[0].Field != "captain_player_id" || details[0].Rule != ruleActiveRosterPlayer) {
				t.Errorf("details = %+v, want one captain_player_id/%s", details, ruleActiveRosterPlayer)
			}
			if repo.updated != tt.wantSave {
				t.Errorf("updated = %v, want %v", repo.updated, tt.wantSave)
			}
		})
	}
}

// A wrapped sentinel must still map to its status: the repository wraps errors from
// inside a transaction, and a lost mapping would serve 500 for a plain 409.
func TestMapFeatureErrorUnwrapsSentinels(t *testing.T) {
	tests := []struct {
		sentinel error
		want     handler.ErrorCode
	}{
		{ErrTeamNotFound, handler.CodeNotFound},
		{ErrPlayerNotFound, handler.CodeNotFound},
		{ErrTeamNotInDivision, handler.CodeNotFound},
		{ErrDivisionNotFound, handler.CodeValidationFailed},
		{ErrVenueNotFound, handler.CodeValidationFailed},
		{ErrDuplicateTeamCode, handler.CodeConflict},
		{ErrTeamHasMatches, handler.CodeConflict},
		{ErrTeamNotSoftDeleted, handler.CodeConflict},
	}

	for _, tt := range tests {
		t.Run(tt.sentinel.Error(), func(t *testing.T) {
			wrapped := errors.Join(errors.New("teams: transfer player"), tt.sentinel)
			if got := errorCode(handler.MapFeatureError(wrapped, teamErrorMappings)); got != tt.want {
				t.Errorf("code = %d, want %d", got, tt.want)
			}
		})
	}
}

// List filters reach SQL as uuid casts: a malformed id must stop at a 400 rather than a
// Postgres cast error served as 500, and a search term is trimmed so " cue " finds "Cue".
func TestListFiltersAreValidated(t *testing.T) {
	longQuery := strings.Repeat("a", maxSearchQueryLength+1)

	tests := []struct {
		name      string
		params    ListTeamsServiceParams
		wantCode  handler.ErrorCode
		wantQuery string
	}{
		{"no filters", ListTeamsServiceParams{}, 0, ""},
		{"trimmed search", ListTeamsServiceParams{Query: "  cue  "}, 0, "cue"},
		{"blank search", ListTeamsServiceParams{Query: "   "}, 0, ""},
		{"division not a uuid", ListTeamsServiceParams{DivisionID: "abc"}, handler.CodeValidationFailed, ""},
		{"venue not a uuid", ListTeamsServiceParams{VenueID: "abc"}, handler.CodeValidationFailed, ""},
		{"search too long", ListTeamsServiceParams{Query: longQuery}, handler.CodeValidationFailed, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			_, err := NewService(repo, testLogger).ListTeams(context.Background(), tt.params)

			if got := errorCode(err); got != tt.wantCode {
				t.Fatalf("error code = %d, want %d (err: %v)", got, tt.wantCode, err)
			}
			if tt.wantCode != 0 {
				if repo.listedTeams != nil {
					t.Error("an invalid filter reached the repository")
				}
				return
			}
			if repo.listedTeams.Query != tt.wantQuery {
				t.Errorf("query = %q, want %q", repo.listedTeams.Query, tt.wantQuery)
			}
		})
	}
}

// The cursor is client-held. An edited value must stop at a 400: in SQL it becomes
// $n::timestamptz or $n::integer, and a failed cast would be served as a 500.
func TestListCursorIsValidated(t *testing.T) {
	byCreatedAt := model.SortParams{Field: TeamSortByCreatedAt}
	cursor := func(value, id string) string {
		return model.EncodeCursor(model.Cursor{Sort: byCreatedAt.String(), LastValue: value, LastID: id})
	}

	tests := []struct {
		name     string
		cursor   string
		wantCode handler.ErrorCode
	}{
		{"valid", cursor("2026-11-22T07:00:00.123456Z", testTeamID), 0},
		{"value not a time", cursor("yesterday", testTeamID), handler.CodeValidationFailed},
		{"id not a uuid", cursor("2026-11-22T07:00:00Z", "abc"), handler.CodeValidationFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			_, err := NewService(repo, testLogger).ListTeams(context.Background(), ListTeamsServiceParams{
				Sort: byCreatedAt,
				Page: model.CursorParams{Cursor: tt.cursor},
			})

			if got := errorCode(err); got != tt.wantCode {
				t.Fatalf("error code = %d, want %d (err: %v)", got, tt.wantCode, err)
			}
			if (repo.listedTeams != nil) != (tt.wantCode == 0) {
				t.Errorf("reached repository = %v, want %v", repo.listedTeams != nil, tt.wantCode == 0)
			}
		})
	}
}

// The next cursor must carry the last served row's value in the sort column; one built
// from another column would start the next page in the wrong place.
func TestListTeamsNextCursor(t *testing.T) {
	repo := newFakeRepository()
	for i := range model.DefaultLimit + 1 {
		repo.teamRows = append(repo.teamRows, Team{ID: strings.Repeat(string(rune('a'+i)), 3), Name: string(rune('A' + i))})
	}

	byNameDesc := model.SortParams{Field: TeamSortByName, Desc: true}
	page, err := NewService(repo, testLogger).ListTeams(context.Background(), ListTeamsServiceParams{Sort: byNameDesc})
	if err != nil {
		t.Fatal(err)
	}
	if repo.listedTeams.Page.Limit != model.DefaultLimit {
		t.Errorf("repository asked for limit %d, want %d", repo.listedTeams.Page.Limit, model.DefaultLimit)
	}
	if len(page.Items) != model.DefaultLimit || page.NextCursor == nil {
		t.Fatalf("got %d items, next %v; want %d and a cursor", len(page.Items), page.NextCursor, model.DefaultLimit)
	}

	next, err := model.DecodeCursor(*page.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	last := page.Items[len(page.Items)-1]
	want := model.Cursor{Sort: "-name", LastValue: last.Name, LastID: last.ID}
	if *next != want {
		t.Errorf("next cursor = %+v, want %+v", *next, want)
	}
}

// A client's limit must reach the query as limit+1 and size the page; dropping it would
// silently serve the default 10.
func TestListTeamsHonoursLimit(t *testing.T) {
	repo := newFakeRepository()
	for i := range 6 {
		repo.teamRows = append(repo.teamRows, Team{ID: string(rune('a' + i)), TeamCode: string(rune('A' + i))})
	}

	page, err := NewService(repo, testLogger).ListTeams(context.Background(), ListTeamsServiceParams{
		Page: model.CursorParams{Limit: 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if repo.listedTeams.Page.Limit != 5 {
		t.Errorf("repository asked for limit %d, want 5", repo.listedTeams.Page.Limit)
	}
	if len(page.Items) != 5 || page.NextCursor == nil {
		t.Errorf("got %d items, next %v; want 5 and a cursor", len(page.Items), page.NextCursor)
	}
}

// The total costs a second query, so it is counted once per list view: on the first page,
// and never again while the client follows cursors.
func TestListTotalOnFirstPageOnly(t *testing.T) {
	sort := model.SortParams{Field: TeamSortByTeamCode}
	laterPage := model.EncodeCursor(model.Cursor{Sort: sort.String(), LastValue: "41503", LastID: testTeamID})

	tests := []struct {
		name       string
		cursor     string
		wantTotal  *int64
		wantCounts int
	}{
		{"first page", "", ptr(int64(42)), 1},
		{"later page", laterPage, nil, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			page, err := NewService(repo, testLogger).ListTeams(context.Background(), ListTeamsServiceParams{
				Sort: sort,
				Page: model.CursorParams{Cursor: tt.cursor},
			})
			if err != nil {
				t.Fatal(err)
			}
			if repo.countCalls != tt.wantCounts {
				t.Errorf("count queries = %d, want %d", repo.countCalls, tt.wantCounts)
			}
			if (page.Total == nil) != (tt.wantTotal == nil) || (page.Total != nil && *page.Total != *tt.wantTotal) {
				t.Errorf("total = %v, want %v", page.Total, tt.wantTotal)
			}
		})
	}
}

// Each id reaches the repository once, keeping its first position. Writing ids in
// canonical form is BulkDeleteTeamsRequest.Normalise's job.
func TestBulkDeleteTeamsSendsEachIDOnce(t *testing.T) {
	repo := newFakeRepository()
	ids := []string{testTeamID, testOtherTeam, testTeamID}
	if _, err := NewService(repo, testLogger).BulkSoftDeleteTeams(context.Background(), ids); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(repo.softDeletes.called, ","), testTeamID+","+testOtherTeam; got != want {
		t.Errorf("ids passed = %s, want %s", got, want)
	}
}

// Best effort: a team that cannot be deleted is reported with the code the single delete
// returns, and the others are still deleted. A failure of the statement itself fails the
// whole request, as a 500 without its cause.
func TestBulkDeleteTeamsIsBestEffort(t *testing.T) {
	const missingID = "55555555-5555-4555-8555-555555555555"
	const liveID = "66666666-6666-4666-8666-666666666666"

	t.Run("soft delete", func(t *testing.T) {
		repo := newFakeRepository()
		repo.softDeletes.failures = map[string]error{missingID: ErrTeamNotFound}

		result, err := NewService(repo, testLogger).
			BulkSoftDeleteTeams(context.Background(), []string{testTeamID, missingID, testOtherTeam})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := strings.Join(result.DeletedIDs, ","), testTeamID+","+testOtherTeam; got != want {
			t.Errorf("deleted = %s, want %s", got, want)
		}
		want := []BulkDeleteTeamFailureResponse{{ID: missingID, Code: handler.CodeNotFound, Message: "team not found"}}
		if got := newBulkDeleteTeamsResponse(*result).Failed; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("failed = %+v\nwant     %+v", got, want)
		}
	})

	t.Run("permanent delete", func(t *testing.T) {
		repo := newFakeRepository()
		repo.permanentDeletes.failures = map[string]error{
			missingID:  ErrTeamNotFound,
			liveID:     ErrTeamNotSoftDeleted,
			testTeamID: ErrTeamHasMatches,
		}

		result, err := NewService(repo, testLogger).
			BulkPermanentDeleteTeams(context.Background(), []string{testTeamID, missingID, liveID, testOtherTeam})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(result.DeletedIDs, ","); got != testOtherTeam {
			t.Errorf("deleted = %s, want %s", got, testOtherTeam)
		}
		want := []BulkDeleteTeamFailureResponse{
			{ID: testTeamID, Code: handler.CodeConflict, Message: "the team has scheduled or played matches"},
			{ID: missingID, Code: handler.CodeNotFound, Message: "team not found"},
			{ID: liveID, Code: handler.CodeConflict, Message: "delete the team before deleting it permanently"},
		}
		if got := newBulkDeleteTeamsResponse(*result).Failed; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("failed = %+v\nwant     %+v", got, want)
		}
	})

	t.Run("statement failure fails the request", func(t *testing.T) {
		repo := newFakeRepository()
		repo.softDeletes.err = errors.New("teams: bulk soft delete teams: connection reset by peer")

		_, err := NewService(repo, testLogger).
			BulkSoftDeleteTeams(context.Background(), []string{testTeamID})
		if got := handler.AsAPIError(err); got.Code != handler.CodeInternal || strings.Contains(got.Message, "connection reset") {
			t.Errorf("error = %d %q, want %d without its cause", got.Code, got.Message, handler.CodeInternal)
		}
	})
}

// Every requested id must appear exactly once, in request order, whether the statement
// returned it or not — the client matches results back to its selection by position too.
func TestNewBulkDeleteTeamsResult(t *testing.T) {
	result := newBulkDeleteTeamsResult([]string{"a", "b", "c", "d"}, []string{"d", "b"}, func(string) error { return ErrTeamNotFound })

	if got := strings.Join(result.DeletedIDs, ","); got != "b,d" {
		t.Errorf("deleted = %s, want b,d", got)
	}
	var failed []string
	for _, failure := range result.Failures {
		failed = append(failed, failure.TeamID)
	}
	if got := strings.Join(failed, ","); got != "a,c" {
		t.Errorf("failed = %s, want a,c", got)
	}
}
