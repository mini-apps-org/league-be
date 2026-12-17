package players

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/handler"
	"github.com/nguyentanvinh/league-be/internal/platform/model"
)

const (
	testPlayerID      = "11111111-1111-4111-8111-111111111111"
	testOtherPlayerID = "22222222-2222-4222-8222-222222222222"
	testTeamID        = "33333333-3333-4333-8333-333333333333"
	testUserID        = "user-1"
)

var testLogger = slog.New(slog.DiscardHandler)

// fakeTransactor runs fn in place and counts the transactions opened.
type fakeTransactor struct{ calls int }

func (f *fakeTransactor) RunInTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	f.calls++
	return fn(ctx)
}

// fakeRepository answers from fields and records the writes that reach it.
type fakeRepository struct {
	Repository
	player        *Player // what Get… and Update… return; nil means not found
	players       []Player
	activeTeams   []PlayerTeam
	stats         PlayerSeasonStats
	softDeleteErr error
	created       *CreatePlayerServiceParams
	updated       *UpdatePlayerServiceParams
	histories     []CreateSkillLevelHistoryParams
	listed        *ListPlayersServiceParams
	countCalls    int
	pastTeamCalls int
	teamLookupIDs []string
	softDeletedBy string
}

func (f *fakeRepository) CreatePlayer(_ context.Context, params CreatePlayerServiceParams) (*Player, error) {
	f.created = &params
	return &Player{ID: testPlayerID, FullName: params.FullName, Status: params.Status}, nil
}

func (f *fakeRepository) GetPlayerByID(context.Context, string) (*Player, error) {
	if f.player == nil {
		return nil, ErrPlayerNotFound
	}
	player := *f.player
	return &player, nil
}

func (f *fakeRepository) GetPlayerByIDForUpdate(ctx context.Context, id string) (*Player, error) {
	return f.GetPlayerByID(ctx, id)
}

func (f *fakeRepository) UpdatePlayerByID(_ context.Context, id string, params UpdatePlayerServiceParams) (*Player, error) {
	if f.player == nil {
		return nil, ErrPlayerNotFound
	}
	f.updated = &params
	return &Player{ID: id}, nil
}

func (f *fakeRepository) CreateSkillLevelHistory(_ context.Context, params CreateSkillLevelHistoryParams) error {
	f.histories = append(f.histories, params)
	return nil
}

func (f *fakeRepository) ListPlayers(_ context.Context, params ListPlayersServiceParams) ([]Player, error) {
	f.listed = &params
	return f.players, nil
}

func (f *fakeRepository) CountPlayers(context.Context, ListPlayersServiceParams) (int64, error) {
	f.countCalls++
	return int64(len(f.players)), nil
}

func (f *fakeRepository) ListActiveTeamsByPlayerIDs(_ context.Context, playerIDs []string) ([]PlayerTeam, error) {
	f.teamLookupIDs = playerIDs
	return f.activeTeams, nil
}

func (f *fakeRepository) GetPlayerSeasonStats(context.Context, string) (*PlayerSeasonStats, error) {
	return &f.stats, nil
}

func (f *fakeRepository) SoftDeletePlayerByID(_ context.Context, _, changedBy string) error {
	f.softDeletedBy = changedBy
	return f.softDeleteErr
}

func (f *fakeRepository) ListPlayerPastTeams(context.Context, string, model.CursorParams) ([]PlayerPastTeam, error) {
	f.pastTeamCalls++
	return []PlayerPastTeam{}, nil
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

func TestCreatePlayer(t *testing.T) {
	t.Run("trims the name and defaults the status to ACTIVE", func(t *testing.T) {
		repo := &fakeRepository{}
		service, _ := newTestService(repo)

		player, err := service.CreatePlayer(context.Background(), CreatePlayerServiceParams{FullName: "  Khoa Nguyen ", SkillLevel: 5})
		if err != nil {
			t.Fatal(err)
		}
		if repo.created.FullName != "Khoa Nguyen" || repo.created.Status != PlayerStatusActive {
			t.Errorf("created = %+v, want trimmed name and ACTIVE", *repo.created)
		}
		if player.ActiveTeams == nil {
			t.Error("a new player's ActiveTeams is nil; it must encode as []")
		}
	})

	tests := []struct {
		name   string
		params CreatePlayerServiceParams
		want   string
	}{
		{"skill level below 2", CreatePlayerServiceParams{FullName: "Khoa", SkillLevel: 1}, "skill_level"},
		{"skill level missing", CreatePlayerServiceParams{FullName: "Khoa"}, "skill_level"},
		{"skill level above 7", CreatePlayerServiceParams{FullName: "Khoa", SkillLevel: 8}, "skill_level"},
		{"name of one rune", CreatePlayerServiceParams{FullName: " K ", SkillLevel: 3}, "full_name"},
		{"name too long", CreatePlayerServiceParams{FullName: strings.Repeat("ă", 81), SkillLevel: 3}, "full_name"},
		{"unknown status", CreatePlayerServiceParams{FullName: "Khoa", SkillLevel: 3, Status: "active"}, "status"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			service, _ := newTestService(repo)

			_, err := service.CreatePlayer(context.Background(), tt.params)
			wantAPIError(t, err, handler.CodeValidationFailed, tt.want)
			if repo.created != nil {
				t.Error("an invalid player reached the repository")
			}
		})
	}
}

