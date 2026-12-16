package common

// Pointer returns a pointer to a copy of value, for setting an optional field from a
// constant or a literal.
func Pointer[T any](value T) *T {
	return &value
}

// OptionalInt widens a nullable SMALLINT for a response: nil stays nil, so the JSON field
// is null rather than 0.
func OptionalInt(value *int16) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}
