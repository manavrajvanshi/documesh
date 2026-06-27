package chunks

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/dataplane"
)

const vectorDimensions = 1536

// ReplaceDocumentChunks deletes existing chunks for a document and inserts new ones.
func ReplaceDocumentChunks(ctx context.Context, ds *dataplane.DataStore, userID, docID uuid.UUID, chunkTexts []string, embeddings [][]float32) error {
	if len(chunkTexts) == 0 {
		return nil
	}
	if len(embeddings) < len(chunkTexts) {
		return fmt.Errorf("embeddings count %d less than chunks count %d", len(embeddings), len(chunkTexts))
	}

	tx, err := ds.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM document_chunks WHERE document_id = $1`, docID); err != nil {
		return fmt.Errorf("delete old chunks: %w", err)
	}
	for i, content := range chunkTexts {
		embedding := embeddings[i]
		if len(embedding) == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO document_chunks (document_id, chunk_index, content, embedding)
			VALUES ($1, $2, $3, $4::vector)
		`, docID, i, content, floatsToVector(padEmbedding(embedding))); err != nil {
			return fmt.Errorf("insert chunk %d: %w", i, err)
		}
	}
	return tx.Commit()
}

func padEmbedding(embedding []float32) []float32 {
	if len(embedding) == vectorDimensions {
		return embedding
	}
	out := make([]float32, vectorDimensions)
	copy(out, embedding)
	return out
}

func floatsToVector(f []float32) string {
	out := make([]byte, 0, len(f)*8)
	out = append(out, '[')
	for i, v := range f {
		if i > 0 {
			out = append(out, ',')
		}
		out = fmt.Appendf(out, "%g", v)
	}
	out = append(out, ']')
	return string(out)
}
