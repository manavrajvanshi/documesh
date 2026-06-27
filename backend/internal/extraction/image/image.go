package image

import (
	"context"
	"fmt"

	gomime "github.com/gabriel-vasile/mimetype"

	"github.com/zamp/document-processor/internal/extraction"
	"github.com/zamp/document-processor/internal/extraction/ocr"
)

// Factory creates image extractors backed by OCR.
type Factory struct {
	OCR ocr.Engine
}

// New returns an image extractor.
func (f Factory) New() extraction.Extractor {
	return &Extractor{ocr: f.OCR}
}

// Extractor runs OCR on raster images.
type Extractor struct {
	ocr ocr.Engine
}

func (e *Extractor) Name() string { return "ocr" }

func (e *Extractor) Format() extraction.Format { return extraction.FormatImage }

func (e *Extractor) Extract(ctx context.Context, data []byte) (string, error) {
	if e.ocr == nil {
		return "", fmt.Errorf("image: OCR is not configured")
	}
	mimeType := gomime.Detect(data).String()
	return e.ocr.Extract(ctx, data, mimeType)
}
