package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeTokens struct {
	value string
}

func (f *fakeTokens) Token(context.Context) (string, error) { return f.value, nil }
func (f *fakeTokens) Refresh(context.Context) (string, error) {
	return f.value, nil
}

func testClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	c := New("project-1", &fakeTokens{value: "token"})
	c.ContainersURL = server.URL
	c.CertificatesURL = server.URL
	c.HTTP = server.Client()
	return c, server
}

func TestGetContainer(t *testing.T) {
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/containers/zpstat" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("projectId") != "project-1" {
			t.Fatalf("projectId = %q", r.URL.Query().Get("projectId"))
		}
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "zpstat", "status": "running"})
	})
	defer server.Close()

	container, err := c.GetContainer(context.Background(), "zpstat")
	if err != nil {
		t.Fatal(err)
	}
	if container["name"] != "zpstat" {
		t.Fatalf("name = %v", container["name"])
	}
}

func TestGetContainerNotFound(t *testing.T) {
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
	})
	defer server.Close()

	_, err := c.GetContainer(context.Background(), "zpstat")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestCreateContainerAndError(t *testing.T) {
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/containers" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["name"] != "zpstat" {
			t.Fatalf("name = %v", body["name"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "op-1"})
	})
	defer server.Close()

	op, err := c.CreateContainer(context.Background(), map[string]any{"name": "zpstat"})
	if err != nil {
		t.Fatal(err)
	}
	if op != "op-1" {
		t.Fatalf("operation = %q", op)
	}
}

func TestAPIErrorWithViolations(t *testing.T) {
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{
			"code": 3,
			"message": "Invalid argument",
			"details": [{
				"@type": "type.googleapis.com/google.rpc.BadRequest",
				"fieldViolations": [{"field": "containers.0.name", "description": "bad name"}]
			}]
		}`))
	})
	defer server.Close()

	_, err := c.CreateContainer(context.Background(), map[string]any{})
	if err == nil {
		t.Fatal("expected error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected APIError, got %T", err)
	}
	if apiErr.Status != http.StatusBadRequest || len(apiErr.Violations) != 1 {
		t.Fatalf("unexpected APIError: %#v", apiErr)
	}
	if !strings.Contains(err.Error(), "containers.0.name") {
		t.Fatalf("error = %v", err)
	}
}

func TestLogs(t *testing.T) {
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/containers/zpstat/logs" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"timestamp": "2026-01-01T00:00:00Z", "level": "INFO", "message": "hello"}},
		})
	})
	defer server.Close()

	logs, err := c.Logs(context.Background(), "zpstat", false, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Message != "hello" {
		t.Fatalf("logs = %#v", logs)
	}
}

func TestCertificates(t *testing.T) {
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/certificate" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("dnsName") != "app.example.com" {
			t.Fatalf("dnsName = %q", r.URL.Query().Get("dnsName"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"certificates": []map[string]any{{
				"id":       "cert-1",
				"name":     "app-example-com",
				"status":   "ACTIVE",
				"dnsNames": []string{"app.example.com"},
			}},
		})
	})
	defer server.Close()

	certs, err := c.ListCertificates(context.Background(), "", "app.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(certs) != 1 || certs[0].ID != "cert-1" {
		t.Fatalf("certs = %#v", certs)
	}
}
