package pdf

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	pdflib "github.com/ledongthuc/pdf"

	"github.com/zamp/document-processor/internal/extraction"
)

// Factory creates PDF extractors.
type Factory struct{}

// New returns a PDF extractor.
func (Factory) New() extraction.Extractor {
	return &Extractor{}
}

// Extractor extracts text from PDF files.
type Extractor struct{}

func (e *Extractor) Name() string { return "pdf" }

func (e *Extractor) Format() extraction.Format { return extraction.FormatPDF }

func (e *Extractor) Extract(ctx context.Context, data []byte) (string, error) {
	_ = ctx
	reader, err := pdflib.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("pdf: open: %w", err)
	}

	var parts []string
	numPages := reader.NumPage()
	for i := 1; i <= numPages; i++ {
		page := reader.Page(i)
		if page.V.IsNull() {
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			return "", fmt.Errorf("pdf: page %d: %w", i, err)
		}
		text = strings.TrimSpace(text)
		if text != "" {
			parts = append(parts, text)
		}
	}

	return strings.Join(parts, "\n\n"), nil
}
