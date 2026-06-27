package storage

import "testing"

func TestMinIOClientRejectsKeysOutsideAllowedPrefix(t *testing.T) {
	client := &MinIOClient{bucket: "shared-bucket", allowedPrefix: "shared/users/user-1/"}

	if err := client.requireAllowedKey("shared/users/user-1/documents/doc/file.txt"); err != nil {
		t.Fatalf("expected key under prefix to be allowed: %v", err)
	}

	for _, key := range []string{
		"shared/users/user-2/documents/doc/file.txt",
		"/shared/users/user-1/documents/doc/file.txt",
		"shared/users/user-1/../user-2/file.txt",
		"",
	} {
		if err := client.requireAllowedKey(key); err == nil {
			t.Fatalf("expected key %q to be rejected", key)
		}
	}
}
