package search

import (
	"context"
	"strings"
	"testing"
)

type stubStringer string

func (s stubStringer) String() string { return string(s) }

func TestSemanticNilEmbeddingReturnsEmpty(t *testing.T) {
	backend := &SQLSearchBackend{store: nil}
	got, err := backend.Semantic(context.Background(), stubStringer("user-1"), "invoice", nil, 20, 0)
	if err != nil {
		t.Fatalf("expected no error for nil embedding, got %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty results, got %d", len(got))
	}
}

func TestKeywordNilStoreReturnsError(t *testing.T) {
	backend := &SQLSearchBackend{store: nil}
	_, err := backend.Keyword(context.Background(), stubStringer("user-1"), "invoice", 20)
	if err == nil {
		t.Fatal("expected error from nil store")
	}
	if !strings.Contains(err.Error(), "nil store") {
		t.Fatalf("expected nil store error, got %v", err)
	}
}
