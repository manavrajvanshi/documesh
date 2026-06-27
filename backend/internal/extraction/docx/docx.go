package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"github.com/zamp/document-processor/internal/extraction"
)

// Factory creates DOCX extractors.
type Factory struct{}

// New returns a DOCX extractor.
func (Factory) New() extraction.Extractor {
	return &Extractor{}
}

// Extractor extracts text from Office Open XML Word documents.
type Extractor struct{}

func (e *Extractor) Name() string { return "docx" }

func (e *Extractor) Format() extraction.Format { return extraction.FormatDOCX }

func (e *Extractor) Extract(ctx context.Context, data []byte) (string, error) {
	_ = ctx
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("docx: open zip: %w", err)
	}

	var documentXML io.ReadCloser
	for _, f := range r.File {
		if f.Name == "word/document.xml" {
			documentXML, err = f.Open()
			if err != nil {
				return "", fmt.Errorf("docx: open document.xml: %w", err)
			}
			defer documentXML.Close()
			break
		}
	}
	if documentXML == nil {
		return "", fmt.Errorf("docx: word/document.xml not found")
	}

	return extractDocumentText(documentXML)
}

func extractDocumentText(r io.Reader) (string, error) {
	decoder := xml.NewDecoder(r)
	var parts []string
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("docx: parse xml: %w", err)
		}
		switch elem := tok.(type) {
		case xml.StartElement:
			if elem.Name.Local == "t" {
				var text string
				if err := decoder.DecodeElement(&text, &elem); err != nil {
					return "", fmt.Errorf("docx: decode text node: %w", err)
				}
				if text != "" {
					parts = append(parts, text)
				}
			}
		}
	}
	return strings.Join(parts, " "), nil
}
