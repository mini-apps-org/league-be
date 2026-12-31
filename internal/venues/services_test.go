package venues

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

type fakeRepository struct {
	Repository
	updated *UpdateVenueServiceParams
	err     error
}

func (f *fakeRepository) UpdateVenueByID(_ context.Context, id string, params UpdateVenueServiceParams) (*Venue, error) {
	f.updated = &params
	return &Venue{ID: id, MatchesPerNight: params.MatchesPerNight.Value}, f.err
}

func TestUpdateVenueByID(t *testing.T) {
	tests := []struct {
		name, body string
		repoErr    error
		want       handler.ErrorCode // 0: saved
	}{
		{"a limit", `{"matches_per_night": 4}`, nil, 0},
		{"no limit", `{"matches_per_night": null}`, nil, 0},
		{"nothing sent", `{}`, nil, handler.CodeValidationFailed},
		{"zero", `{"matches_per_night": 0}`, nil, handler.CodeValidationFailed},
		{"no such venue", `{"matches_per_night": 4}`, ErrVenueNotFound, handler.CodeNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var request UpdateVenueRequest
			if err := json.Unmarshal([]byte(tt.body), &request); err != nil {
				t.Fatal(err)
			}
			repo := &fakeRepository{err: tt.repoErr}
			_, err := NewService(repo, slog.New(slog.DiscardHandler)).UpdateVenueByID(t.Context(), "id", UpdateVenueServiceParams(request))
			if tt.want == 0 {
				if err != nil || repo.updated == nil {
					t.Fatalf("error = %v, updated = %v", err, repo.updated)
				}
				return
			}
			if err == nil || handler.AsAPIError(err).Code != tt.want {
				t.Fatalf("error = %v, want code %d", err, tt.want)
			}
		})
	}
}
