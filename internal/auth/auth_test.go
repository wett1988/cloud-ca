package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenSourceCachesAndRefreshes(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/api/v1/auth/token" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["keyId"] != "key" || body["secret"] != "secret" {
			t.Fatalf("body = %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "token-value",
			"expires_in":   3600,
		})
	}))
	defer server.Close()

	tokens := &TokenSource{IAMURL: server.URL, KeyID: "key", KeySecret: "secret", HTTP: server.Client()}
	first, err := tokens.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := tokens.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first != "token-value" || second != "token-value" {
		t.Fatalf("tokens = %q %q", first, second)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, expected 1 (cached)", requests)
	}
	if _, err := tokens.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, expected 2 after refresh", requests)
	}
}

func TestLoadPrecedence(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("CLOUDRU_KEY_ID", "env-key")
	t.Setenv("CLOUDRU_KEY_SECRET", "env-secret")
	t.Setenv("CLOUDRU_PROJECT_ID", "11111111-1111-1111-1111-111111111111")
	t.Setenv("CLOUDRU_REGISTRY", "env.registry")
	t.Setenv("CLOUDRU_REPOSITORY", "env-repository")

	settings, err := Load("default", Flags{
		KeyID:     "flag-key",
		ProjectID: "22222222-2222-2222-2222-222222222222",
		Registry:  "flag.registry",
	})
	if err != nil {
		t.Fatal(err)
	}
	if settings.KeyID != "flag-key" {
		t.Fatalf("key ID = %q", settings.KeyID)
	}
	if settings.KeySecret != "env-secret" {
		t.Fatalf("key secret = %q", settings.KeySecret)
	}
	if settings.ProjectID != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("project = %q", settings.ProjectID)
	}
	if settings.Registry != "flag.registry" {
		t.Fatalf("registry = %q", settings.Registry)
	}
	if settings.Repository != "env-repository" {
		t.Fatalf("repository = %q", settings.Repository)
	}
}

func TestLoadRejectsInvalidProject(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("CLOUDRU_KEY_ID", "key")
	t.Setenv("CLOUDRU_KEY_SECRET", "secret")
	t.Setenv("CLOUDRU_PROJECT_ID", "not-a-uuid")
	if _, err := Load("default", Flags{}); err == nil {
		t.Fatal("expected invalid project ID error")
	}
}