func TestUpdatePlayerByIDSkillLevelHistory(t *testing.T) {
	t.Run("a new level writes one history row with the reason and the caller", func(t *testing.T) {
		repo := &fakeRepository{player: &Player{ID: testPlayerID, SkillLevel: 4}}
		service, transactor := newTestService(repo)

		_, err := service.UpdatePlayerByID(context.Background(), testPlayerID, UpdatePlayerServiceParams{
			SkillLevel: common.Pointer[int16](5), SkillLevelReason: common.Pointer("  won the playoffs "), ChangedBy: testUserID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if transactor.calls != 1 {
			t.Errorf("transactions = %d, want 1", transactor.calls)
		}
		want := CreateSkillLevelHistoryParams{PlayerID: testPlayerID, OldSkillLevel: 4, NewSkillLevel: 5, ChangedBy: testUserID}
		if len(repo.histories) != 1 {
			t.Fatalf("histories = %d, want 1", len(repo.histories))
		}
		got := repo.histories[0]
		if got.PlayerID != want.PlayerID || got.OldSkillLevel != 4 || got.NewSkillLevel != 5 || got.ChangedBy != testUserID {
			t.Errorf("history = %+v, want %+v", got, want)
		}
		if got.Reason == nil || *got.Reason != "won the playoffs" {
			t.Errorf("reason = %v, want trimmed %q", got.Reason, "won the playoffs")
		}
	})

	t.Run("the same level writes no history", func(t *testing.T) {
		repo := &fakeRepository{player: &Player{ID: testPlayerID, SkillLevel: 4}}
		service, _ := newTestService(repo)

		if _, err := service.UpdatePlayerByID(context.Background(), testPlayerID, UpdatePlayerServiceParams{SkillLevel: common.Pointer[int16](4)}); err != nil {
			t.Fatal(err)
		}
		if len(repo.histories) != 0 {
			t.Errorf("histories = %d, want 0", len(repo.histories))
		}
	})

	t.Run("a blank reason is stored as NULL", func(t *testing.T) {
		repo := &fakeRepository{player: &Player{ID: testPlayerID, SkillLevel: 4}}
		service, _ := newTestService(repo)

		if _, err := service.UpdatePlayerByID(context.Background(), testPlayerID, UpdatePlayerServiceParams{
			SkillLevel: common.Pointer[int16](6), SkillLevelReason: common.Pointer("   "),
		}); err != nil {
			t.Fatal(err)
		}
		if repo.histories[0].Reason != nil {
			t.Errorf("reason = %q, want nil", *repo.histories[0].Reason)
		}
	})

	t.Run("no skill level opens no transaction", func(t *testing.T) {
		repo := &fakeRepository{player: &Player{ID: testPlayerID}}
		service, transactor := newTestService(repo)

		if _, err := service.UpdatePlayerByID(context.Background(), testPlayerID, UpdatePlayerServiceParams{IsPaid: common.Pointer(true)}); err != nil {
			t.Fatal(err)
		}
		if transactor.calls != 0 || len(repo.histories) != 0 {
			t.Errorf("transactions = %d, histories = %d, want 0 and 0", transactor.calls, len(repo.histories))
		}
	})

	t.Run("a missing player is a 404", func(t *testing.T) {
		service, _ := newTestService(&fakeRepository{})

		_, err := service.UpdatePlayerByID(context.Background(), testPlayerID, UpdatePlayerServiceParams{SkillLevel: common.Pointer[int16](5)})
		wantAPIError(t, err, handler.CodeNotFound, "player not found")
	})
}

func TestUpdatePlayerByIDValidation(t *testing.T) {
	tests := []struct {
		name   string
		params UpdatePlayerServiceParams
		want   string
	}{
		{"no field", UpdatePlayerServiceParams{}, "supply at least one"},
		{"a reason alone", UpdatePlayerServiceParams{SkillLevelReason: common.Pointer("why"), IsPaid: common.Pointer(true)}, "skill_level_reason needs skill_level"},
		{"a reason too long", UpdatePlayerServiceParams{SkillLevel: common.Pointer[int16](5), SkillLevelReason: common.Pointer(strings.Repeat("x", 201))}, "skill_level_reason"},
		{"an unknown status", UpdatePlayerServiceParams{Status: common.Pointer("PAUSED")}, "status"},
		{"a skill level of 9", UpdatePlayerServiceParams{SkillLevel: common.Pointer[int16](9)}, "skill_level"},
		{"a blank name", UpdatePlayerServiceParams{FullName: common.Pointer("  ")}, "full_name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{player: &Player{ID: testPlayerID}}
			service, _ := newTestService(repo)

			_, err := service.UpdatePlayerByID(context.Background(), testPlayerID, tt.params)
			wantAPIError(t, err, handler.CodeValidationFailed, tt.want)
			if repo.updated != nil {
				t.Error("an invalid update reached the repository")
			}
		})
	}
}

func TestListPlayersAttachesActiveTeams(t *testing.T) {
	repo := &fakeRepository{
		players: []Player{{ID: testPlayerID}, {ID: testOtherPlayerID}},
		activeTeams: []PlayerTeam{
			{PlayerID: testPlayerID, TeamCode: "41501", IsCaptain: true},
			{PlayerID: testPlayerID, TeamCode: "41503"},
		},
	}
	service, _ := newTestService(repo)

	page, err := service.ListPlayers(context.Background(), ListPlayersServiceParams{Sort: model.SortParams{Field: PlayerSortByFullName}})
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.teamLookupIDs) != 2 {
		t.Errorf("team lookup ids = %v, want both players in one query", repo.teamLookupIDs)
	}
	if got := len(page.Items[0].ActiveTeams); got != 2 {
		t.Errorf("first player's teams = %d, want 2", got)
	}
	if page.Items[1].ActiveTeams == nil || len(page.Items[1].ActiveTeams) != 0 {
		t.Errorf("free agent's teams = %#v, want an empty, non-nil slice", page.Items[1].ActiveTeams)
	}
	if page.Total == nil || *page.Total != 2 || repo.countCalls != 1 {
		t.Errorf("total = %v after %d counts, want 2 after 1", page.Total, repo.countCalls)
	}
}

