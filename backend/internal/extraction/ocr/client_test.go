package ocr_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zamp/document-processor/internal/extraction/ocr"
)

func TestHTTPClientExtract(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/extract" {
			t.Fatalf("path %s", r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "image/png" {
			t.Fatalf("content-type %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"hello ocr"}`))
	}))
	defer srv.Close()

	client := ocr.NewHTTPClient(srv.URL)
	text, err := client.Extract(context.Background(), []byte("png"), "image/png")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if text != "hello ocr" {
		t.Fatalf("text %q", text)
	}
}

func TestHTTPClientExtractError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":"bad image"}`))
	}))
	defer srv.Close()

	client := ocr.NewHTTPClient(srv.URL)
	_, err := client.Extract(context.Background(), []byte("x"), "image/png")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "bad image") {
		t.Fatalf("unexpected error: %v", err)
	}
}
