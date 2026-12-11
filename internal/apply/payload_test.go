package apply

import (
	"strings"
	"testing"

	"github.com/wett1988/cloud-ca/internal/manifest"
)

func testManifest() *manifest.Manifest {
	port := 8000
	public := true
	min := 0
	max := 1
	soft := 8
	hard := 0
	initial := 10
	period := 10
	timeout := 3
	failure := 3
	return &manifest.Manifest{
		APIVersion: manifest.APIVersion,
		Kind:       manifest.Kind,
		Metadata:   manifest.Metadata{Name: "zpstat", Description: "ZpStat"},
		Spec: manifest.Spec{
			Image:         "registry.example/zpstat:new",
			ContainerName: "zpstat-app",
			Port:          &port,
			Public:        &public,
			Resources:     &manifest.Resources{CPU: "0.1", Memory: "256Mi"},
			Scaling: &manifest.Scaling{
				Min:            &min,
				Max:            &max,
				IdleTimeout:    "120s",
				RequestTimeout: "60s",
				Rule:           &manifest.Rule{Type: "concurrency", Soft: &soft, Hard: &hard},
			},
			Probe: &manifest.Probe{Liveness: &manifest.Liveness{
				HTTP:                &manifest.HTTPProbe{Path: "/up", Port: &port, Scheme: "HTTP"},
				InitialDelaySeconds: &initial,
				PeriodSeconds:       &period,
				TimeoutSeconds:      &timeout,
				FailureThreshold:    &failure,
			}},
			Env: map[string]string{
				"APP_ENV": "production",
				"APP_URL": "https://zpstat.example.com",
			},
			Secrets: map[string]string{
				"APP_KEY": "zpstat-app-key",
			},
			Domains: []manifest.Domain{
				{Domain: "zpstat.example.com", CertificateID: "cert-1"},
			},
		},
	}
}

func TestBuildCreateBody(t *testing.T) {
	m := testManifest()
	domains := []map[string]any{{"domain": "zpstat.example.com", "certificateId": "cert-1"}}
	body := BuildCreateBody(m, "project-1", "registry.example/zpstat:new", domains, true)

	if body["projectId"] != "project-1" || body["name"] != "zpstat" {
		t.Fatalf("unexpected identity: %#v", body)
	}
	template := mapValue(body["template"])
	containers := sliceValue(template["containers"])
	container := mapValue(containers[0])
	if container["image"] != "registry.example/zpstat:new" {
		t.Fatalf("image = %v", container["image"])
	}
	if intValue(container["containerPort"]) != 8000 {
		t.Fatalf("port = %v", container["containerPort"])
	}
	if _, ok := container["livenessProbe"]; !ok {
		t.Fatal("expected liveness probe")
	}
	env := sortEnv(sliceValue(container["env"]))
	if len(env) != 3 {
		t.Fatalf("env length = %d", len(env))
	}
	if mapValue(env[0])["name"] != "APP_ENV" || mapValue(env[1])["name"] != "APP_KEY" || mapValue(env[2])["name"] != "APP_URL" {
		t.Fatalf("env order: %#v", env)
	}
	if mapValue(env[1])["type"] != "secret" {
		t.Fatalf("secret type = %v", mapValue(env[1])["type"])
	}
	ingress := mapValue(mapValue(body["configuration"])["ingress"])
	if _, ok := ingress["customDomains"]; !ok {
		t.Fatal("expected custom domains")
	}
}

func TestBuildPatchBody(t *testing.T) {
	m := testManifest()
	current := currentContainer()

	domains := []map[string]any{{"domain": "zpstat.example.com", "certificateId": "cert-1"}}
	body, changes, err := BuildPatchBody(m, current, "project-1", "registry.example/zpstat:new", domains, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) == 0 {
		t.Fatal("expected changes")
	}
	template := mapValue(body["template"])
	container := mapValue(sliceValue(template["containers"])[0])
	if container["image"] != "registry.example/zpstat:new" {
		t.Fatalf("image = %v", container["image"])
	}
	if container["unknownField"] != "keep-me" {
		t.Fatalf("unknown field lost: %#v", container)
	}
	config := mapValue(body["configuration"])
	if _, ok := config["privileged"]; ok {
		t.Fatal("privileged must not be sent in PATCH")
	}
	ingress := mapValue(config["ingress"])
	if _, ok := ingress["publicUri"]; ok {
		t.Fatal("publicUri must not be sent in PATCH")
	}
}

func TestBuildPatchBodyNoChanges(t *testing.T) {
	m := testManifest()
	current := currentContainer()
	domains := []map[string]any{{"domain": "zpstat.example.com", "certificateId": "cert-1"}}
	body, changes, err := BuildPatchBody(m, current, "project-1", "registry.example/zpstat:old", domains, true)
	if err != nil {
		t.Fatal(err)
	}
	_ = body
	if len(changes) != 0 {
		t.Fatalf("expected no changes, got %#v", changes)
	}
}

func TestBuildPatchBodyRejectsProbeChange(t *testing.T) {
	m := testManifest()
	path := "/health"
	m.Spec.Probe.Liveness.HTTP.Path = path
	current := currentContainer()
	_, _, err := BuildPatchBody(m, current, "project-1", "registry.example/zpstat:new", nil, false)
	if err == nil || !strings.Contains(err.Error(), "liveness probe") {
		t.Fatalf("expected probe error, got %v", err)
	}
}

func currentContainer() map[string]any {
	return map[string]any{
		"projectId":   "project-1",
		"id":          "container-1",
		"name":        "zpstat",
		"status":      "running",
		"description": "ZpStat",
		"configuration": map[string]any{
			"privileged": false,
			"ingress": map[string]any{
				"publiclyAccessible": true,
				"publicUri":          "zpstat.containerapps.ru",
				"internalUri":        "http://zpstat",
				"customDomains": []any{
					map[string]any{"domain": "zpstat.example.com", "certificateId": "cert-1"},
				},
			},
		},
		"template": map[string]any{
			"timeout":     "60s",
			"idleTimeout": "120s",
			"scaling": map[string]any{
				"minInstanceCount": float64(0),
				"maxInstanceCount": float64(1),
				"rule": map[string]any{
					"type":  "concurrency",
					"value": map[string]any{"soft": float64(8), "hard": float64(0)},
				},
			},
			"containers": []any{
				map[string]any{
					"name":          "zpstat-app",
					"image":         "registry.example/zpstat:old",
					"containerPort": float64(8000),
					"resources":     map[string]any{"cpu": "0.1", "memory": "256Mi"},
					"unknownField":  "keep-me",
					"env": []any{
						map[string]any{"name": "APP_URL", "value": "https://zpstat.example.com"},
						map[string]any{"name": "APP_ENV", "value": "production"},
						map[string]any{"name": "APP_KEY", "value": "zpstat-app-key", "type": "secret"},
					},
					"livenessProbe": map[string]any{
						"httpProbe":           map[string]any{"path": "/up", "port": float64(8000), "scheme": "HTTP"},
						"initialDelaySeconds": float64(10),
						"periodSeconds":       float64(10),
						"timeoutSeconds":      float64(3),
						"failureThreshold":    float64(3),
					},
				},
			},
		},
	}
}

func intValue(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}
