package roster

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
	"github.com/nguyentanvinh/league-be/internal/teams"
)

const (
	testDivisionID = "00000000-0000-4000-8000-000000000000"
	testTeamID     = "11111111-1111-4111-8111-111111111111"
	testOtherTeam  = "22222222-2222-4222-8222-222222222222"
	testCaptainID  = "33333333-3333-4333-8333-333333333333"
	testPlayerID   = "44444444-4444-4444-8444-444444444444"
	testUnpaidID   = "66666666-6666-4666-8666-666666666666"
	testOtherCapID = "77777777-7777-4777-8777-777777777777"

	testAdminUser        = "user-admin"
	testCaptainUser      = "user-captain"
	testOtherCaptainUser = "user-other-captain"
	testNoPlayerUser     = "user-without-player"
)

// testLogger discards: tests assert on results, not logs.
var testLogger = slog.New(slog.DiscardHandler)

// fakePermissions grants team.update to testAdminUser only, as the seed does to SUPER_ADMIN.
type fakePermissions struct{}

func (fakePermissions) GetPermissionCodesByUserID(_ context.Context, userID string) ([]string, error) {
	if userID == testAdminUser {
		return []string{"roster.create", "team.update"}, nil
	}
	return []string{"roster.create", "roster.update", "roster.delete"}, nil
}

// fakeTeamReader holds testTeamID captained by testCaptainID and testOtherTeam captained
// by testOtherCapID; every team has entered every division.
type fakeTeamReader struct{}

func (fakeTeamReader) GetTeamByID(_ context.Context, id string) (*teams.Team, error) {
	if id != testTeamID && id != testOtherTeam {
		return nil, teams.ErrTeamNotFound
	}
	captainID := testCaptainID
	if id == testOtherTeam {
		captainID = testOtherCapID
	}
	return &teams.Team{ID: id, CaptainPlayerID: &captainID}, nil
}

func (fakeTeamReader) GetDivisionTeam(_ context.Context, divisionID, teamID string) (*teams.DivisionTeam, error) {
	return &teams.DivisionTeam{DivisionID: divisionID, TeamID: teamID}, nil
}

// fakeTransactor runs fn directly and records a rollback.
type fakeTransactor struct {
	rolledBack bool
}

func (f *fakeTransactor) RunInTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	err := fn(ctx)
	f.rolledBack = err != nil
	return err
}

func newTestService(repo *fakeRepository) Service {
	return NewService(repo, fakeTeamReader{}, fakePermissions{}, repo.transactor, testLogger)
}

// fakeRepository records the writes that reach it; tests set its roster summary.
type fakeRepository struct {
	Repository
	transactor   *fakeTransactor
	countCalls   int
	listedRoster *ListRosterPlayersServiceParams
	listedEvents *ListRosterEventsServiceParams
	added        bool
	removed      bool
	transferred  bool

	rules    RosterRules
	summary  RosterSummary
	lockErr  error // returned by LockRosterRules, e.g. ErrRosterSessionClosed
	eventErr error // returned by CreateRosterEvent
	locked   []divisionTeam
	events   []CreateRosterEventServiceParams
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{transactor: &fakeTransactor{}}
}

func (f *fakeRepository) LockRosterRules(_ context.Context, divisionID, teamID string) (*RosterRules, error) {
	if f.lockErr != nil {
		return nil, f.lockErr
	}
	f.locked = append(f.locked, divisionTeam{DivisionID: divisionID, TeamID: teamID})
	rules := f.rules
	return &rules, nil
}

func (f *fakeRepository) GetRosterSummaryByTeamID(context.Context, string, string) (*RosterSummary, error) {
	summary := f.summary
	return &summary, nil
}

func (f *fakeRepository) CreateRosterEvent(_ context.Context, params CreateRosterEventServiceParams) error {
	if f.eventErr != nil {
		return f.eventErr
	}
	f.events = append(f.events, params)
	return nil
}

// GetRosterConfirmationByTeamID derives the confirmation from logged events, like the query.
func (f *fakeRepository) GetRosterConfirmationByTeamID(_ context.Context, divisionID, teamID string) (*RosterConfirmation, error) {
	confirmation := &RosterConfirmation{DivisionID: divisionID, TeamID: teamID}
	for _, event := range slices.Backward(f.events) {
		if event.DivisionID != divisionID || event.TeamID != teamID {
			continue
		}
		if event.EventType == RosterEventConfirmed {
			confirmedAt, confirmedBy := time.Now(), event.ChangedBy
			confirmation.RosterConfirmedAt, confirmation.RosterConfirmedBy = &confirmedAt, &confirmedBy
		}
		break
	}
	return confirmation, nil
}

