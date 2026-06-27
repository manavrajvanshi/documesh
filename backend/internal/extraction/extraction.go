// Package extraction defines document text extraction interfaces and orchestration.
// Handlers and the worker import this package only; they never import format packages directly.
package extraction

import (
	"context"
	"errors"
)

// Format identifies a supported document type for extraction.
type Format string

const (
	FormatPDF         Format = "pdf"
	FormatText        Format = "text"
	FormatDOCX        Format = "docx"
	FormatImage       Format = "image"
	FormatUnsupported Format = "unsupported"
)

// ExtractResult is the output of a successful extraction run.
type ExtractResult struct {
	Text         string
	Format       Format
	DetectedMIME string
	DeclaredMIME string
	MIMEMismatch bool
	Extractor    string
}

// FormatMeta is persisted alongside extracted text in extracted_json.
type FormatMeta struct {
	DetectedMIMEType string `json:"detected_mime_type"`
	DeclaredMIMEType string `json:"declared_mime_type"`
	MIMEMismatch     bool   `json:"mime_mismatch"`
	Extractor        string `json:"extractor"`
}

// Extractor pulls plain text from a blob of a specific format.
type Extractor interface {
	Name() string
	Format() Format
	Extract(ctx context.Context, data []byte) (string, error)
}

// Factory creates an Extractor instance.
type Factory interface {
	New() Extractor
}

// ErrUnsupportedFormat is returned when the detected format has no extractor.
var ErrUnsupportedFormat = errors.New("unsupported document format")

// ErrEmptyExtraction is returned when an extractor yields no usable text.
var ErrEmptyExtraction = errors.New("no text extracted from document")
