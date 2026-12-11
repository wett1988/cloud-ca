// Package apply turns a manifest into Container Apps API requests and applies
// them idempotently.
package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/wett1988/cloud-ca/internal/api"
	"github.com/wett1988/cloud-ca/internal/manifest"
)

// CertificateResolver looks up Certificate Manager certificates.
type CertificateResolver interface {
	ListCertificates(ctx context.Context, name, dnsName string) ([]api.Certificate, error)
}

// Change is one field difference between current and desired state.
type Change struct {
	Path string `json:"path"`
	Old  any    `json:"old,omitempty"`
	New  any    `json:"new,omitempty"`
}

// ResolveDomains turns certificate names into certificate IDs.
func ResolveDomains(ctx context.Context, resolver CertificateResolver, m *manifest.Manifest) ([]map[string]any, bool, error) {
	if m.Spec.Domains == nil {
		return nil, false, nil
	}
	out := make([]map[string]any, 0, len(m.Spec.Domains))
	for _, domain := range m.Spec.Domains {
		certID := domain.CertificateID
		if certID == "" {
			certs, err := resolver.ListCertificates(ctx, domain.CertificateName, domain.Domain)
			if err != nil {
				return nil, false, fmt.Errorf("look up certificate for %s: %w", domain.Domain, err)
			}
			var matches []api.Certificate
			for _, cert := range certs {
				if cert.Name == domain.CertificateName {
					matches = append(matches, cert)
				}
			}
			if len(matches) == 0 {
				for _, cert := range certs {
					for _, dns := range cert.DNSNames {
						if strings.EqualFold(dns, domain.Domain) {
							matches = append(matches, cert)
						}
					}
				}
			}
			if len(matches) == 0 {
				return nil, false, fmt.Errorf("certificate %q for %s not found", domain.CertificateName, domain.Domain)
			}
			if len(matches) > 1 {
				return nil, false, fmt.Errorf("certificate name %q is ambiguous; set certificateId for %s", domain.CertificateName, domain.Domain)
			}
			certID = matches[0].ID
		}
		out = append(out, map[string]any{
			"domain":        domain.Domain,
			"certificateId": certID,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return stringValue(out[i]["domain"]) < stringValue(out[j]["domain"])
	})
	return out, true, nil
}

// BuildCreateBody builds a full POST /v2/containers body.
func BuildCreateBody(m *manifest.Manifest, projectID, image string, domains []map[string]any, domainsManaged bool) map[string]any {
	container := map[string]any{
		"name":          m.ContainerName(),
		"image":         image,
		"resources":     map[string]any{"cpu": m.CPU(), "memory": m.Memory()},
		"containerPort": m.Port(),
	}
	if env, managed := buildEnv(m); managed {
		container["env"] = env
	}
	if m.Spec.Command != nil {
		container["command"] = m.Spec.Command
	}
	if m.Spec.Args != nil {
		container["args"] = m.Spec.Args
	}
	if probe := buildProbe(m); probe != nil {
		container["livenessProbe"] = probe
	}

	ruleType, soft, hard := m.ScalingRule()
	body := map[string]any{
		"projectId": projectID,
		"name":      m.Metadata.Name,
		"configuration": map[string]any{
			"ingress": map[string]any{
				"publiclyAccessible": m.IsPublic(),
			},
			"privileged": m.Spec.Privileged != nil && *m.Spec.Privileged,
		},
		"template": map[string]any{
			"timeout":     m.RequestTimeout(),
			"idleTimeout": m.IdleTimeout(),
			"scaling": map[string]any{
				"minInstanceCount": m.MinInstances(),
				"maxInstanceCount": m.MaxInstances(),
				"rule": map[string]any{
					"type":  ruleType,
					"value": map[string]any{"soft": soft, "hard": hard},
				},
			},
			"containers": []any{container},
		},
	}
	if m.Metadata.Description != "" {
		body["description"] = m.Metadata.Description
	}
	if domainsManaged {
		body["configuration"].(map[string]any)["ingress"].(map[string]any)["customDomains"] = domains
	}
	return body
}

// BuildPatchBody merges desired changes into the current container and
// returns the PATCH body plus the list of changes.
func BuildPatchBody(m *manifest.Manifest, current map[string]any, projectID, image string, domains []map[string]any, domainsManaged bool) (map[string]any, []Change, error) {
	body, err := sanitizeCurrent(current, projectID)
	if err != nil {
		return nil, nil, err
	}
	var changes []Change

	config := mapValue(body["configuration"])
	ingress := mapValue(config["ingress"])
	template := mapValue(body["template"])
	containers := sliceValue(template["containers"])
	if len(containers) == 0 {
		return nil, nil, errors.New("current container has no containers in template")
	}
	container := mapValue(containers[0])
	currentName := stringValue(container["name"])

	if m.Spec.Privileged != nil {
		currentPriv := boolValue(config["privileged"])
		if *m.Spec.Privileged != currentPriv {
			return nil, nil, errors.New("privileged can only be set when the container is created; delete and recreate it to change privileged mode")
		}
	}
	if m.Spec.ContainerName != "" && m.Spec.ContainerName != currentName {
		return nil, nil, fmt.Errorf("container name is %q; changing it requires recreating the container", currentName)
	}

	if m.Spec.Public != nil {
		setChanged(&changes, "configuration.ingress.publiclyAccessible", ingress, "publiclyAccessible", m.IsPublic())
	}
	if domainsManaged {
		sorted := sortDomains(toAnySlice(domains))
		oldSorted := sortDomains(sliceValue(ingress["customDomains"]))
		if !equalJSON(oldSorted, sorted) {
			changes = append(changes, Change{
				Path: "configuration.ingress.customDomains",
				Old:  oldSorted,
				New:  sorted,
			})
		}
		ingress["customDomains"] = sorted
	}

	if m.Metadata.Description != "" {
		setChanged(&changes, "description", body, "description", m.Metadata.Description)
	}

	if m.Spec.Scaling != nil {
		if m.Spec.Scaling.RequestTimeout != "" {
			setChanged(&changes, "template.timeout", template, "timeout", m.RequestTimeout())
		}
		if m.Spec.Scaling.IdleTimeout != "" {
			setChanged(&changes, "template.idleTimeout", template, "idleTimeout", m.IdleTimeout())
		}
		scaling := mapValue(template["scaling"])
		if m.Spec.Scaling.Min != nil {
			setChanged(&changes, "template.scaling.minInstanceCount", scaling, "minInstanceCount", *m.Spec.Scaling.Min)
		}
		if m.Spec.Scaling.Max != nil {
			setChanged(&changes, "template.scaling.maxInstanceCount", scaling, "maxInstanceCount", *m.Spec.Scaling.Max)
		}
		if m.Spec.Scaling.Rule != nil {
			ruleType, soft, hard := m.ScalingRule()
			rule := map[string]any{
				"type":  ruleType,
				"value": map[string]any{"soft": soft, "hard": hard},
			}
			setChanged(&changes, "template.scaling.rule", scaling, "rule", rule)
		}
		template["scaling"] = scaling
	}

	if m.Spec.Port != nil {
		setChanged(&changes, "template.containers[0].containerPort", container, "containerPort", *m.Spec.Port)
	}
	if m.Spec.Resources != nil {
		setChanged(&changes, "template.containers[0].resources", container, "resources", map[string]any{
			"cpu":    m.Spec.Resources.CPU,
			"memory": m.Spec.Resources.Memory,
		})
	}
	if env, managed := buildEnv(m); managed {
		oldEnv := sortEnv(sliceValue(container["env"]))
		if !equalJSON(oldEnv, env) {
			// Never put env values in a change: the current values may be
			// plain-text secrets that have not been moved to Secret Management yet.
			changes = append(changes, Change{
				Path: "template.containers[0].env",
				Old:  envSummary(oldEnv),
				New:  envSummary(env),
			})
		}
		container["env"] = env
	}
	if m.Spec.Command != nil {
		setChanged(&changes, "template.containers[0].command", container, "command", m.Spec.Command)
	}
	if m.Spec.Args != nil {
		setChanged(&changes, "template.containers[0].args", container, "args", m.Spec.Args)
	}
	if probe := buildProbe(m); probe != nil {
		oldProbe := normalizeProbe(container["livenessProbe"])
		if !equalJSON(oldProbe, normalizeProbe(probe)) {
			return nil, nil, errors.New("liveness probe cannot be changed after the container is created; delete and recreate the container to change it")
		}
	}

	setChanged(&changes, "template.containers[0].image", container, "image", image)

	containers[0] = container
	template["containers"] = containers
	config["ingress"] = ingress
	body["configuration"] = config
	body["template"] = template
	return body, changes, nil
}

func sanitizeCurrent(current map[string]any, projectID string) (map[string]any, error) {
	copied := deepCopy(current)
	config := mapValue(copied["configuration"])
	delete(config, "privileged")
	ingress := mapValue(config["ingress"])
	delete(ingress, "publicUri")
	delete(ingress, "internalUri")
	delete(ingress, "additionalPortMappings")
	config["ingress"] = ingress
	template := mapValue(copied["template"])
	if len(sliceValue(template["containers"])) == 0 {
		return nil, errors.New("current container has no containers in template")
	}
	body := map[string]any{
		"projectId":     projectID,
		"configuration": config,
		"template":      template,
	}
	if description, ok := copied["description"]; ok {
		body["description"] = description
	}
	return body, nil
}

func buildEnv(m *manifest.Manifest) ([]any, bool) {
	if m.Spec.Env == nil && m.Spec.Secrets == nil {
		return nil, false
	}
	names := make([]string, 0, len(m.Spec.Env)+len(m.Spec.Secrets))
	for name := range m.Spec.Env {
		names = append(names, name)
	}
	for name := range m.Spec.Secrets {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]any, 0, len(names))
	for _, name := range names {
		if secret, ok := m.Spec.Secrets[name]; ok {
			out = append(out, map[string]any{
				"name":  name,
				"value": secret,
				"type":  "secret",
			})
			continue
		}
		out = append(out, map[string]any{
			"name":  name,
			"value": m.Spec.Env[name],
		})
	}
	return out, true
}