func (f *fakeRepository) ListRosterEventsByTeamID(_ context.Context, params ListRosterEventsServiceParams) ([]RosterEvent, error) {
	f.listedEvents = &params
	return []RosterEvent{}, nil
}

func (f *fakeRepository) GetPlayerIDByUserID(_ context.Context, userID string) (string, error) {
	switch userID {
	case testCaptainUser:
		return testCaptainID, nil
	case testOtherCaptainUser:
		return testOtherCapID, nil
	default:
		return "", ErrPlayerNotFound
	}
}

func (f *fakeRepository) IsPaidPlayer(_ context.Context, playerID string) (bool, error) {
	return playerID != testUnpaidID, nil
}

func (f *fakeRepository) AddRosterPlayer(context.Context, RosterEntryServiceParams) error {
	f.added = true
	return nil
}

func (f *fakeRepository) GetRosterPlayer(_ context.Context, params RosterEntryServiceParams) (*RosterPlayer, error) {
	return &RosterPlayer{TeamID: params.TeamID, PlayerID: params.PlayerID}, nil
}

func (f *fakeRepository) RemoveRosterPlayer(context.Context, RosterEntryServiceParams) error {
	f.removed = true
	return nil
}

func (f *fakeRepository) TransferRosterPlayer(context.Context, TransferRosterPlayerServiceParams) error {
	f.transferred = true
	return nil
}

func (f *fakeRepository) CountRosterPlayersByTeamID(context.Context, ListRosterPlayersServiceParams) (int64, error) {
	f.countCalls++
	return 7, nil
}

func (f *fakeRepository) ListRosterPlayersByTeamID(_ context.Context, params ListRosterPlayersServiceParams) ([]RosterPlayer, error) {
	f.listedRoster = &params
	return []RosterPlayer{}, nil
}

func errorCode(err error) handler.ErrorCode {
	var apiErr *handler.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return 0
}

// The captain can't leave: teams.captain_player_id would name a player off the team.
func TestCaptainCannotLeaveRoster(t *testing.T) {
	captainEntry := RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testCaptainID}

	tests := []struct {
		name string
		run  func(Service) error
	}{
		{"remove", func(s Service) error {
			return s.RemoveRosterPlayer(context.Background(), testAdminUser, captainEntry)
		}},
		{"transfer", func(s Service) error {
			_, err := s.TransferRosterPlayer(context.Background(), testAdminUser, TransferRosterPlayerServiceParams{
				From: captainEntry, ToTeamID: testOtherTeam,
			})
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			err := tt.run(newTestService(repo))

			if got := errorCode(err); got != handler.CodeConflict {
				t.Fatalf("error code = %d, want %d (err: %v)", got, handler.CodeConflict, err)
			}
			if repo.removed || repo.transferred {
				t.Error("the roster write reached the repository")
			}
		})
	}
}

// A transfer to the same team would reset joined_at; an absent division means the current one.
func TestTransferToSameRosterRejected(t *testing.T) {
	repo := newFakeRepository()
	_, err := newTestService(repo).TransferRosterPlayer(context.Background(), testAdminUser, TransferRosterPlayerServiceParams{
		From:     RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID},
		ToTeamID: testTeamID,
	})

	if got := errorCode(err); got != handler.CodeValidationFailed {
		t.Fatalf("error code = %d, want %d (err: %v)", got, handler.CodeValidationFailed, err)
	}
	if repo.transferred {
		t.Error("the transfer reached the repository")
	}
}

