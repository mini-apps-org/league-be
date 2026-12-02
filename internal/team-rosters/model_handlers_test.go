package roster

import (
	"reflect"
	"testing"
	"time"
)

// Mappers copy by field name, so a one-sided rename compiles and serves a zero value.
func TestResponsesCopyEveryField(t *testing.T) {
	var (
		player       RosterPlayer
		event        RosterEvent
		confirmation RosterConfirmation
	)
	fillEveryField(t, &player)
	fillEveryField(t, &event)
	fillEveryField(t, &confirmation)

	for _, response := range []any{
		newRosterPlayerResponse(player),
		newRosterEventResponse(event),
		newRosterConfirmationResponse(confirmation),
	} {
		value := reflect.ValueOf(response)
		for i := range value.NumField() {
			if value.Field(i).IsZero() {
				t.Errorf("%s.%s was not filled: no source field of that name and type",
					value.Type().Name(), value.Type().Field(i).Name)
			}
		}
	}
}

// fillEveryField sets every field of *target to a non-zero value.
func fillEveryField(t *testing.T, target any) {
	t.Helper()
	value := reflect.ValueOf(target).Elem()
	for i := range value.NumField() {
		field := value.Field(i)
		switch field.Interface().(type) {
		case string:
			field.SetString("x")
		case *string:
			text := "x"
			field.Set(reflect.ValueOf(&text))
		case bool:
			field.SetBool(true)
		case int16, int32, int64:
			field.SetInt(1)
		case time.Time:
			field.Set(reflect.ValueOf(time.Unix(1, 0)))
		case *time.Time:
			at := time.Unix(1, 0)
			field.Set(reflect.ValueOf(&at))
		default:
			t.Fatalf("fillEveryField: add a case for %s.%s (%s)",
				value.Type().Name(), value.Type().Field(i).Name, field.Type())
		}
	}
}
