package common

import "testing"

type joinTestStatus string

// Error messages list allowed values with it; a wrong join misleads every client that
// reads "must be one of".
func TestJoinStrings(t *testing.T) {
	tests := []struct {
		name   string
		values []joinTestStatus
		want   string
	}{
		{"several", []joinTestStatus{"DRAFT", "OPEN", "IN_PLAY"}, "DRAFT, OPEN, IN_PLAY"},
		{"one", []joinTestStatus{"DRAFT"}, "DRAFT"},
		{"none", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := JoinStrings(tt.values, ", "); got != tt.want {
				t.Errorf("JoinStrings = %q, want %q", got, tt.want)
			}
		})
	}
}