func buildProbe(m *manifest.Manifest) map[string]any {
	if m.Spec.Probe == nil || m.Spec.Probe.Liveness == nil || m.Spec.Probe.Liveness.HTTP == nil {
		return nil
	}
	l := m.Spec.Probe.Liveness
	port := m.Port()
	if l.HTTP.Port != nil {
		port = *l.HTTP.Port
	}
	scheme := l.HTTP.Scheme
	if scheme == "" {
		scheme = "HTTP"
	}
	probe := map[string]any{
		"httpProbe": map[string]any{
			"path":   l.HTTP.Path,
			"port":   port,
			"scheme": strings.ToUpper(scheme),
		},
	}
	if l.InitialDelaySeconds != nil {
		probe["initialDelaySeconds"] = *l.InitialDelaySeconds
	}
	if l.PeriodSeconds != nil {
		probe["periodSeconds"] = *l.PeriodSeconds
	}
	if l.TimeoutSeconds != nil {
		probe["timeoutSeconds"] = *l.TimeoutSeconds
	}
	if l.FailureThreshold != nil {
		probe["failureThreshold"] = *l.FailureThreshold
	}
	return probe
}

func normalizeProbe(value any) any {
	probe, ok := value.(map[string]any)
	if !ok {
		return value
	}
	copied := deepCopy(probe)
	if httpProbe, ok := copied["httpProbe"].(map[string]any); ok {
		if host, ok := httpProbe["host"].(string); ok && host == "" {
			delete(httpProbe, "host")
		}
	}
	return copied
}

