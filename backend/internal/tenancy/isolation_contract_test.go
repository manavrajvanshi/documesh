package tenancy_test

import (
	"os"
	"strings"
	"testing"
)

func TestDataPlaneMigrationEnforcesRLSOnSharedTables(t *testing.T) {
	sql := readFile(t, "../../migrations/dataplane/000001_initial.up.sql")
	for _, table := range []string{
		"documents",
		"document_chunks",
		"search_events",
		"redaction_sessions",
	} {
		if !strings.Contains(sql, "ALTER TABLE "+table+" ENABLE ROW LEVEL SECURITY") {
			t.Fatalf("missing RLS enable for %s", table)
		}
		if !strings.Contains(sql, "ALTER TABLE "+table+" FORCE ROW LEVEL SECURITY") {
			t.Fatalf("missing RLS force for %s", table)
		}
	}
}

func TestDataPlaneRepositoriesKeepIDORPredicates(t *testing.T) {
	checks := map[string][]string{
		"../dataplane/documents/documents.go": {
			"WHERE id = $1 AND user_id = $2",
			"DELETE FROM documents WHERE id = $1 AND user_id = $2",
		},
		"../dataplane/redaction/redaction.go": {
			"SELECT EXISTS (SELECT 1 FROM documents WHERE id = $1 AND user_id = $2)",
		},
	}
	for path, needles := range checks {
		body := readFile(t, path)
		for _, needle := range needles {
			if !strings.Contains(body, needle) {
				t.Fatalf("%s missing IDOR guard %q", path, needle)
			}
		}
	}
}

func TestWorkerResolvesTenantFromQueuePayload(t *testing.T) {
	body := readFile(t, "../../cmd/worker/main.go")
	if !strings.Contains(body, "ResolveTenant(ctx, job.TenantID, job.UserID)") {
		t.Fatal("worker must resolve the explicit queued tenant and verify user ownership")
	}
	if !strings.Contains(body, "GetForUser(ctx, job.UserID, job.DocumentID)") {
		t.Fatal("worker must re-check document ownership before reading storage")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}
