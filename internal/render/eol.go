package render

import "strings"

// EnsureTrailingNewline appends `\n` to doc when it does not already end
// in one, so every rendered text file ends in an EOL. An empty doc stays
// empty.
func EnsureTrailingNewline(doc string) string {
	if doc == "" || strings.HasSuffix(doc, "\n") {
		return doc
	}
	return doc + "\n"
}
