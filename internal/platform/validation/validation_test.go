package validation

import (
	"reflect"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
)

type sampleRequest struct {
	Name       string   `json:"name" validate:"required,max=5"`
	DivisionID string   `json:"division_id" validate:"required,uuid"`
	Nickname   *string  `json:"nickname,omitempty" validate:"omitnil,min=2"`
	IDs        []string `json:"ids" validate:"required,max=2,dive,uuid"`
	Code       string   `json:"code" validate:"code5"`
}

const validUUID = "7b1f0a52-2c6e-4d0a-9a3e-1f0c2b9d4e11"

var code5Rule = Rule{
	Tag:     "code5",
	Check:   func(fl validator.FieldLevel) bool { return len(fl.Field().String()) == 5 },
	Message: func(field string) string { return field + " must be 5 characters" },
}

func validSample() sampleRequest {
	return sampleRequest{
		Name:       "Cue",
		DivisionID: validUUID,
		IDs:        []string{validUUID},
		Code:       "41503",
	}
}

func newTestValidator(t *testing.T) *Validator {
	t.Helper()
	v, err := New(code5Rule)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return v
}

func TestValidateStruct(t *testing.T) {
	v := newTestValidator(t)
	empty := ""

	tests := []struct {
		name   string
		mutate func(*sampleRequest)
		want   []FieldError
	}{
		{"valid", func(*sampleRequest) {}, nil},
		{"max counts runes, not bytes",
			func(r *sampleRequest) { r.Name = "Đội Một" },
			[]FieldError{{"name", "max", "name must be at most 5 characters"}}},
		{"nil pointer is skipped",
			func(r *sampleRequest) { r.Nickname = nil },
			nil},
		{"non-nil empty pointer is checked",
			func(r *sampleRequest) { r.Nickname = &empty },
			[]FieldError{{"nickname", "min", "nickname must be at least 2 characters"}}},
		{"slice size",
			func(r *sampleRequest) { r.IDs = []string{validUUID, validUUID, validUUID} },
			[]FieldError{{"ids", "max", "ids must hold at most 2 items"}}},
		{"slice element names its index",
			func(r *sampleRequest) { r.IDs = []string{validUUID, "nope"} },
			[]FieldError{{"ids[1]", "uuid", "ids[1] must be a uuid"}}},
		{"custom rule uses its message",
			func(r *sampleRequest) { r.Code = "ab" },
			[]FieldError{{"code", "code5", "code must be 5 characters"}}},
		{"every failing field is reported, in field order",
			func(r *sampleRequest) { r.Name = ""; r.DivisionID = "x"; r.IDs = nil },
			[]FieldError{
				{"name", "required", "name is required"},
				{"division_id", "uuid", "division_id must be a uuid"},
				{"ids", "required", "ids is required"},
			}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := validSample()
			tt.mutate(&request)

			got, err := v.ValidateStruct(request)
			if err != nil {
				t.Fatalf("ValidateStruct: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// uuid accepts what uuid.Parse accepts, as handler.ParsePathUUID does.
func TestUUIDAcceptsEveryFormUUIDParseDoes(t *testing.T) {
	for _, id := range []string{validUUID, strings.ToUpper(validUUID), "{" + validUUID + "}", "urn:uuid:" + validUUID} {
		request := validSample()
		request.DivisionID = id
		got, err := newTestValidator(t).ValidateStruct(request)
		if err != nil || got != nil {
			t.Errorf("%s: got %+v, %v; want valid", id, got, err)
		}
	}
}

func TestValidateStructRejectsNonStruct(t *testing.T) {
	if _, err := newTestValidator(t).ValidateStruct("not a struct"); err == nil {
		t.Fatal("want an error for a non-struct value")
	}
}

func TestNewRejectsBadRules(t *testing.T) {
	tests := []struct {
		name string
		rule Rule
	}{
		{"no message", Rule{Tag: "x", Check: code5Rule.Check}},
		{"no check", Rule{Tag: "x", Message: code5Rule.Message}},
		{"clashes with a platform rule", Rule{Tag: "uuid", Check: code5Rule.Check, Message: code5Rule.Message}},
		{"clashes with a built-in message", Rule{Tag: "max", Check: code5Rule.Check, Message: code5Rule.Message}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := New(tt.rule); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestUnknownTagGetsAGenericMessage(t *testing.T) {
	type request struct {
		Email string `json:"email" validate:"email"`
	}
	got, err := newTestValidator(t).ValidateStruct(request{Email: "nope"})
	if err != nil {
		t.Fatalf("ValidateStruct: %v", err)
	}
	if len(got) != 1 || !strings.HasSuffix(got[0].Message, "is invalid") {
		t.Errorf("got %+v, want one detail ending in \"is invalid\"", got)
	}
}
