package extraction

import (
	"strings"
	"unicode"
)

// SanitizeText normalizes extracted text for storage and indexing.
func SanitizeText(text string) string {
	text = strings.ToValidUTF8(text, "?")
	text = strings.ReplaceAll(text, "\x00", "")
	text = collapseWhitespace(text)
	return strings.TrimSpace(text)
}

func collapseWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		b.WriteRune(r)
		prevSpace = false
	}
	return b.String()
}
