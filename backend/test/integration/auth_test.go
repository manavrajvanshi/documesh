//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestAuthFlow(t *testing.T) {
	env := Setup(t)

	pair := env.Register("auth-flow@example.com", "password123")
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Fatal("expected token pair from register")
	}

	resp := env.AuthGet("/users/me/plan", pair.AccessToken)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("plan status = %d body = %s", resp.StatusCode, string(body))
	}

	refreshBody, _ := json.Marshal(map[string]string{"refresh_token": pair.RefreshToken})
	refreshResp, err := http.Post(env.BaseURL()+"/auth/refresh", "application/json", bytes.NewReader(refreshBody))
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	defer refreshResp.Body.Close()
	if refreshResp.StatusCode != http.StatusOK {
		t.Fatalf("refresh status = %d", refreshResp.StatusCode)
	}

	badResp := env.AuthGet("/users/me/plan", "invalid-token")
	defer badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d, want 401", badResp.StatusCode)
	}
}
