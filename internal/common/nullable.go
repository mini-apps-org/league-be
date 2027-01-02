package common

import (
	"bytes"
	"encoding/json"
)

// Nullable is a PATCH field that can clear a nullable column: Set is false when the key is
// absent, and Value is nil when it was sent as null.
type Nullable[T any] struct {
	Set   bool
	Value *T
}

func (n *Nullable[T]) UnmarshalJSON(data []byte) error {
	n.Set = true
	if bytes.Equal(data, []byte("null")) {
		n.Value = nil
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	n.Value = &value
	return nil
}