// Every captain holds roster.*, so only the scope check stops poaching another team's players.
func TestRosterWritesAreCaptainScoped(t *testing.T) {
	ownPlayer := RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID}
	otherTeamPlayer := RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testOtherTeam, PlayerID: testPlayerID}
	unpaidPlayer := RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testUnpaidID}

	add := func(entry RosterEntryServiceParams) func(Service, string) error {
		return func(s Service, user string) error {
			_, err := s.AddRosterPlayer(context.Background(), user, entry)
			return err
		}
	}
	remove := func(entry RosterEntryServiceParams) func(Service, string) error {
		return func(s Service, user string) error {
			return s.RemoveRosterPlayer(context.Background(), user, entry)
		}
	}
	transfer := func(from RosterEntryServiceParams, toTeamID string) func(Service, string) error {
		return func(s Service, user string) error {
			_, err := s.TransferRosterPlayer(context.Background(), user, TransferRosterPlayerServiceParams{From: from, ToTeamID: toTeamID})
			return err
		}
	}

	tests := []struct {
		name     string
		user     string
		run      func(Service, string) error
		wantCode handler.ErrorCode
	}{
		{"captain adds to own team", testCaptainUser, add(ownPlayer), 0},
		{"captain adds to another team", testCaptainUser, add(otherTeamPlayer), handler.CodePermissionDenied},
		{"captain adds unpaid member", testCaptainUser, add(unpaidPlayer), handler.CodePermissionDenied},
		{"admin adds unpaid member", testAdminUser, add(unpaidPlayer), 0},
		{"captain removes from own team", testCaptainUser, remove(ownPlayer), 0},
		{"captain removes from another team", testCaptainUser, remove(otherTeamPlayer), handler.CodePermissionDenied},
		{"user with no player removes", testNoPlayerUser, remove(ownPlayer), handler.CodePermissionDenied},
		{"captain poaches onto own team", testCaptainUser, transfer(otherTeamPlayer, testTeamID), handler.CodePermissionDenied},
		{"captain pushes onto another team", testCaptainUser, transfer(ownPlayer, testOtherTeam), handler.CodePermissionDenied},
		{"admin transfers", testAdminUser, transfer(ownPlayer, testOtherTeam), 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			err := tt.run(newTestService(repo), tt.user)

			if got := errorCode(err); got != tt.wantCode {
				t.Fatalf("error code = %d, want %d (err: %v)", got, tt.wantCode, err)
			}
			wrote := repo.added || repo.removed || repo.transferred
			if wrote != (tt.wantCode == 0) {
				t.Errorf("write reached repository = %v, want %v", wrote, tt.wantCode == 0)
			}
		})
	}
}

// A wrapped sentinel must still map to its status, or a 409 would be served as a 500.
func TestMapFeatureErrorUnwrapsSentinels(t *testing.T) {
	tests := []struct {
		sentinel error
		want     handler.ErrorCode
	}{
		{ErrPlayerNotFound, handler.CodeNotFound},
		{ErrRosterPlayerNotFound, handler.CodeNotFound},
		{ErrPlayerAlreadyInDivision, handler.CodeConflict},
		{teams.ErrTeamNotFound, handler.CodeNotFound},
		{teams.ErrTeamNotInDivision, handler.CodeNotFound},
		{ErrRosterSessionClosed, handler.CodeConflict},
	}

	for _, tt := range tests {
		t.Run(tt.sentinel.Error(), func(t *testing.T) {
			wrapped := errors.Join(errors.New("roster: transfer player"), tt.sentinel)
			if got := errorCode(handler.MapFeatureError(wrapped, rosterErrorMappings)); got != tt.want {
				t.Errorf("code = %d, want %d", got, tt.want)
			}
		})
	}
}

// An over-long search term is a 400 before the repository.
func TestListRosterPlayersValidatesSearch(t *testing.T) {
	repo := newFakeRepository()
	_, err := newTestService(repo).ListRosterPlayersByTeamID(context.Background(), ListRosterPlayersServiceParams{
		DivisionID: testDivisionID, TeamID: testTeamID, Query: strings.Repeat("a", maxSearchQueryLength+1),
	})
	if got := errorCode(err); got != handler.CodeValidationFailed {
		t.Fatalf("error code = %d, want %d (err: %v)", got, handler.CodeValidationFailed, err)
	}
	if repo.listedRoster != nil {
		t.Error("an invalid search reached the repository")
	}
}

