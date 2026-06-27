package extraction_test

import (
	"context"
	"strings"
	"testing"

	"github.com/zamp/document-processor/internal/extraction"
	"github.com/zamp/document-processor/internal/extraction/docx"
	"github.com/zamp/document-processor/internal/extraction/image"
	"github.com/zamp/document-processor/internal/extraction/pdf"
	"github.com/zamp/document-processor/internal/extraction/text"
)

type mockOCR struct {
	text string
	err  error
}

func (m mockOCR) Extract(_ context.Context, _ []byte, _ string) (string, error) {
	return m.text, m.err
}

func newTestRegistry() *extraction.Registry {
	reg := extraction.NewRegistry()
	reg.Register(&pdf.Factory{})
	reg.Register(&text.Factory{})
	reg.Register(&docx.Factory{})
	return reg
}

func newTestRegistryWithOCR(text string) *extraction.Registry {
	reg := newTestRegistry()
	ocr := mockOCR{text: text}
	reg.SetOCR(ocr)
	reg.Register(image.Factory{OCR: ocr})
	return reg
}

func TestRegistryExtractText(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry()
	ctx := context.Background()

	data := readFixture(t, "sample.txt")
	result, err := reg.Extract(ctx, data, "text/plain", "sample.txt")
	if err != nil {
		t.Fatalf("extract text: %v", err)
	}
	if !strings.Contains(result.Text, "Manav Rajvanshi") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
	if result.Extractor != "text" {
		t.Fatalf("extractor %q", result.Extractor)
	}
}

func TestRegistryExtractPDF(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry()
	ctx := context.Background()

	data := minimalPDF(t, "Lead Engineer Resume")
	result, err := reg.Extract(ctx, data, "application/pdf", "resume.pdf")
	if err != nil {
		t.Fatalf("extract pdf: %v", err)
	}
	if !strings.Contains(result.Text, "Lead Engineer Resume") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
	if result.Extractor != "pdf" {
		t.Fatalf("extractor %q", result.Extractor)
	}
}

func TestRegistryExtractDOCX(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry()
	ctx := context.Background()

	data := minimalDOCX(t, "Lead Developer")
	result, err := reg.Extract(ctx, data, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "cover.docx")
	if err != nil {
		t.Fatalf("extract docx: %v", err)
	}
	if !strings.Contains(result.Text, "Lead Developer") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
	if result.Extractor != "docx" {
		t.Fatalf("extractor %q", result.Extractor)
	}
}

func TestRegistryDeclaredMIMEMismatchUsesDetectedFormat(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry()
	ctx := context.Background()

	data := minimalPDF(t, "Verified PDF Content")
	result, err := reg.Extract(ctx, data, "text/plain", "resume.pdf")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !result.MIMEMismatch {
		t.Fatal("expected mime mismatch")
	}
	if !strings.Contains(result.Text, "Verified PDF Content") {
		t.Fatalf("should extract via detected pdf format, got %q", result.Text)
	}
}

func TestRegistryFakePDFExtractsAsText(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry()
	ctx := context.Background()

	data := readFixture(t, "fake.pdf")
	result, err := reg.Extract(ctx, data, "application/pdf", "fake.pdf")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !result.MIMEMismatch {
		t.Fatal("expected mime mismatch for fake pdf declared as application/pdf")
	}
	if !strings.Contains(result.Text, "plain text pretending") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
}

func TestRegistryUnsupportedImageWithoutOCR(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry()
	ctx := context.Background()

	// PNG magic bytes
	data := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00}
	_, err := reg.Extract(ctx, data, "image/png", "photo.png")
	if err == nil {
		t.Fatal("expected error for image without OCR")
	}
	if !strings.Contains(err.Error(), "image") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegistryExtractImageWithOCR(t *testing.T) {
	t.Parallel()
	reg := newTestRegistryWithOCR("scanned invoice total $42")
	ctx := context.Background()

	data := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00}
	result, err := reg.Extract(ctx, data, "image/png", "photo.png")
	if err != nil {
		t.Fatalf("extract image: %v", err)
	}
	if !strings.Contains(result.Text, "scanned invoice") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
	if result.Extractor != "ocr" {
		t.Fatalf("extractor %q", result.Extractor)
	}
}

func TestRegistryEmptyPDFUsesOCRFallback(t *testing.T) {
	t.Parallel()
	reg := newTestRegistryWithOCR("scanned resume body")
	ctx := context.Background()

	data := minimalPDF(t, "   ")
	result, err := reg.Extract(ctx, data, "application/pdf", "scan.pdf")
	if err != nil {
		t.Fatalf("extract pdf with ocr fallback: %v", err)
	}
	if !strings.Contains(result.Text, "scanned resume") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
	if result.Extractor != "pdf+ocr" {
		t.Fatalf("extractor %q", result.Extractor)
	}
}

func TestRegistryEmptyPDFFails(t *testing.T) {
	t.Parallel()
	reg := newTestRegistry()
	ctx := context.Background()

	data := minimalPDF(t, "   ")
	_, err := reg.Extract(ctx, data, "application/pdf", "empty.pdf")
	if err == nil {
		t.Fatal("expected empty extraction error")
	}
}
