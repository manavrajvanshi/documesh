package text

import (
	"context"

	"github.com/zamp/document-processor/internal/extraction"
)

// Factory creates plain-text extractors.
type Factory struct{}

// New returns a plain-text extractor.
func (Factory) New() extraction.Extractor {
	return &Extractor{}
}

// Extractor extracts text from plain-text files.
type Extractor struct{}

func (e *Extractor) Name() string { return "text" }

func (e *Extractor) Format() extraction.Format { return extraction.FormatText }

func (e *Extractor) Extract(ctx context.Context, data []byte) (string, error) {
	_ = ctx
	return string(data), nil
}