// The total is a second query, so only the first page counts it.
func TestListRosterPlayersTotalOnFirstPage(t *testing.T) {
	repo := newFakeRepository()
	page, err := newTestService(repo).ListRosterPlayersByTeamID(context.Background(), ListRosterPlayersServiceParams{
		DivisionID: testDivisionID, TeamID: testTeamID, Sort: model.SortParams{Field: RosterSortByFullName},
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total == nil || *page.Total != 7 {
		t.Errorf("total = %v, want 7", page.Total)
	}
	if repo.countCalls != 1 {
		t.Errorf("count queries = %d, want 1", repo.countCalls)
	}
}

// An edited cursor is a 400, not a failed SQL cast and a 500.
func TestListRosterCursorIsValidated(t *testing.T) {
	cursor := func(sort model.SortParams, value string) string {
		return model.EncodeCursor(model.Cursor{Sort: sort.String(), LastValue: value, LastID: testPlayerID})
	}
	byJoinedAt := model.SortParams{Field: RosterSortByJoinedAt}
	bySkillLevel := model.SortParams{Field: RosterSortBySkillLevel}

	tests := []struct {
		name     string
		sort     model.SortParams
		cursor   string
		wantCode handler.ErrorCode
	}{
		{"valid time", byJoinedAt, cursor(byJoinedAt, "2026-11-22T07:00:00.123456Z"), 0},
		{"value not a time", byJoinedAt, cursor(byJoinedAt, "yesterday"), handler.CodeValidationFailed},
		{"valid integer", bySkillLevel, cursor(bySkillLevel, "5"), 0},
		{"value not an integer", bySkillLevel, cursor(bySkillLevel, "five"), handler.CodeValidationFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			_, err := newTestService(repo).ListRosterPlayersByTeamID(context.Background(), ListRosterPlayersServiceParams{
				DivisionID: testDivisionID, TeamID: testTeamID, Sort: tt.sort,
				Page: model.CursorParams{Cursor: tt.cursor},
			})

			if got := errorCode(err); got != tt.wantCode {
				t.Fatalf("error code = %d, want %d (err: %v)", got, tt.wantCode, err)
			}
			if (repo.listedRoster != nil) != (tt.wantCode == 0) {
				t.Errorf("reached repository = %v, want %v", repo.listedRoster != nil, tt.wantCode == 0)
			}
		})
	}
}

func int16Rule(value int16) *int16 { return &value }

// A nil rule never fails, a roster at a limit passes, and a confirm reports every broken rule.
func TestCheckRosterRules(t *testing.T) {
	allRules := RosterRules{MinPlayers: int16Rule(3), MaxPlayers: int16Rule(8)}

	tests := []struct {
		name    string
		rules   RosterRules
		summary RosterSummary
		stage   rosterCheckStage
		want    int // failures
	}{
		{"no rules", RosterRules{}, RosterSummary{ActivePlayers: 99}, rosterCheckOnAdd, 0},
		{"no rules, unpaid player, confirm", RosterRules{}, RosterSummary{ActivePlayers: 1, UnpaidPlayers: 1}, rosterCheckOnConfirm, 1},
		{"at max players", allRules, RosterSummary{ActivePlayers: 8}, rosterCheckOnAdd, 0},
		{"one over max players", allRules, RosterSummary{ActivePlayers: 9}, rosterCheckOnAdd, 1},
		{"under min players on add", allRules, RosterSummary{ActivePlayers: 1}, rosterCheckOnAdd, 0},
		{"under min players on confirm", allRules, RosterSummary{ActivePlayers: 2}, rosterCheckOnConfirm, 1},
		{"at min players on confirm", allRules, RosterSummary{ActivePlayers: 3}, rosterCheckOnConfirm, 0},
		{"unpaid player on add", allRules, RosterSummary{ActivePlayers: 3, UnpaidPlayers: 1}, rosterCheckOnAdd, 0},
		{"every rule broken on confirm", allRules, RosterSummary{ActivePlayers: 2, UnpaidPlayers: 1}, rosterCheckOnConfirm, 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := checkRosterRules(tt.rules, tt.summary, tt.stage); len(got) != tt.want {
				t.Errorf("failures = %q, want %d", got, tt.want)
			}
		})
	}
}

