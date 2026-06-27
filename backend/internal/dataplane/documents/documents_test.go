package documents

import (
	"testing"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/dataplane"
)

func TestStoragePrefixSharedTier(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	docID := uuid.MustParse("22222222-2222-2222-2222-222222222222")

	h := NewHandler(&dataplane.DataStore{ObjectPrefix: "shared/users/" + userID.String() + "/"})
	key := h.buildStorageKey(userID, docID, "invoice.pdf")
	want := "shared/users/11111111-1111-1111-1111-111111111111/documents/22222222-2222-2222-2222-222222222222/invoice.pdf"
	if key != want {
		t.Fatalf("shared key = %q, want %q", key, want)
	}
}

func TestStoragePrefixDedicatedTier(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	docID := uuid.MustParse("22222222-2222-2222-2222-222222222222")

	h := NewHandler(&dataplane.DataStore{ObjectPrefix: ""})
	key := h.buildStorageKey(userID, docID, "invoice.pdf")
	want := "users/11111111-1111-1111-1111-111111111111/documents/22222222-2222-2222-2222-222222222222/invoice.pdf"
	if key != want {
		t.Fatalf("dedicated key = %q, want %q", key, want)
	}
}

func TestSanitizeFilename(t *testing.T) {
	tests := map[string]string{
		"../../secrets.pdf": "secrets.pdf",
		"":                  "document.bin",
		"\\windows.docx":    "_windows.docx",
	}
	for input, want := range tests {
		if got := sanitizeFilename(input); got != want {
			t.Fatalf("sanitizeFilename(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestNormalizeDeclaredMIME(t *testing.T) {
	if got := normalizeDeclaredMIME("application/pdf; charset=binary"); got != "application/pdf" {
		t.Fatalf("got %q", got)
	}
	if got := normalizeDeclaredMIME(""); got != "" {
		t.Fatalf("got %q", got)
	}
}
