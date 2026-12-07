package common

import "testing"

// A nil turned into 0 tells a client "play_day 0" or "max_teams 0" instead of "not set".
func TestOptionalInt(t *testing.T) {
	if got := OptionalInt(nil); got != nil {
		t.Errorf("OptionalInt(nil) = %d, want nil", *got)
	}

	value := int16(12)
	got := OptionalInt(&value)
	if got == nil || *got != 12 {
		t.Fatalf("OptionalInt(12) = %v, want a pointer to 12", got)
	}
	value = 7
	if *got != 12 {
		t.Error("the result shares memory with the input; changing the input changed it")
	}
}
