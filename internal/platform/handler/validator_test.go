package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type validatorTestRack struct {
	WinnerSide string `json:"winner_side" validate:"required,oneof=HOME AWAY"`
}

type validatorTestRequest struct {
	TeamID     string              `json:"team_id" validate:"required,uuid"`
	VenueID    *string             `json:"venue_id,omitempty" validate:"omitempty,uuid"`
	SkillLevel int16               `json:"skill_level" validate:"min=2,max=7"`
	Racks      []validatorTestRack `json:"racks" validate:"dive"`
	Code       *string             `json:"code" validate:"omitempty,len=5"`
	Tags       []string            `json:"tags" validate:"omitempty,max=2,unique"`
	MaxTeams   *int                `json:"max_teams" validate:"omitempty,gt=0"`
	Email      *string             `json:"email" validate:"omitempty,email"`
}

func TestDecodeJSONValidatesTags(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantCode    ErrorCode
		wantMessage string
	}{
		{"valid", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","skill_level":5}`, 0, ""},
		{"upper-case uuid is a uuid, as in ParsePathUUID", `{"team_id":"5E8A2C1D-3B7F-4A90-8C6E-2D1F0B9A7E44","skill_level":5}`, 0, ""},
		{"missing field names the json field", `{"skill_level":5}`, CodeValidationFailed, "team_id is required"},
		{"bad uuid", `{"team_id":"nope","skill_level":5}`, CodeValidationFailed, "team_id must be a uuid"},
		{"optional uuid checked when sent", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","venue_id":"x","skill_level":5}`, CodeValidationFailed, "venue_id must be a uuid"},
		{"range", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","skill_level":9}`, CodeValidationFailed, "skill_level must be at most 7"},
		{"nested path", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","skill_level":5,"racks":[{"winner_side":"BOTH"}]}`, CodeValidationFailed, "racks[0].winner_side must be one of HOME, AWAY"},
		{"len on a string counts characters", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","skill_level":5,"code":"AB"}`, CodeValidationFailed, "code must be exactly 5 characters"},
		{"max on a slice counts items", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","skill_level":5,"tags":["a","b","c"]}`, CodeValidationFailed, "tags must be at most 2 items"},
		{"unique", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","skill_level":5,"tags":["a","a"]}`, CodeValidationFailed, "tags must not contain duplicates"},
		{"gt on a number has no unit", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","skill_level":5,"max_teams":0}`, CodeValidationFailed, "max_teams must be more than 0"},
		{"email", `{"team_id":"5e8a2c1d-3b7f-4a90-8c6e-2d1f0b9a7e44","skill_level":5,"email":"nope"}`, CodeValidationFailed, "email must be an email address"},
		{"malformed json keeps the generic message", `{"team_id":`, CodeValidationFailed, "request body is not valid JSON for this endpoint"},
	}

	h := New(nil, slog.New(slog.DiscardHandler))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			var body validatorTestRequest

			err := h.DecodeJSON(httptest.NewRecorder(), r, &body)
			if tt.wantCode == 0 {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}

			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("err = %v, want *APIError", err)
			}
			if apiErr.Code != tt.wantCode || apiErr.Message != tt.wantMessage {
				t.Errorf("got %d %q, want %d %q", apiErr.Code, apiErr.Message, tt.wantCode, tt.wantMessage)
			}
		})
	}
}

// A Handler built without New must still decode, validate and serve an error.
func TestZeroHandlerIsUsable(t *testing.T) {
	var h Handler
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
	recorder := httptest.NewRecorder()

	var body validatorTestRequest
	err := h.DecodeJSON(recorder, r, &body)
	if err == nil {
		t.Fatal("err = nil, want team_id is required")
	}
	h.ReturnWithError(recorder, r, err)

	if recorder.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", recorder.Code)
	}
}
