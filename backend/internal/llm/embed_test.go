package llm

import "testing"

func TestApplyEmbedPrefixNomicDocument(t *testing.T) {
	got := ApplyEmbedPrefix([]string{"hello world"}, EmbedDocument, "nomic-embed-text")
	if len(got) != 1 || got[0] != "search_document: hello world" {
		t.Fatalf("unexpected prefixed text: %#v", got)
	}
}

func TestApplyEmbedPrefixNomicQuery(t *testing.T) {
	got := ApplyEmbedPrefix([]string{"invoice total"}, EmbedQuery, "nomic-embed-text")
	if len(got) != 1 || got[0] != "search_query: invoice total" {
		t.Fatalf("unexpected prefixed text: %#v", got)
	}
}

func TestApplyEmbedPrefixOpenAIUnchanged(t *testing.T) {
	in := []string{"hello", "world"}
	got := ApplyEmbedPrefix(in, EmbedDocument, "text-embedding-3-small")
	if len(got) != 2 || got[0] != "hello" || got[1] != "world" {
		t.Fatalf("expected pass-through, got %#v", got)
	}
}

func TestUsesNomicPrefixes(t *testing.T) {
	if !UsesNomicPrefixes("nomic-embed-text") {
		t.Fatal("expected nomic-embed-text to use prefixes")
	}
	if UsesNomicPrefixes("text-embedding-3-small") {
		t.Fatal("expected OpenAI model to skip prefixes")
	}
}
