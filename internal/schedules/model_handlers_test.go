package schedules

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/platform/handler"
)

func TestRequestBodiesAreValidated(t *testing.T) {
	const id = "5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44"
	tests := []struct {
		name        string
		dest        any
		body        string
		wantMessage string
	}{
		{"first draft has no version", &GenerateScheduleRequest{}, `{"version":null,"first_play_date":"2027-01-12","night_count":16}`, ""},
		{"too many nights", &GenerateScheduleRequest{}, `{"first_play_date":"2027-01-12","night_count":61}`, "night_count must be at most 60"},
		{"publish needs a version", &PublishScheduleRequest{}, `{}`, "version is required"},

		{"an empty list clears the no-play dates", &ReplaceSessionNoPlayDatesRequest{}, `{"dates":[]}`, ""},
		{"a missing list does not clear them", &ReplaceSessionNoPlayDatesRequest{}, `{}`, "dates is required"},
		{"closing a night needs a reason", &ReplaceDivisionNoPlayDatesRequest{}, `{"dates":[{"play_date":"2027-02-09"}]}`, "dates[0].reason is required"},
		{"playing on a closed night needs none", &ReplaceDivisionNoPlayDatesRequest{}, `{"dates":[{"play_date":"2027-02-09","is_play_allowed":true}]}`, ""},

		{"a bye has no away team", &CreateMatchRequest{}, `{"version":1,"week_no":5,"home_team_id":"` + id + `","away_team_id":null}`, ""},
		{"a new match needs a week", &CreateMatchRequest{}, `{"version":1,"home_team_id":"` + id + `"}`, "week_no must be at least 1"},
		{"an update sends only what changes", &UpdateMatchRequest{}, `{"version":1,"start_time":"19:30"}`, ""},
		{"an update checks the ids it is sent", &UpdateMatchRequest{}, `{"version":1,"venue_id":"x"}`, "venue_id must be a uuid"},

		{"a preview needs a change", &PreviewSeasonChangeRequest{}, `{"version":1}`, "change is required"},
		{"unknown kind", &PreviewSeasonChangeRequest{}, `{"version":1,"change":{"kind":"SWAP"}}`, "change.kind must be one of REBUILD, TEAM_LEAVE, TEAM_JOIN, TEAM_VENUE"},
		{"rebuild", &PreviewSeasonChangeRequest{}, `{"version":1,"change":{"kind":"REBUILD","night_count":16}}`, ""},
		{"rebuild needs night_count", &PreviewSeasonChangeRequest{}, `{"version":1,"change":{"kind":"REBUILD"}}`, "change.night_count is required"},
		{"team leave", &PreviewSeasonChangeRequest{}, `{"version":1,"change":{"kind":"TEAM_LEAVE","team_id":"` + id + `","mode":"BYES"}}`, ""},
		{"team leave needs a team", &PreviewSeasonChangeRequest{}, `{"version":1,"change":{"kind":"TEAM_LEAVE","mode":"BYES"}}`, "change.team_id is required"},
		{"team venue", &PreviewSeasonChangeRequest{}, `{"version":1,"change":{"kind":"TEAM_VENUE","team_id":"` + id + `","venue_id":"` + id + `"}}`, ""},
		{"team venue needs a venue", &PreviewSeasonChangeRequest{}, `{"version":1,"change":{"kind":"TEAM_VENUE","team_id":"` + id + `"}}`, "change.venue_id is required"},
		{"applying needs the preview's hash", &ApplySeasonChangeRequest{}, `{"version":1,"change":{"kind":"REBUILD","night_count":16}}`, "preview_hash is required"},
	}

	h := handler.New(nil, slog.New(slog.DiscardHandler))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			err := h.DecodeJSON(httptest.NewRecorder(), r, tt.dest)
			if tt.wantMessage == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			var apiErr *handler.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("err = %v, want *APIError", err)
			}
			if apiErr.Code != handler.CodeValidationFailed || apiErr.Message != tt.wantMessage {
				t.Errorf("got %d %q, want %d %q", apiErr.Code, apiErr.Message, handler.CodeValidationFailed, tt.wantMessage)
			}
		})
	}
}
