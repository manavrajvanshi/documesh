// cmd/ocr — Tesseract OCR sidecar for scanned PDFs and images.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	defaultPort      = "8080"
	defaultMaxBytes  = 52_428_800 // 50 MiB
	defaultLang      = "eng"
	extractTimeout   = 120 * time.Second
)

type server struct {
	maxBytes int64
	lang     string
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}
	maxBytes := int64(defaultMaxBytes)
	if v := os.Getenv("MAX_BODY_BYTES"); v != "" {
		var n int64
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			maxBytes = n
		}
	}

	srv := &server{maxBytes: maxBytes, lang: defaultLang}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /v1/extract", srv.handleExtract)

	slog.Info("ocr service starting", "port", port, "max_bytes", maxBytes)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		slog.Error("ocr server failed", "error", err)
		os.Exit(1)
	}
}

type extractResponse struct {
	Text string `json:"text"`
}

func (s *server) handleExtract(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.maxBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "empty body")
		return
	}

	mimeType := strings.TrimSpace(r.Header.Get("Content-Type"))
	if i := strings.Index(mimeType, ";"); i >= 0 {
		mimeType = strings.TrimSpace(mimeType[:i])
	}

	ctx, cancel := context.WithTimeout(r.Context(), extractTimeout)
	defer cancel()

	text, err := s.extract(ctx, data, mimeType)
	if err != nil {
		slog.Warn("ocr extract failed", "mime", mimeType, "error", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(extractResponse{Text: text})
}

func (s *server) extract(ctx context.Context, data []byte, mimeType string) (string, error) {
	switch mimeType {
	case "application/pdf":
		return extractPDF(ctx, data, s.lang)
	case "image/png", "image/jpeg", "image/webp", "image/tiff":
		return runTesseract(ctx, data, mimeType, s.lang)
	default:
		return "", fmt.Errorf("unsupported content type: %s", mimeType)
	}
}

func extractPDF(ctx context.Context, data []byte, lang string) (string, error) {
	dir, err := os.MkdirTemp("", "ocr-pdf-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	pdfPath := filepath.Join(dir, "input.pdf")
	if err := os.WriteFile(pdfPath, data, 0o600); err != nil {
		return "", err
	}

	outPrefix := filepath.Join(dir, "page")
	cmd := exec.CommandContext(ctx, "pdftoppm", "-png", pdfPath, outPrefix)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("pdftoppm: %w: %s", err, strings.TrimSpace(string(out)))
	}

	matches, err := filepath.Glob(outPrefix + "-*.png")
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		matches, err = filepath.Glob(outPrefix + "*.png")
		if err != nil {
			return "", err
		}
	}
	sort.Strings(matches)
	if len(matches) == 0 {
		return "", fmt.Errorf("pdf produced no renderable pages")
	}

	parts := make([]string, 0, len(matches))
	for _, pagePath := range matches {
		pageData, err := os.ReadFile(pagePath)
		if err != nil {
			return "", err
		}
		text, err := runTesseract(ctx, pageData, "image/png", lang)
		if err != nil {
			return "", fmt.Errorf("page %s: %w", filepath.Base(pagePath), err)
		}
		text = strings.TrimSpace(text)
		if text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

func runTesseract(ctx context.Context, data []byte, mimeType, lang string) (string, error) {
	suffix := imageSuffix(mimeType)
	cmd := exec.CommandContext(ctx, "tesseract", "stdin", "stdout", "-l", lang)
	cmd.Stdin = bytes.NewReader(data)
	if suffix != "" {
		cmd.Env = append(os.Environ(), "TIFF_SUFFIX="+suffix)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("tesseract: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func imageSuffix(mimeType string) string {
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/tiff":
		return ".tiff"
	default:
		return ""
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
