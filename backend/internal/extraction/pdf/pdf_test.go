package pdf_test

import (
	"context"
	"strings"
	"testing"

	"github.com/zamp/document-processor/internal/extraction/pdf"
)

func TestExtractorExtractsText(t *testing.T) {
	t.Parallel()
	data := minimalPDF(t, "Lead Engineer")
	ext := (&pdf.Factory{}).New()
	got, err := ext.Extract(context.Background(), data)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !strings.Contains(got, "Lead Engineer") {
		t.Fatalf("got %q", got)
	}
}

func minimalPDF(t *testing.T, text string) []byte {
	t.Helper()
	content := "BT /F1 24 Tf 72 720 Td (" + text + ") Tj ET"
	var buf strings.Builder
	write := func(s string) { buf.WriteString(s + "\n") }
	write("%PDF-1.1")
	offsets := make([]int, 6)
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
	return []byte(buf.String())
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
