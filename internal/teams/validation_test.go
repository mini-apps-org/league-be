package teams

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/platform/validation"
)

func newTestValidator(t *testing.T) *validation.Validator {
	t.Helper()
	validator, err := validation.New(ValidationRules()...)
	if err != nil {
		t.Fatalf("validation.New: %v", err)
	}
	return validator
}

// validateRequest runs a request the way DecodeAndValidateJSON does: Normalise, then tags.
func validateRequest(t *testing.T, request any) []validation.FieldError {
	t.Helper()
	if normaliser, ok := request.(validation.Normaliser); ok {
		normaliser.Normalise()
	}
	fieldErrors, err := newTestValidator(t).ValidateStruct(request)
	if err != nil {
		t.Fatalf("ValidateStruct: %v", err)
	}
	return fieldErrors
}

func ptr[T any](value T) *T { return &value }

func validCreateTeamRequest() CreateTeamRequest {
	return CreateTeamRequest{DivisionID: testDivisionID, TeamCode: "41503", Name: "Cue Masters"}
}

func TestCreateTeamRequestValidation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*CreateTeamRequest)
		want   []validation.FieldError
	}{
		{"valid", func(*CreateTeamRequest) {}, nil},
		{"venue_id is optional", func(r *CreateTeamRequest) { r.VenueID = nil }, nil},
		{"venue_id when sent", func(r *CreateTeamRequest) { r.VenueID = ptr(testPlayerID) }, nil},
		{"team_code is trimmed and upper-cased before the check",
			func(r *CreateTeamRequest) { r.TeamCode = " 41a0b " }, nil},
		{"100 characters of Vietnamese fit",
			func(r *CreateTeamRequest) { r.Name = strings.Repeat("Đ", 100) }, nil},

		{"division_id missing",
			func(r *CreateTeamRequest) { r.DivisionID = "" },
			[]validation.FieldError{{Field: "division_id", Rule: "required", Message: "division_id is required"}}},
		{"division_id not a uuid",
			func(r *CreateTeamRequest) { r.DivisionID = "abc" },
			[]validation.FieldError{{Field: "division_id", Rule: "uuid", Message: "division_id must be a uuid"}}},
		{"team_code too short",
			func(r *CreateTeamRequest) { r.TeamCode = "4150" },
			[]validation.FieldError{{Field: "team_code", Rule: ruleTeamCode, Message: "team_code" + teamCodeMessage}}},
		{"team_code too long",
			func(r *CreateTeamRequest) { r.TeamCode = "415034" },
			[]validation.FieldError{{Field: "team_code", Rule: ruleTeamCode, Message: "team_code" + teamCodeMessage}}},
		{"team_code with a symbol",
			func(r *CreateTeamRequest) { r.TeamCode = "41-50" },
			[]validation.FieldError{{Field: "team_code", Rule: ruleTeamCode, Message: "team_code" + teamCodeMessage}}},
		{"name blank is empty once trimmed",
			func(r *CreateTeamRequest) { r.Name = "   " },
			[]validation.FieldError{{Field: "name", Rule: "required", Message: "name is required"}}},
		{"name too long",
			func(r *CreateTeamRequest) { r.Name = strings.Repeat("x", 101) },
			[]validation.FieldError{{Field: "name", Rule: "max", Message: "name must be at most 100 characters"}}},
		{"venue_id not a uuid",
			func(r *CreateTeamRequest) { r.VenueID = ptr("abc") },
			[]validation.FieldError{{Field: "venue_id", Rule: "uuid", Message: "venue_id must be a uuid"}}},
		{"every failing field is reported",
			func(r *CreateTeamRequest) { r.DivisionID = ""; r.TeamCode = ""; r.Name = "" },
			[]validation.FieldError{
				{Field: "division_id", Rule: "required", Message: "division_id is required"},
				{Field: "team_code", Rule: "required", Message: "team_code is required"},
				{Field: "name", Rule: "required", Message: "name is required"},
			}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := validCreateTeamRequest()
			tt.mutate(&request)

			if got := validateRequest(t, &request); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestCreateTeamRequestNormalise(t *testing.T) {
	request := CreateTeamRequest{TeamCode: " 41a0b ", Name: "  Cue Masters  "}
	request.Normalise()
	if request.TeamCode != "41A0B" || request.Name != "Cue Masters" {
		t.Errorf("got team_code %q, name %q; want \"41A0B\", \"Cue Masters\"", request.TeamCode, request.Name)
	}
}

// On a PATCH a nil field was not sent and is skipped; a field sent empty is checked.
func TestUpdateTeamRequestValidation(t *testing.T) {
	tests := []struct {
		name    string
		request UpdateTeamRequest
		want    []validation.FieldError
	}{
		{"nothing sent passes; the service asks for one field", UpdateTeamRequest{}, nil},
		{"every field valid", UpdateTeamRequest{
			TeamCode: ptr("41a0b"), Name: ptr("Cue"), CaptainPlayerID: ptr(testCaptainID), VenueID: ptr(testPlayerID),
		}, nil},
		{"name sent blank is empty once trimmed",
			UpdateTeamRequest{Name: ptr("  ")},
			[]validation.FieldError{{Field: "name", Rule: "min", Message: "name must be at least 1 character"}}},
		{"team_code sent empty",
			UpdateTeamRequest{TeamCode: ptr("")},
			[]validation.FieldError{{Field: "team_code", Rule: ruleTeamCode, Message: "team_code" + teamCodeMessage}}},
		{"captain_player_id not a uuid",
			UpdateTeamRequest{CaptainPlayerID: ptr("abc")},
			[]validation.FieldError{{Field: "captain_player_id", Rule: "uuid", Message: "captain_player_id must be a uuid"}}},
		{"venue_id not a uuid",
			UpdateTeamRequest{VenueID: ptr("abc")},
			[]validation.FieldError{{Field: "venue_id", Rule: "uuid", Message: "venue_id must be a uuid"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validateRequest(t, &tt.request); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestBulkDeleteTeamsRequestValidation(t *testing.T) {
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		}
		return out
	}

	tests := []struct {
		name string
		ids  []string
		want []validation.FieldError
	}{
		{"one", ids(1), nil},
		{"at the limit", ids(100), nil},
		{"upper case and braces are uuids", []string{strings.ToUpper(testTeamID), "{" + testOtherTeam + "}"}, nil},
		{"missing",
			nil,
			[]validation.FieldError{{Field: "ids", Rule: "required", Message: "ids is required"}}},
		{"empty",
			[]string{},
			[]validation.FieldError{{Field: "ids", Rule: "min", Message: "ids must hold at least 1 item"}}},
		{"over the limit, repeats included",
			append(ids(100), ids(1)...),
			[]validation.FieldError{{Field: "ids", Rule: "max", Message: "ids must hold at most 100 items"}}},
		{"one not a uuid names its index",
			[]string{testTeamID, "abc"},
			[]validation.FieldError{{Field: "ids[1]", Rule: "uuid", Message: "ids[1] must be a uuid"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validateRequest(t, &BulkDeleteTeamsRequest{IDs: tt.ids}); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// The delete statements return canonical ids, so an upper-case or braced id must reach the
// service canonical, or it would be deleted and still reported as not found.
func TestBulkDeleteTeamsRequestNormalise(t *testing.T) {
	request := BulkDeleteTeamsRequest{IDs: []string{strings.ToUpper(testTeamID), "{" + testOtherTeam + "}", "abc"}}
	request.Normalise()
	if want := []string{testTeamID, testOtherTeam, "abc"}; !reflect.DeepEqual(request.IDs, want) {
		t.Errorf("ids = %v, want %v", request.IDs, want)
	}
}
