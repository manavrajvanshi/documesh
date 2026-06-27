package extraction

import (
	"archive/zip"
	"bytes"
	"mime"
	"path/filepath"
	"strings"

	gomime "github.com/gabriel-vasile/mimetype"
)

// Detection holds the outcome of sniffing a blob's true format.
type Detection struct {
	Format       Format
	DetectedMIME string
}

// DetectFormat sniffs magic bytes and maps the result to a supported Format.
// filename is used only when sniffing returns application/octet-stream.
func DetectFormat(data []byte, filename string) Detection {
	detected := gomime.Detect(data)
	mimeType := detected.String()

	if format := formatFromMIME(mimeType, data); format != FormatUnsupported {
		return Detection{Format: format, DetectedMIME: mimeType}
	}

	if ext := strings.ToLower(filepath.Ext(filename)); ext != "" {
		if fallback := mime.TypeByExtension(ext); fallback != "" {
			if format := formatFromMIME(fallback, data); format != FormatUnsupported {
				return Detection{Format: format, DetectedMIME: fallback}
			}
		}
	}

	return Detection{Format: FormatUnsupported, DetectedMIME: mimeType}
}

// NormalizeMIME strips parameters such as charset from a MIME type string.
func NormalizeMIME(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return raw
	}
	return mediaType
}

// MIMETypesMismatch reports whether two MIME types differ after normalization.
func MIMETypesMismatch(declared, detected string) bool {
	declared = NormalizeMIME(declared)
	detected = NormalizeMIME(detected)
	if declared == "" || detected == "" {
		return false
	}
	return declared != detected
}

func formatFromMIME(mimeType string, data []byte) Format {
	mimeType = NormalizeMIME(mimeType)
	switch {
	case mimeType == "application/pdf":
		return FormatPDF
	case mimeType == "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return FormatDOCX
	case mimeType == "application/zip":
		if isDOCXZip(data) {
			return FormatDOCX
		}
		return FormatUnsupported
	case strings.HasPrefix(mimeType, "text/"):
		if mimeType == "text/html" {
			return FormatUnsupported
		}
		return FormatText
	case strings.HasPrefix(mimeType, "image/"):
		switch mimeType {
		case "image/png", "image/jpeg", "image/webp", "image/tiff":
			return FormatImage
		default:
			return FormatUnsupported
		}
	default:
		return FormatUnsupported
	}
}

func isDOCXZip(data []byte) bool {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, f := range r.File {
		if f.Name == "word/document.xml" {
			return true
		}
	}
	return false
}
