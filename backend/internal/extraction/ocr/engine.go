package ocr

import "context"

// Engine extracts plain text from image bytes or scanned documents.
type Engine interface {
	Extract(ctx context.Context, data []byte, mimeType string) (string, error)
}