// Each write logs one event per team it touched, with the actor.
func TestRosterWritesLogEvents(t *testing.T) {
	entry := RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID}

	tests := []struct {
		name string
		run  func(Service) error
		want []CreateRosterEventServiceParams
	}{
		{"add", func(s Service) error {
			_, err := s.AddRosterPlayer(context.Background(), testAdminUser, entry)
			return err
		}, []CreateRosterEventServiceParams{
			{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID, EventType: RosterEventAdded, ChangedBy: testAdminUser},
		}},
		{"remove", func(s Service) error {
			return s.RemoveRosterPlayer(context.Background(), testAdminUser, entry)
		}, []CreateRosterEventServiceParams{
			{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID, EventType: RosterEventRemoved, ChangedBy: testAdminUser},
		}},
		{"transfer", func(s Service) error {
			_, err := s.TransferRosterPlayer(context.Background(), testAdminUser, TransferRosterPlayerServiceParams{From: entry, ToTeamID: testOtherTeam})
			return err
		}, []CreateRosterEventServiceParams{
			{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID, EventType: RosterEventTransferredOut, ChangedBy: testAdminUser, RelatedTeamID: testOtherTeam},
			{DivisionID: testDivisionID, TeamID: testOtherTeam, PlayerID: testPlayerID, EventType: RosterEventTransferredIn, ChangedBy: testAdminUser, RelatedTeamID: testTeamID},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			if err := tt.run(newTestService(repo)); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(repo.events, tt.want) {
				t.Errorf("events = %+v, want %+v", repo.events, tt.want)
			}
		})
	}
}

// A failed event write rolls back the change, so the log never misses one.
func TestFailedEventRollsBackRosterWrite(t *testing.T) {
	repo := newFakeRepository()
	repo.eventErr = errors.New("insert failed")

	_, err := newTestService(repo).AddRosterPlayer(context.Background(), testAdminUser,
		RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID})

	if err == nil {
		t.Fatal("add succeeded although its event failed")
	}
	if !repo.transactor.rolledBack {
		t.Error("the transaction was committed")
	}
}

// A join over a limit fails after the insert, so it rolls back and logs nothing.
func TestAddOverRosterLimitRollsBack(t *testing.T) {
	repo := newFakeRepository()
	repo.rules = RosterRules{MaxPlayers: int16Rule(8)}
	repo.summary = RosterSummary{ActivePlayers: 9}

	_, err := newTestService(repo).AddRosterPlayer(context.Background(), testAdminUser,
		RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID})

	if got := errorCode(err); got != handler.CodeConflict {
		t.Fatalf("error code = %d, want %d (err: %v)", got, handler.CodeConflict, err)
	}
	if !strings.Contains(err.Error(), "at most 8") {
		t.Errorf("message %q does not name the rule", err.Error())
	}
	if !repo.transactor.rolledBack || len(repo.events) > 0 {
		t.Errorf("rolled back = %v, events = %d; want a rollback and no event", repo.transactor.rolledBack, len(repo.events))
	}
}

// A past session's rosters are read-only: every write, confirm included, is a 409.
func TestClosedSessionRejectsRosterWrites(t *testing.T) {
	entry := RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: testTeamID, PlayerID: testPlayerID}

	tests := []struct {
		name string
		run  func(Service) error
	}{
		{"add", func(s Service) error {
			_, err := s.AddRosterPlayer(context.Background(), testAdminUser, entry)
			return err
		}},
		{"remove", func(s Service) error { return s.RemoveRosterPlayer(context.Background(), testAdminUser, entry) }},
		{"transfer", func(s Service) error {
			_, err := s.TransferRosterPlayer(context.Background(), testAdminUser, TransferRosterPlayerServiceParams{From: entry, ToTeamID: testOtherTeam})
			return err
		}},
		{"confirm", func(s Service) error {
			_, err := s.ConfirmRoster(context.Background(), testAdminUser, testDivisionID, testTeamID)
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			repo.lockErr = ErrRosterSessionClosed

			if got := errorCode(tt.run(newTestService(repo))); got != handler.CodeConflict {
				t.Fatalf("error code = %d, want %d", got, handler.CodeConflict)
			}
			if repo.added || repo.removed || repo.transferred || len(repo.events) > 0 {
				t.Error("a write reached the repository")
			}
		})
	}
}

