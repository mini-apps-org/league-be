package matches

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

const (
	testTeamMatchID = "11111111-1111-4111-8111-111111111111"
	testUserID      = "user-1"
)

var testLogger = slog.New(slog.DiscardHandler)

// fakeRepository answers from fields and records, in order, the calls that reach it.
type fakeRepository struct {
	Repository
	teamMatch  *TeamMatch // what Get… returns; nil means not found
	isOnRoster bool
	updateErr  error
	calls      []string
	updated    *UpdateTeamMatchFirstPutUpServiceParams
}

func (f *fakeRepository) GetTeamMatchByID(context.Context, string) (*TeamMatch, error) {
	f.calls = append(f.calls, "GetTeamMatchByID")
	if f.teamMatch == nil {
		return nil, ErrTeamMatchNotFound
	}
	teamMatch := *f.teamMatch
	return &teamMatch, nil
}

func (f *fakeRepository) HasRosterUserByTeamMatchID(context.Context, string, string) (bool, error) {
	f.calls = append(f.calls, "HasRosterUserByTeamMatchID")
	return f.isOnRoster, nil
}

func (f *fakeRepository) UpdateTeamMatchFirstPutUp(_ context.Context, _ string, params UpdateTeamMatchFirstPutUpServiceParams) error {
	f.calls = append(f.calls, "UpdateTeamMatchFirstPutUp")
	if f.updateErr != nil {
		return f.updateErr
	}
	f.updated = &params
	side := params.FirstPutUpSide
	now := time.Now()
	f.teamMatch.FirstPutUpSide = &side
	f.teamMatch.FirstPutUpSetBy = &params.FirstPutUpSetBy
	f.teamMatch.FirstPutUpSetAt = &now
	f.teamMatch.Status = TeamMatchStatusInProgress
	return nil
}

type grantedPermissions []string

func (p grantedPermissions) GetPermissionCodesByUserID(context.Context, string) ([]string, error) {
	return p, nil
}

func scheduledTeamMatch() *TeamMatch {
	return &TeamMatch{ID: testTeamMatchID, Status: TeamMatchStatusScheduled}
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

func TestPutUpOrder(t *testing.T) {
	home, away := MatchSideHome, MatchSideAway
	tests := []struct {
		name  string
		first *MatchSide
		want  []MatchSide
	}{
		{"not flipped yet", nil, nil},
		{"home first", &home, []MatchSide{home, away, home, away, home}},
		{"away first", &away, []MatchSide{away, home, away, home, away}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TeamMatch{FirstPutUpSide: tt.first}.PutUpOrder()
			if !slices.Equal(got, tt.want) {
				t.Fatalf("PutUpOrder() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUpdateTeamMatchFirstPutUp(t *testing.T) {
	t.Run("a roster player saves it and gets the order back", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true}
		svc := NewService(repo, grantedPermissions{"match.update"}, testLogger)

		teamMatch, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, MatchSideAway)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if repo.updated == nil || repo.updated.FirstPutUpSide != MatchSideAway || repo.updated.FirstPutUpSetBy != testUserID {
			t.Fatalf("updated = %+v, want AWAY set by %s", repo.updated, testUserID)
		}
		if teamMatch.Status != TeamMatchStatusInProgress {
			t.Fatalf("status = %s, want IN_PROGRESS", teamMatch.Status)
		}
		want := []MatchSide{MatchSideAway, MatchSideHome, MatchSideAway, MatchSideHome, MatchSideAway}
		if got := teamMatch.PutUpOrder(); !slices.Equal(got, want) {
			t.Fatalf("PutUpOrder() = %v, want %v", got, want)
		}
	})

	t.Run("an admin needs no roster", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch()}
		svc := NewService(repo, grantedPermissions{"match.update", "match.delete"}, testLogger)

		if _, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, MatchSideHome); err != nil {
			t.Fatalf("err = %v", err)
		}
		if slices.Contains(repo.calls, "HasRosterUserByTeamMatchID") {
			t.Fatalf("calls = %v, want no roster check for an admin", repo.calls)
		}
	})

	tests := []struct {
		name      string
		repo      *fakeRepository
		side      MatchSide
		code      handler.ErrorCode
		want      string
		wantCalls []string
	}{
		{
			name:      "side must be HOME or AWAY",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true},
			side:      "home",
			code:      handler.CodeValidationFailed,
			want:      "first_put_up_side must be one of HOME, AWAY",
			wantCalls: nil,
		},
		{
			name:      "missing team match",
			repo:      &fakeRepository{isOnRoster: true},
			side:      MatchSideHome,
			code:      handler.CodeNotFound,
			want:      "team match not found",
			wantCalls: []string{"GetTeamMatchByID"},
		},
		{
			name:      "not on either roster",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch()},
			side:      MatchSideHome,
			code:      handler.CodePermissionDenied,
			want:      "only a player of either team",
			wantCalls: []string{"GetTeamMatchByID", "HasRosterUserByTeamMatchID"},
		},
		{
			name:      "second save loses",
			repo:      &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true, updateErr: ErrFirstPutUpAlreadySet},
			side:      MatchSideHome,
			code:      handler.CodeConflict,
			want:      "already saved",
			wantCalls: []string{"GetTeamMatchByID", "HasRosterUserByTeamMatchID", "UpdateTeamMatchFirstPutUp"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(tt.repo, grantedPermissions{"match.update"}, testLogger)

			_, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, tt.side)
			wantAPIError(t, err, tt.code, tt.want)
			if !slices.Equal(tt.repo.calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", tt.repo.calls, tt.wantCalls)
			}
		})
	}
}
