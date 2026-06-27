// Package chunk splits document text into embedding-sized segments.
package chunk

import (
	"strings"
	"unicode/utf8"
)

const (
	targetSize   = 1200
	overlapRunes = 150
	maxChunks    = 64
	minChunkSize = 200
)

// SplitText breaks text into paragraph lines, then packs them into chunks near targetSize.
// Oversized paragraphs are hard-split with overlap. Empty input returns nil.
func SplitText(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	parts := splitParagraphs(text)
	packed := packParagraphs(parts)
	split := splitOversized(packed, targetSize, overlapRunes)
	if len(split) > maxChunks {
		split = split[:maxChunks]
	}
	return split
}

func splitParagraphs(text string) []string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	raw := strings.Split(normalized, "\n\n")
	out := make([]string, 0, len(raw))
	for _, block := range raw {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		out = append(out, block)
	}
	if len(out) > 0 {
		return out
	}
	lines := strings.Split(normalized, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func packParagraphs(paragraphs []string) []string {
	if len(paragraphs) == 0 {
		return nil
	}

	chunks := make([]string, 0, len(paragraphs))
	var buf strings.Builder

	flush := func() {
		s := strings.TrimSpace(buf.String())
		buf.Reset()
		if s == "" {
			return
		}
		if len(chunks) == 0 || utf8.RuneCountInString(s) >= minChunkSize {
			chunks = append(chunks, s)
			return
		}
		chunks[len(chunks)-1] = chunks[len(chunks)-1] + "\n\n" + s
	}

	for _, p := range paragraphs {
		sepLen := 0
		if buf.Len() > 0 {
			sepLen = 2
		}
		if buf.Len() > 0 && utf8.RuneCountInString(buf.String())+sepLen+utf8.RuneCountInString(p) > targetSize {
			flush()
		}
		if buf.Len() > 0 {
			buf.WriteString("\n\n")
		}
		buf.WriteString(p)
	}
	flush()
	return chunks
}

func splitOversized(chunks []string, size, overlap int) []string {
	out := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		runes := []rune(chunk)
		if len(runes) <= size {
			out = append(out, chunk)
			continue
		}
		for start := 0; start < len(runes); {
			end := start + size
			if end > len(runes) {
				end = len(runes)
			}
			part := strings.TrimSpace(string(runes[start:end]))
			if part != "" {
				out = append(out, part)
			}
			if end == len(runes) {
				break
			}
			next := end - overlap
			if next <= start {
				next = end
			}
			start = next
		}
	}
	return out
}
