package llm

import (
	"context"
	"strings"
)

// EmbedPurpose distinguishes document indexing from query embedding inputs.
type EmbedPurpose int

const (
	EmbedDocument EmbedPurpose = iota
	EmbedQuery
)

const (
	nomicDocumentPrefix = "search_document: "
	nomicQueryPrefix    = "search_query: "
)

// UsesNomicPrefixes reports whether the embed model expects nomic-style task prefixes.
func UsesNomicPrefixes(embedModel string) bool {
	return strings.Contains(strings.ToLower(embedModel), "nomic-embed")
}

// ApplyEmbedPrefix prepends model-specific task prefixes when required.
func ApplyEmbedPrefix(texts []string, purpose EmbedPurpose, embedModel string) []string {
	if !UsesNomicPrefixes(embedModel) {
		return texts
	}
	prefix := nomicDocumentPrefix
	if purpose == EmbedQuery {
		prefix = nomicQueryPrefix
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i] = prefix + text
	}
	return out
}

// EmbedTexts embeds texts with the correct task prefix for the provider's embed model.
func EmbedTexts(ctx context.Context, p Provider, embedModel string, texts []string, purpose EmbedPurpose) ([][]float32, error) {
	return EmbedTextsInstrumented(ctx, globalMetrics, p, embedModel, texts, purpose)
}

