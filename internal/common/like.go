package common

import "strings"

var likeMetacharacters = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscapeLike makes a search term literal inside a LIKE pattern, so a search for "100%"
// does not match everything.
func EscapeLike(value string) string {
	return likeMetacharacters.Replace(value)
}
