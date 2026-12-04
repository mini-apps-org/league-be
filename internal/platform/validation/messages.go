package validation

import (
	"fmt"
	"reflect"

	"github.com/go-playground/validator/v10"

	"github.com/nguyentanvinh/league-be/internal/common"
)

type messageFunc func(field, param string, kind reflect.Kind) string

// platformRules are tags every feature may use. uuid replaces validator's own, which
// rejects the braced and urn forms that handler.ParsePathUUID and common.NormaliseUUID
// accept: one request must not pass one uuid check and fail another.
func platformRules() []Rule {
	return []Rule{
		{
			Tag:     "uuid",
			Check:   isUUID,
			Message: func(field string) string { return field + " must be a uuid" },
		},
	}
}

// builtInMessages words validator's own tags. A tag used in a request but missing here
// is served as "<field> is invalid": add its wording when a request starts using it.
func builtInMessages() map[string]messageFunc {
	return map[string]messageFunc{
		"required": func(field, _ string, _ reflect.Kind) string { return field + " is required" },
		"min":      sizeMessage("at least"),
		"max":      sizeMessage("at most"),
	}
}

// sizeMessage words min and max by kind: they count characters on a string, items on a
// list, and compare the value on a number.
func sizeMessage(bound string) messageFunc {
	return func(field, param string, kind reflect.Kind) string {
		verb, unit := "be", ""
		switch kind {
		case reflect.String:
			unit = " character"
		case reflect.Slice, reflect.Array, reflect.Map:
			verb, unit = "hold", " item"
		}
		if unit != "" && param != "1" {
			unit += "s"
		}
		return fmt.Sprintf("%s must %s %s %s%s", field, verb, bound, param, unit)
	}
}

func isUUID(fl validator.FieldLevel) bool {
	return fl.Field().Kind() == reflect.String && common.ValidateUUID(fl.Field().String()) == nil
}
