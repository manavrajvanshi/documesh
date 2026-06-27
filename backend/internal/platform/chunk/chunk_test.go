package chunk

import (
	"strings"
	"testing"
)

func TestSplitTextEmpty(t *testing.T) {
	if got := SplitText(""); got != nil {
		t.Fatalf("expected nil, got %#v", got)
	}
}

func TestSplitTextKeepsParagraphsTogether(t *testing.T) {
	text := strings.Repeat("short paragraph. ", 20)
	chunks := SplitText(text)
	if len(chunks) == 0 {
		t.Fatal("expected chunks")
	}
	for i, c := range chunks {
		if strings.TrimSpace(c) == "" {
			t.Fatalf("chunk %d is empty", i)
		}
	}
}

func TestSplitTextRespectsMaxChunks(t *testing.T) {
	text := strings.Repeat("word ", targetSize*maxChunks)
	chunks := SplitText(text)
	if len(chunks) > maxChunks {
		t.Fatalf("got %d chunks, max is %d", len(chunks), maxChunks)
	}
}
