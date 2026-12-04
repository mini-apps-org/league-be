package handler

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/platform/validation"
)

type validateTestRequest struct {
	Name string   `json:"name" validate:"required,max=10"`
	IDs  []string `json:"ids,omitempty" validate:"omitempty,dive,uuid"`
}

func (req *validateTestRequest) Normalise() {
	req.Name = strings.TrimSpace(req.Name)
}

func TestDecodeAndValidateJSON(t *testing.T) {
	validator, err := validation.New()
	if err != nil {
		t.Fatalf("validation.New: %v", err)
	}

	tests := []struct {
		name        string
		body        string
		wantMessage string
		wantDetails []validation.FieldError
	}{
		{name: "valid", body: `{"name":"Cue"}`},
		{name: "max=10 passes only because Normalise trims first", body: `{"name":"   Cue Master   "}`},
		{name: "every failing field is reported; message is the first",
			body:        `{"name":"   ","ids":["nope"]}`,
			wantMessage: "name is required",
			wantDetails: []validation.FieldError{
				{Field: "name", Rule: "required", Message: "name is required"},
				{Field: "ids[0]", Rule: "uuid", Message: "ids[0] must be a uuid"},
			}},
		{name: "a body that does not decode has no details",
			body:        `{"name":`,
			wantMessage: "request body is not valid JSON for this endpoint"},
		{name: "an unknown field has no details",
			body:        `{"nmae":"Cue"}`,
			wantMessage: "request body is not valid JSON for this endpoint"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &Handler{Validator: validator}
			request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))

			var dest validateTestRequest
			err := h.DecodeAndValidateJSON(httptest.NewRecorder(), request, &dest)

			if tt.wantMessage == "" {
				if err != nil {
					t.Fatalf("DecodeAndValidateJSON: %v", err)
				}
				return
			}
			apiErr := AsAPIError(err)
			if apiErr.Code != CodeValidationFailed {
				t.Fatalf("code = %d, want %d (%v)", apiErr.Code, CodeValidationFailed, err)
			}
			if apiErr.Message != tt.wantMessage {
				t.Errorf("message = %q, want %q", apiErr.Message, tt.wantMessage)
			}
			if !reflect.DeepEqual(apiErr.Details, tt.wantDetails) {
				t.Errorf("details = %+v\nwant      %+v", apiErr.Details, tt.wantDetails)
			}
		})
	}
}

func TestDecodeAndValidateJSONWithoutValidatorIsInternal(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"Cue"}`))
	err := (&Handler{}).DecodeAndValidateJSON(httptest.NewRecorder(), request, &validateTestRequest{})
	if code := AsAPIError(err).Code; code != CodeInternal {
		t.Errorf("code = %d, want %d", code, CodeInternal)
	}
}

// The error body is the frontend's contract: details only when there are some.
func TestReturnWithErrorBody(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"no details for other codes",
			Error(CodeNotFound, nil),
			`{"error":{"code":404001,"message":"That item no longer exists."}}`},
		{"no details for a validation error without a field",
			ErrorWithMessage(CodeValidationFailed, "supply at least one field", nil),
			`{"error":{"code":400001,"message":"supply at least one field"}}`},
		{"a field rule from a service",
			FieldValidationError("ends_on", "after_starts_on", "ends_on must be on or after starts_on"),
			`{"error":{"code":400001,"message":"ends_on must be on or after starts_on","details":[{"field":"ends_on","rule":"after_starts_on","message":"ends_on must be on or after starts_on"}]}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			(&Handler{}).ReturnWithError(recorder, httptest.NewRequest(http.MethodPost, "/", nil), tt.err)

			if got := recorder.Body.String(); got != tt.want+"\n" {
				t.Errorf("body = %s\nwant   %s", got, tt.want)
			}
		})
	}
}
