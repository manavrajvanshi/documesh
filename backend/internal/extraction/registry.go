package extraction

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/zamp/document-processor/internal/extraction/ocr"
)

// Registry routes blobs to format-specific extractors.
type Registry struct {
	extractors map[Format]Extractor
	ocr        ocr.Engine
}

// NewRegistry creates an empty extractor registry.
func NewRegistry() *Registry {
	return &Registry{extractors: make(map[Format]Extractor)}
}

// SetOCR configures an optional OCR engine for image extraction and PDF fallback.
func (r *Registry) SetOCR(engine ocr.Engine) {
	r.ocr = engine
}

// Register adds an extractor factory to the registry.
func (r *Registry) Register(f Factory) {
	ext := f.New()
	r.extractors[ext.Format()] = ext
}

// Extract detects the blob format, runs the matching extractor, and sanitizes text.
func (r *Registry) Extract(ctx context.Context, data []byte, declaredMIME, filename string) (ExtractResult, error) {
	declaredMIME = NormalizeMIME(declaredMIME)
	detection := DetectFormat(data, filename)
	mimeMismatch := MIMETypesMismatch(declaredMIME, detection.DetectedMIME)

	if mimeMismatch {
		slog.WarnContext(ctx, "extraction: declared mime does not match detected mime",
			"declared_mime", declaredMIME,
			"detected_mime", detection.DetectedMIME,
			"filename", filename,
		)
	}

	if detection.Format == FormatUnsupported {
		reason := unsupportedReason(detection.DetectedMIME, r.ocr != nil)
		return ExtractResult{
			Format:       FormatUnsupported,
			DetectedMIME: detection.DetectedMIME,
			DeclaredMIME: declaredMIME,
			MIMEMismatch: mimeMismatch,
		}, fmt.Errorf("%w: %s", ErrUnsupportedFormat, reason)
	}

	ext, ok := r.extractors[detection.Format]
	if !ok {
		return ExtractResult{
			Format:       detection.Format,
			DetectedMIME: detection.DetectedMIME,
			DeclaredMIME: declaredMIME,
			MIMEMismatch: mimeMismatch,
		}, fmt.Errorf("%w: no extractor registered for %s", ErrUnsupportedFormat, detection.Format)
	}

	baseExtractor := ext.Name()
	text, err := ext.Extract(ctx, data)
	if err != nil {
		return ExtractResult{
			Format:       detection.Format,
			DetectedMIME: detection.DetectedMIME,
			DeclaredMIME: declaredMIME,
			MIMEMismatch: mimeMismatch,
			Extractor:    baseExtractor,
		}, err
	}

	text = SanitizeText(text)
	extractorName := baseExtractor
	if text == "" && r.ocr != nil && detection.Format == FormatPDF {
		ocrText, ocrErr := r.ocr.Extract(ctx, data, detection.DetectedMIME)
		if ocrErr != nil {
			return ExtractResult{
				Format:       detection.Format,
				DetectedMIME: detection.DetectedMIME,
				DeclaredMIME: declaredMIME,
				MIMEMismatch: mimeMismatch,
				Extractor:    baseExtractor,
			}, ocrErr
		}
		text = SanitizeText(ocrText)
		extractorName = baseExtractor + "+ocr"
	}

	if text == "" {
		return ExtractResult{
			Format:       detection.Format,
			DetectedMIME: detection.DetectedMIME,
			DeclaredMIME: declaredMIME,
			MIMEMismatch: mimeMismatch,
			Extractor:    extractorName,
		}, ErrEmptyExtraction
	}

	return ExtractResult{
		Text:         text,
		Format:       detection.Format,
		DetectedMIME: detection.DetectedMIME,
		DeclaredMIME: declaredMIME,
		MIMEMismatch: mimeMismatch,
		Extractor:    extractorName,
	}, nil
}

func unsupportedReason(detectedMIME string, ocrEnabled bool) string {
	if strings.HasPrefix(detectedMIME, "image/") {
		if ocrEnabled {
			return "image format " + detectedMIME + " is not supported for OCR"
		}
		return "image files require OCR which is not configured"
	}
	if detectedMIME == "" || detectedMIME == "application/octet-stream" {
		return "could not determine document format from file contents"
	}
	return "format " + detectedMIME + " is not supported"
}
