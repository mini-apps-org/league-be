package handler

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

// requestValidator is the one instance every Handler holds: validator.Validate caches each
// struct's parsed tags, so a request type is parsed once for the life of the process.
// Register every validation here, before the first request: registering is not safe
// while Struct runs on another goroutine.
var requestValidator = newRequestValidator()

func newRequestValidator() *validator.Validate {
	validate := validator.New(validator.WithRequiredStructEnabled())

	// Errors name the JSON field the client sent, not the Go field.
	validate.RegisterTagNameFunc(func(field reflect.StructField) string {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			return ""
		}
		return name
	})

	// The built-in uuid tag accepts only the lower-case hyphenated form; uuid.Parse is what
	// ParsePathUUID and the services accept, so a body and a path agree on what a uuid is.
	if err := validate.RegisterValidation("uuid", func(field validator.FieldLevel) bool {
		_, err := uuid.Parse(field.Field().String())
		return err == nil
	}); err != nil {
		panic(fmt.Sprintf("handler: register uuid validation: %v", err))
	}

	return validate
}

// validateRequest checks body against its `validate` tags and reports the first failing
// field, the way the services report one problem at a time.
func (h *Handler) validateRequest(body any) error {
	err := h.validate().Struct(body)
	if err == nil {
		return nil
	}

	var fieldErrors validator.ValidationErrors
	if !errors.As(err, &fieldErrors) {
		// body is not a struct pointer: our mistake, not the caller's. A bad tag panics
		// instead; TestRequestBodyValidateTagsParse catches that.
		return Error(CodeInternal, fmt.Errorf("handler: validate %T: %w", body, err))
	}

	return ErrorWithMessage(CodeValidationFailed, validationMessage(fieldErrors[0]), err)
}

func validationMessage(fieldErr validator.FieldError) string {
	field := fieldPath(fieldErr)
	param := fieldErr.Param()
	// For a size rule: "5 characters" on a string, "5 items" on a slice, "5" on a number.
	size := sizeWithUnit(fieldErr.Kind(), param)

	switch fieldErr.Tag() {
	case "required", "required_if", "required_unless", "required_with", "required_with_all",
		"required_without", "required_without_all":
		return field + " is required"
	case "excluded_if", "excluded_unless", "excluded_with", "excluded_without":
		return field + " must not be sent"

	case "len":
		return fmt.Sprintf("%s must be exactly %s", field, size)
	case "min", "gte":
		return fmt.Sprintf("%s must be at least %s", field, size)
	case "max", "lte":
		return fmt.Sprintf("%s must be at most %s", field, size)
	case "gt":
		return fmt.Sprintf("%s must be more than %s", field, size)
	case "lt":
		return fmt.Sprintf("%s must be less than %s", field, size)
	case "eq":
		return fmt.Sprintf("%s must be %s", field, param)
	case "ne":
		return fmt.Sprintf("%s must not be %s", field, param)

	case "oneof":
		return field + " must be one of " + strings.ReplaceAll(param, " ", ", ")
	case "unique":
		return field + " must not contain duplicates"
	case "datetime":
		return fmt.Sprintf("%s must be in the form %s", field, param)

	case "eqfield":
		return fmt.Sprintf("%s must equal %s", field, param)
	case "nefield":
		return fmt.Sprintf("%s must differ from %s", field, param)
	case "gtfield":
		return fmt.Sprintf("%s must be after %s", field, param)
	case "gtefield":
		return fmt.Sprintf("%s must be on or after %s", field, param)
	case "ltfield":
		return fmt.Sprintf("%s must be before %s", field, param)
	case "ltefield":
		return fmt.Sprintf("%s must be on or before %s", field, param)

	case "uuid", "uuid4":
		return field + " must be a uuid"
	case "email":
		return field + " must be an email address"
	case "url", "http_url":
		return field + " must be a URL"
	case "alpha":
		return field + " must contain only letters"
	case "alphanum":
		return field + " must contain only letters and digits"
	case "numeric", "number":
		return field + " must be a number"
	case "lowercase":
		return field + " must be lower case"
	case "uppercase":
		return field + " must be upper case"
	case "contains":
		return fmt.Sprintf("%s must contain %q", field, param)
	case "excludes":
		return fmt.Sprintf("%s must not contain %q", field, param)
	case "startswith":
		return fmt.Sprintf("%s must start with %q", field, param)
	case "endswith":
		return fmt.Sprintf("%s must end with %q", field, param)
	case "json":
		return field + " must be valid JSON"

	default:
		return field + " is invalid"
	}
}

func sizeWithUnit(kind reflect.Kind, param string) string {
	switch kind {
	case reflect.String:
		return param + " characters"
	case reflect.Slice, reflect.Array, reflect.Map:
		return param + " items"
	default:
		return param
	}
}

// fieldPath drops the struct name from the namespace: "CreateTeamRequest.division_id"
// becomes "division_id", and a nested field keeps its path, "racks[0].winner_side".
func fieldPath(fieldErr validator.FieldError) string {
	_, path, found := strings.Cut(fieldErr.Namespace(), ".")
	if !found {
		return fieldErr.Field()
	}
	return path
}
