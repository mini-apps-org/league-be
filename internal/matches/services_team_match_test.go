package matches

import (
	"context"
	"slices"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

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
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		teamMatch, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, MatchSideAway)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if repo.updated == nil || repo.updated.FirstPutUpSide != MatchSideAway || repo.updated.FirstPutUpSetBy != testUserID || repo.updated.CanStartEarly {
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
		svc := NewService(repo, grantedPermissions{"match.update", "match.delete"}, fakeTransactor{}, testLogger)

		if _, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, MatchSideHome); err != nil {
			t.Fatalf("err = %v", err)
		}
		if slices.Contains(repo.calls, "HasRosterUserByTeamMatchID") {
			t.Fatalf("calls = %v, want no roster check for an admin", repo.calls)
		}
		if !repo.updated.CanStartEarly {
			t.Fatal("an admin can't start the night early")
		}
	})

	t.Run("a player can't start it before its date", func(t *testing.T) {
		repo := &fakeRepository{teamMatch: scheduledTeamMatch(), isOnRoster: true, updateErr: ErrTeamMatchTooEarly}
		svc := NewService(repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

		_, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, MatchSideHome)
		wantAPIError(t, err, handler.CodeTeamMatchTooEarly, "before its date")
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
			svc := NewService(tt.repo, grantedPermissions{"match.update"}, fakeTransactor{}, testLogger)

			_, err := svc.UpdateTeamMatchFirstPutUp(context.Background(), testUserID, testTeamMatchID, tt.side)
			wantAPIError(t, err, tt.code, tt.want)
			if !slices.Equal(tt.repo.calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", tt.repo.calls, tt.wantCalls)
			}
		})
	}
}

func TestGetTeamMatchByIDViewerSide(t *testing.T) {
	home, away := MatchSideHome, MatchSideAway
	tests := []struct {
		name         string
		permissions  grantedPermissions
		rosterTeamID string
		want         *MatchSide
	}{
		{"a league operator on neither roster is home", operatorPermissions, "", &home},
		{"a league operator on the away roster is still home", operatorPermissions, "away-team", &home},
		{"a player on the home roster is home", grantedPermissions{"match.read"}, "home-team", &home},
		{"a player on the away roster is away", grantedPermissions{"match.read"}, "away-team", &away},
		{"someone on neither roster has no side", grantedPermissions{"match.read"}, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{teamMatch: scheduledTeamMatch(), rosterTeamID: tt.rosterTeamID}
			svc := NewService(repo, tt.permissions, fakeTransactor{}, testLogger)

			detail, err := svc.GetTeamMatchByID(context.Background(), testUserID, testTeamMatchID)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if (detail.ViewerSide == nil) != (tt.want == nil) || (tt.want != nil && *detail.ViewerSide != *tt.want) {
				t.Fatalf("ViewerSide = %v, want %v", detail.ViewerSide, tt.want)
			}
		})
	}
}
