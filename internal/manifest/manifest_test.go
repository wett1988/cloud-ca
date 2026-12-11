package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifest(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cloud-ca.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const validManifest = `
apiVersion: cloud-ca/v1
kind: ContainerApp
metadata:
  name: zpstat
spec:
  image: registry.example/zpstat:latest
  port: 8000
  scaling:
    min: 0
    max: 1
    idleTimeout: 120s
    requestTimeout: 60s
    rule:
      type: concurrency
      soft: 8
      hard: 0
  probe:
    liveness:
      http:
        path: /up
        port: 8000
      initialDelaySeconds: 10
      periodSeconds: 10
      timeoutSeconds: 3
      failureThreshold: 3
  env:
    APP_ENV: production
  secrets:
    APP_KEY: zpstat-app-key
  domains:
    - domain: zpstat.example.com
      certificateName: zpstat-example-com
`

func TestLoadValidManifest(t *testing.T) {
	m, err := Load(writeManifest(t, validManifest))
	if err != nil {
		t.Fatal(err)
	}
	if m.Metadata.Name != "zpstat" {
		t.Fatalf("name = %q", m.Metadata.Name)
	}
	if m.Port() != 8000 {
		t.Fatalf("port = %d", m.Port())
	}
	ruleType, soft, hard := m.ScalingRule()
	if ruleType != "concurrency" || soft != 8 || hard != 0 {
		t.Fatalf("rule = %s %d %d", ruleType, soft, hard)
	}
	if m.ContainerName() != "zpstat" {
		t.Fatalf("container name = %q", m.ContainerName())
	}
}

func TestDefaults(t *testing.T) {
	path := writeManifest(t, `
apiVersion: cloud-ca/v1
kind: ContainerApp
metadata:
  name: app
spec:
  image: registry.example/app:latest
`)
	m, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if m.Port() != 8080 {
		t.Fatalf("port = %d", m.Port())
	}
	if !m.IsPublic() {
		t.Fatal("expected public by default")
	}
	if m.CPU() != "0.1" || m.Memory() != "256Mi" {
		t.Fatalf("resources = %s/%s", m.CPU(), m.Memory())
	}
	if m.IdleTimeout() != "1800s" || m.RequestTimeout() != "600s" {
		t.Fatalf("timeouts = %s/%s", m.IdleTimeout(), m.RequestTimeout())
	}
	if m.ContainerName() != "app-app" {
		t.Fatalf("container name = %q", m.ContainerName())
	}
}

func TestInvalidName(t *testing.T) {
	_, err := Load(writeManifest(t, `
apiVersion: cloud-ca/v1
kind: ContainerApp
metadata:
  name: Bad_Name
spec:
  image: registry.example/app:latest
`))
	if err == nil || !strings.Contains(err.Error(), "metadata.name") {
		t.Fatalf("expected name error, got %v", err)
	}
}

func TestReservedPort(t *testing.T) {
	_, err := Load(writeManifest(t, `
apiVersion: cloud-ca/v1
kind: ContainerApp
metadata:
  name: test
spec:
  image: registry.example/app:latest
  port: 8008
`))
	if err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("expected reserved port error, got %v", err)
	}
}

func TestEnvSecretOverlap(t *testing.T) {
	_, err := Load(writeManifest(t, `
apiVersion: cloud-ca/v1
kind: ContainerApp
metadata:
  name: test
spec:
  image: registry.example/app:latest
  env:
    APP_KEY: plain
  secrets:
    APP_KEY: secret
`))
	if err == nil || !strings.Contains(err.Error(), "both env and secrets") {
		t.Fatalf("expected overlap error, got %v", err)
	}
}

func TestDomainNeedsCertificate(t *testing.T) {
	_, err := Load(writeManifest(t, `
apiVersion: cloud-ca/v1
kind: ContainerApp
metadata:
  name: test
spec:
  image: registry.example/app:latest
  domains:
    - domain: app.example.com
`))
	if err == nil || !strings.Contains(err.Error(), "certificateId or certificateName") {
		t.Fatalf("expected certificate error, got %v", err)
	}
}

func TestUnknownField(t *testing.T) {
	_, err := Load(writeManifest(t, `
apiVersion: cloud-ca/v1
kind: ContainerApp
metadata:
  name: test
spec:
  image: registry.example/app:latest
  unknownField: true
`))
	if err == nil {
		t.Fatal("expected unknown field error")
	}
}