func TestListPlayersValidation(t *testing.T) {
	tests := []struct {
		name   string
		params ListPlayersServiceParams
		want   string
	}{
		{"free_on 8", ListPlayersServiceParams{FreeOn: 8}, "free_on"},
		{"free_on -1", ListPlayersServiceParams{FreeOn: -1}, "free_on"},
		{"skill_level 1", ListPlayersServiceParams{SkillLevel: 1}, "skill_level"},
		{"status in lower case", ListPlayersServiceParams{Status: "active"}, "status"},
		{"team_id not a uuid", ListPlayersServiceParams{TeamID: "41501"}, "team_id"},
		{"q too long", ListPlayersServiceParams{Query: strings.Repeat("q", 101)}, "q must be"},
		{"cursor from another sort", ListPlayersServiceParams{
			Sort: model.SortParams{Field: PlayerSortBySkillLevel},
			Page: model.CursorParams{Cursor: model.EncodeCursor(model.Cursor{Sort: "full_name", LastValue: "A", LastID: testPlayerID})},
		}, "different sort"},
		{"skill level cursor that is not a number", ListPlayersServiceParams{
			Sort: model.SortParams{Field: PlayerSortBySkillLevel},
			Page: model.CursorParams{Cursor: model.EncodeCursor(model.Cursor{Sort: "skill_level", LastValue: "high", LastID: testPlayerID})},
		}, "cursor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			service, _ := newTestService(repo)

			_, err := service.ListPlayers(context.Background(), tt.params)
			wantAPIError(t, err, handler.CodeValidationFailed, tt.want)
			if repo.listed != nil {
				t.Error("an invalid list reached the repository")
			}
		})
	}
}

func TestDeletePlayerByID(t *testing.T) {
	t.Run("passes the caller through for the REMOVED events", func(t *testing.T) {
		repo := &fakeRepository{}
		service, _ := newTestService(repo)

		if err := service.DeletePlayerByID(context.Background(), testPlayerID, testUserID); err != nil {
			t.Fatal(err)
		}
		if repo.softDeletedBy != testUserID {
			t.Errorf("changed_by = %q, want %q", repo.softDeletedBy, testUserID)
		}
	})

	t.Run("a missing player is a 404", func(t *testing.T) {
		service, _ := newTestService(&fakeRepository{softDeleteErr: ErrPlayerNotFound})

		wantAPIError(t, service.DeletePlayerByID(context.Background(), testPlayerID, testUserID), handler.CodeNotFound, "player not found")
	})
}

func TestGetPlayerByIDReturnsTeamsAndStats(t *testing.T) {
	repo := &fakeRepository{
		player:      &Player{ID: testPlayerID},
		activeTeams: []PlayerTeam{{PlayerID: testPlayerID, TeamID: testTeamID}},
		stats:       PlayerSeasonStats{MatchesPlayed: 21, MatchesWon: 13, TotalPoints: 52},
	}
	service, _ := newTestService(repo)

	profile, err := service.GetPlayerByID(context.Background(), testPlayerID)
	if err != nil {
		t.Fatal(err)
	}
	if len(profile.Player.ActiveTeams) != 1 || profile.Stats.MatchesPlayed != 21 {
		t.Errorf("profile = %+v, want one team and 21 matches", *profile)
	}
}

func TestListPlayerPastTeamsOfMissingPlayerIs404(t *testing.T) {
	repo := &fakeRepository{}
	service, _ := newTestService(repo)

	_, err := service.ListPlayerPastTeams(context.Background(), testPlayerID, model.CursorParams{})
	wantAPIError(t, err, handler.CodeNotFound, "player not found")
	if repo.pastTeamCalls != 0 {
		t.Error("listed the past teams of a missing player")
	}
}
