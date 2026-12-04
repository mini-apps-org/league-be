package validation

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

// FieldError is one failed check on one request field. Rule is the tag that failed; the
// frontend keys its translated copy on it, so a shipped rule is never renamed.
type FieldError struct {
	Field   string `json:"field" example:"name"`
	Rule    string `json:"rule" example:"max"`
	Message string `json:"message" example:"name must be at most 100 characters"`
}

// Normaliser is implemented by a request that trims or re-cases its fields. It runs before
// validation, because tags check a value and never change it.
type Normaliser interface {
	Normalise()
}

// Rule is a custom tag with its check and its message, such as teams' team_code.
type Rule struct {
	Tag     string
	Check   validator.Func
	Message func(field string) string
}

type Validator struct {
	validate *validator.Validate
	messages map[string]messageFunc
}

// New builds the one Validator the router hands to every handler. Rules are registered
// here and nowhere else: validator is not safe to register against while requests run.
func New(rules ...Rule) (*Validator, error) {
	validate := validator.New(validator.WithRequiredStructEnabled())
	validate.RegisterTagNameFunc(jsonFieldName)

	v := &Validator{validate: validate, messages: builtInMessages()}
	for _, rule := range append(platformRules(), rules...) {
		if err := v.registerRule(rule); err != nil {
			return nil, err
		}
	}
	return v, nil
}

func (v *Validator) registerRule(rule Rule) error {
	if rule.Tag == "" || rule.Check == nil || rule.Message == nil {
		return fmt.Errorf("validation: rule %q needs a tag, a check and a message", rule.Tag)
	}
	if _, taken := v.messages[rule.Tag]; taken {
		return fmt.Errorf("validation: rule %q is already registered", rule.Tag)
	}
	if err := v.validate.RegisterValidation(rule.Tag, rule.Check); err != nil {
		return fmt.Errorf("validation: register %q: %w", rule.Tag, err)
	}
	v.messages[rule.Tag] = func(field, _ string, _ reflect.Kind) string { return rule.Message(field) }
	return nil
}

// ValidateStruct returns one FieldError per failing field, in field order. The error is
// for a value that is not a struct, which is a programming mistake, not a bad request.
func (v *Validator) ValidateStruct(request any) ([]FieldError, error) {
	err := v.validate.Struct(request)
	if err == nil {
		return nil, nil
	}

	var validationErrors validator.ValidationErrors
	if !errors.As(err, &validationErrors) {
		return nil, fmt.Errorf("validation: validate struct: %w", err)
	}

	fieldErrors := make([]FieldError, 0, len(validationErrors))
	for _, validationError := range validationErrors {
		field := fieldPath(validationError.Namespace())
		fieldErrors = append(fieldErrors, FieldError{
			Field:   field,
			Rule:    validationError.Tag(),
			Message: v.message(validationError.Tag(), field, validationError.Param(), validationError.Kind()),
		})
	}
	return fieldErrors, nil
}

func (v *Validator) message(tag, field, param string, kind reflect.Kind) string {
	if message, ok := v.messages[tag]; ok {
		return message(field, param, kind)
	}
	return field + " is invalid"
}

// jsonFieldName reports a field by the key the client sent rather than its Go name.
func jsonFieldName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	if name == "" || name == "-" {
		return field.Name
	}
	return name
}

// fieldPath drops the root struct's name: "CreateTeamRequest.ids[3]" becomes "ids[3]".
func fieldPath(namespace string) string {
	if _, path, found := strings.Cut(namespace, "."); found {
		return path
	}
	return namespace
}
