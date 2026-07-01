//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
)

func TestDocumentUpload(t *testing.T) {
	env := Setup(t)

	pair := env.Register("upload@example.com", "password123")
	content := "integration test document body"
	upload := env.UploadDocument(pair.AccessToken, "sample.txt", content)

	docID, _ := upload["document_id"].(string)
	storageKey, _ := upload["storage_key"].(string)
	if docID == "" || storageKey == "" {
		t.Fatalf("unexpected upload response: %#v", upload)
	}

	waitForRedisJob(t, env.Redis, 2*time.Second)

	obj, err := env.Minio.GetObject(context.Background(), sharedBucketName, storageKey, minio.GetObjectOptions{})
	if err != nil {
		t.Fatalf("minio get object: %v", err)
	}
	defer obj.Close()
	data, err := io.ReadAll(obj)
	if err != nil {
		t.Fatalf("read object: %v", err)
	}
	if string(data) != content {
		t.Fatalf("object content = %q, want %q", string(data), content)
	}

	listResp := env.AuthGet("/documents", pair.AccessToken)
	defer listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", listResp.StatusCode)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list.Data) != 1 {
		t.Fatalf("expected 1 document, got %d", len(list.Data))
	}
}

func TestSearchReturnsSeededDocument(t *testing.T) {
	env := Setup(t)

	pair := env.Register("search@example.com", "password123")
	userID := parseUserIDFromToken(t, pair.AccessToken)
	seedSearchableDocument(t, env.SharedDSN, userID, "quantum entanglement research notes")

	resp := env.AuthGet("/search?q=quantum", pair.AccessToken)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("search status = %d body = %s", resp.StatusCode, string(body))
	}

	var results struct {
		KeywordResults []struct {
			DocumentID string `json:"document_id"`
			Filename   string `json:"filename"`
		} `json:"keyword_results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if len(results.KeywordResults) == 0 {
		t.Fatal("expected keyword search hits")
	}
	if results.KeywordResults[0].Filename != "notes.txt" {
		t.Fatalf("filename = %q, want notes.txt", results.KeywordResults[0].Filename)
	}
}

func TestTenantIsolationReturns404(t *testing.T) {
	env := Setup(t)

	userA := env.Register("tenant-a@example.com", "password123")
	userB := env.Register("tenant-b@example.com", "password123")

	upload := env.UploadDocument(userA.AccessToken, "private.txt", "tenant A only")
	docID := fmt.Sprint(upload["document_id"])

	resp := env.AuthGet("/documents/"+docID, userB.AccessToken)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("cross-tenant get status = %d, want 404; body = %s", resp.StatusCode, string(body))
	}
}
