package extraction_test

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/zamp/document-processor/internal/extraction"
)

func TestDetectFormat(t *testing.T) {
	t.Parallel()

	txt := readFixture(t, "sample.txt")
	det := extraction.DetectFormat(txt, "notes.txt")
	if det.Format != extraction.FormatText {
		t.Fatalf("got format %q, want text", det.Format)
	}

	fakePDF := readFixture(t, "fake.pdf")
	det = extraction.DetectFormat(fakePDF, "fake.pdf")
	if det.Format != extraction.FormatText {
		t.Fatalf("fake.pdf should detect as text, got %q", det.Format)
	}

	pdf := minimalPDF(t, "Hello Lead Engineer")
	det = extraction.DetectFormat(pdf, "resume.pdf")
	if det.Format != extraction.FormatPDF {
		t.Fatalf("got format %q, want pdf", det.Format)
	}

	docx := minimalDOCX(t, "Lead Developer at Acme")
	det = extraction.DetectFormat(docx, "cover.docx")
	if det.Format != extraction.FormatDOCX {
		t.Fatalf("got format %q, want docx", det.Format)
	}
}

func TestNormalizeMIME(t *testing.T) {
	t.Parallel()

	got := extraction.NormalizeMIME("application/pdf; charset=binary")
	if got != "application/pdf" {
		t.Fatalf("got %q", got)
	}
}

func TestMIMETypesMismatch(t *testing.T) {
	t.Parallel()

	if extraction.MIMETypesMismatch("application/pdf; charset=binary", "application/pdf") {
		t.Fatal("expected no mismatch after normalize")
	}
	if !extraction.MIMETypesMismatch("text/plain", "application/pdf") {
		t.Fatal("expected mismatch between text and pdf")
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func minimalPDF(t *testing.T, text string) []byte {
	t.Helper()
	// Minimal PDF 1.1 with one Helvetica text line.
	content := "BT /F1 24 Tf 72 720 Td (" + text + ") Tj ET"
	var buf bytes.Buffer
	write := func(s string) {
		buf.WriteString(s)
		if s == "" || s[len(s)-1] != '\n' {
			buf.WriteByte('\n')
		}
	}
	write("%PDF-1.1")
	offsets := make([]int, 6)
	offsets[0] = 0
	offsets[1] = buf.Len()
	write("1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj")
	offsets[2] = buf.Len()
	write("2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj")
	offsets[3] = buf.Len()
	write("3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >> endobj")
	offsets[4] = buf.Len()
	write("4 0 obj << /Length " + itoa(len(content)) + " >> stream")
	write(content)
	write("endstream endobj")
	offsets[5] = buf.Len()
	write("5 0 obj << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> endobj")
	xrefPos := buf.Len()
	write("xref")
	write("0 6")
	write("0000000000 65535 f ")
	for i := 1; i < len(offsets); i++ {
		write(pdfRef(offsets[i]))
	}
	write("trailer << /Size 6 /Root 1 0 R >>")
	write("startxref")
	write(itoa(xrefPos))
	write("%%EOF")
	return buf.Bytes()
}

func pdfRef(offset int) string {
	return padLeft(itoa(offset), 10, '0') + " 00000 n "
}

func padLeft(s string, width int, ch byte) string {
	for len(s) < width {
		s = string(ch) + s
	}
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func minimalDOCX(t *testing.T, text string) []byte {
	t.Helper()
	documentXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
		`<w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatalf("create document.xml: %v", err)
	}
	if _, err := w.Write([]byte(documentXML)); err != nil {
		t.Fatalf("write document.xml: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}