func setChanged(changes *[]Change, path string, target map[string]any, key string, value any) {
	old, exists := target[key]
	if exists && equalJSON(old, value) {
		return
	}
	*changes = append(*changes, Change{Path: path, Old: old, New: value})
	target[key] = value
}

func equalJSON(a, b any) bool {
	left, errA := json.Marshal(a)
	right, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(left) == string(right)
}

func deepCopy(value map[string]any) map[string]any {
	data, _ := json.Marshal(value)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return out
}

func mapValue(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func sliceValue(v any) []any {
	if items, ok := v.([]any); ok {
		return items
	}
	return nil
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func boolValue(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func toAnySlice(values []map[string]any) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func sortDomains(domains []any) []any {
	out := make([]any, 0, len(domains))
	for _, item := range domains {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return stringValue(mapValue(out[i])["domain"]) < stringValue(mapValue(out[j])["domain"])
	})
	return out
}

func sortEnv(env []any) []any {
	out := make([]any, 0, len(env))
	for _, item := range env {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return stringValue(mapValue(out[i])["name"]) < stringValue(mapValue(out[j])["name"])
	})
	return out
}

func envSummary(env []any) []string {
	out := make([]string, 0, len(env))
	for _, item := range env {
		m := mapValue(item)
		name := stringValue(m["name"])
		if name == "" {
			continue
		}
		if stringValue(m["type"]) == "secret" {
			name += " (secret)"
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