// Opposite transfers must lock in the same order, or they could deadlock.
func TestTransferLocksRostersInFixedOrder(t *testing.T) {
	transfer := func(fromTeam, toTeam string) []divisionTeam {
		repo := newFakeRepository()
		_, err := newTestService(repo).TransferRosterPlayer(context.Background(), testAdminUser, TransferRosterPlayerServiceParams{
			From:     RosterEntryServiceParams{DivisionID: testDivisionID, TeamID: fromTeam, PlayerID: testPlayerID},
			ToTeamID: toTeam,
		})
		if err != nil {
			t.Fatal(err)
		}
		return repo.locked
	}

	if forward, backward := transfer(testTeamID, testOtherTeam), transfer(testOtherTeam, testTeamID); !slices.Equal(forward, backward) {
		t.Errorf("lock order differs by direction: %v and %v", forward, backward)
	}
}

// A failed confirm lists every broken rule and records nothing.
func TestConfirmRosterReportsEveryBrokenRule(t *testing.T) {
	repo := newFakeRepository()
	repo.rules = RosterRules{MinPlayers: int16Rule(3)}
	repo.summary = RosterSummary{ActivePlayers: 2, UnpaidPlayers: 1}

	_, err := newTestService(repo).ConfirmRoster(context.Background(), testAdminUser, testDivisionID, testTeamID)

	if got := errorCode(err); got != handler.CodeValidationFailed {
		t.Fatalf("error code = %d, want %d (err: %v)", got, handler.CodeValidationFailed, err)
	}
	for _, part := range []string{"at least 3", "unpaid"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("message %q does not mention %q", err.Error(), part)
		}
	}
	if len(repo.events) > 0 {
		t.Error("a failed confirm was recorded")
	}
}

// A passing confirm logs CONFIRMED and returns the confirmation that event makes.
func TestConfirmRosterRecordsConfirmation(t *testing.T) {
	repo := newFakeRepository()
	repo.summary = RosterSummary{ActivePlayers: 5}

	confirmation, err := newTestService(repo).ConfirmRoster(context.Background(), testCaptainUser, testDivisionID, testTeamID)
	if err != nil {
		t.Fatal(err)
	}

	if confirmation.RosterConfirmedBy == nil || *confirmation.RosterConfirmedBy != testCaptainUser {
		t.Errorf("confirmed by = %v, want %s", confirmation.RosterConfirmedBy, testCaptainUser)
	}
	want := []CreateRosterEventServiceParams{{DivisionID: testDivisionID, TeamID: testTeamID, EventType: RosterEventConfirmed, ChangedBy: testCaptainUser}}
	if !slices.Equal(repo.events, want) {
		t.Errorf("events = %+v, want %+v", repo.events, want)
	}
}

// Only the captain of the team, or a user with team.update, may confirm its roster.
func TestConfirmRosterIsCaptainScoped(t *testing.T) {
	repo := newFakeRepository()
	_, err := newTestService(repo).ConfirmRoster(context.Background(), testOtherCaptainUser, testDivisionID, testTeamID)

	if got := errorCode(err); got != handler.CodePermissionDenied {
		t.Fatalf("error code = %d, want %d (err: %v)", got, handler.CodePermissionDenied, err)
	}
	if len(repo.events) > 0 {
		t.Error("the confirm reached the repository")
	}
}

// An edited history cursor is a 400 too.
func TestListRosterEventsCursorIsValidated(t *testing.T) {
	cursor := func(value string) string {
		return model.EncodeCursor(model.Cursor{Sort: rosterEventSort.String(), LastValue: value, LastID: testPlayerID})
	}

	tests := []struct {
		name     string
		cursor   string
		wantCode handler.ErrorCode
	}{
		{"first page", "", 0},
		{"valid time", cursor("2026-11-22T07:00:00.123456Z"), 0},
		{"value not a time", cursor("yesterday"), handler.CodeValidationFailed},
		{"cursor of another list", model.EncodeCursor(model.Cursor{Sort: "full_name", LastValue: "x", LastID: testPlayerID}), handler.CodeValidationFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			_, err := newTestService(repo).ListRosterEventsByTeamID(context.Background(), ListRosterEventsServiceParams{
				DivisionID: testDivisionID, TeamID: testTeamID, Page: model.CursorParams{Cursor: tt.cursor},
			})

			if got := errorCode(err); got != tt.wantCode {
				t.Fatalf("error code = %d, want %d (err: %v)", got, tt.wantCode, err)
			}
			if (repo.listedEvents != nil) != (tt.wantCode == 0) {
				t.Errorf("reached repository = %v, want %v", repo.listedEvents != nil, tt.wantCode == 0)
			}
		})
	}
}
