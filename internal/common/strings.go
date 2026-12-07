package common

import "strings"

// JoinStrings is strings.Join for any string type, such as a typed enum, which strings.Join
// can't take without first copying it into a []string.
func JoinStrings[T ~string](values []T, separator string) string {
	texts := make([]string, len(values))
	for i, value := range values {
		texts[i] = string(value)
	}
	return strings.Join(texts, separator)
}
