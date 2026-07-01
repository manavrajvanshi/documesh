//go:build functional

package functional

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func apiBaseURL() string {
	if v := os.Getenv("DOCUMESH_API_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "http://documesh.local/api/v1"
}

func siteBaseURL() string {
	return strings.TrimSuffix(apiBaseURL(), "/api/v1")
}

func TestSmokeDeployedStack(t *testing.T) {
	if os.Getenv("DOCUMESH_SKIP_FUNCTIONAL") == "1" {
		t.Skip("DOCUMESH_SKIP_FUNCTIONAL=1")
	}

	client := &http.Client{Timeout: 30 * time.Second}
	base := apiBaseURL()
	site := siteBaseURL()

	healthResp, err := client.Get(site + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d", healthResp.StatusCode)
	}

	email := fmt.Sprintf("smoke-%d@example.com", time.Now().UnixNano())
	registerBody, _ := json.Marshal(map[string]string{
		"email":    email,
		"password": "password12345",
	})
	regResp, err := client.Post(base+"/auth/register", "application/json", bytes.NewReader(registerBody))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	defer regResp.Body.Close()
	if regResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(regResp.Body)
		t.Fatalf("register status = %d body = %s", regResp.StatusCode, string(body))
	}
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(regResp.Body).Decode(&tokens); err != nil {
		t.Fatalf("decode register: %v", err)
	}

	samplePath := sampleFilePath(t)
	fileBytes, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatalf("read sample file: %v", err)
	}

	var uploadBuf bytes.Buffer
	writer := multipart.NewWriter(&uploadBuf)
	part, err := writer.CreateFormFile("file", filepath.Base(samplePath))
	if err != nil {
		t.Fatalf("form file: %v", err)
	}
	if _, err := part.Write(fileBytes); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	_ = writer.Close()

	uploadReq, err := http.NewRequest(http.MethodPost, base+"/documents", &uploadBuf)
	if err != nil {
		t.Fatalf("upload request: %v", err)
	}
	uploadReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	uploadReq.Header.Set("Content-Type", writer.FormDataContentType())
	uploadResp, err := client.Do(uploadReq)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	defer uploadResp.Body.Close()
	if uploadResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(uploadResp.Body)
		t.Fatalf("upload status = %d body = %s", uploadResp.StatusCode, string(body))
	}
	var uploaded struct {
		DocumentID string `json:"document_id"`
		Status     string `json:"status"`
	}
	if err := json.NewDecoder(uploadResp.Body).Decode(&uploaded); err != nil {
		t.Fatalf("decode upload: %v", err)
	}

	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		getReq, err := http.NewRequest(http.MethodGet, base+"/documents/"+uploaded.DocumentID, nil)
		if err != nil {
			t.Fatalf("get document request: %v", err)
		}
		getReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		getResp, err := client.Do(getReq)
		if err != nil {
			t.Fatalf("get document: %v", err)
		}
		var doc struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(getResp.Body).Decode(&doc)
		getResp.Body.Close()
		if doc.Status == "ready" || doc.Status == "failed" {
			uploaded.Status = doc.Status
			break
		}
		time.Sleep(2 * time.Second)
	}
	if uploaded.Status != "ready" && uploaded.Status != "failed" {
		t.Fatalf("document did not reach terminal status, last = %q", uploaded.Status)
	}

	searchReq, err := http.NewRequest(http.MethodGet, base+"/search?q=sample", nil)
	if err != nil {
		t.Fatalf("search request: %v", err)
	}
	searchReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	searchResp, err := client.Do(searchReq)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	defer searchResp.Body.Close()
	if searchResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(searchResp.Body)
		t.Fatalf("search status = %d body = %s", searchResp.StatusCode, string(body))
	}
}

func sampleFilePath(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return filepath.Join("internal", "extraction", "testdata", "sample.txt")
	}
	backendRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	return filepath.Join(backendRoot, "internal", "extraction", "testdata", "sample.txt")
}
