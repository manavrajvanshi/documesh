package text_test

import (
	"context"
	"strings"
	"testing"

	"github.com/zamp/document-processor/internal/extraction/text"
)

func TestExtractorPassesThroughBytes(t *testing.T) {
	t.Parallel()
	ext := (&text.Factory{}).New()
	input := "Lead engineer with distributed systems experience."
	got, err := ext.Extract(context.Background(), []byte(input))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(got, "Lead engineer") {
		t.Fatalf("got %q", got)
	}
}
