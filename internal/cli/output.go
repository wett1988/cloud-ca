package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/wett1988/cloud-ca/internal/api"
	"github.com/wett1988/cloud-ca/internal/apply"
)

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a *App) printApplyResult(result *apply.Result) error {
	if a.json {
		return printJSON(a.out, result)
	}
	switch result.Action {
	case "unchanged":
		fmt.Fprintln(a.out, "no changes")
		return nil
	case "dry-run-create":
		fmt.Fprintln(a.out, "would create:")
		return printJSON(a.out, result.Body)
	case "dry-run-update":
		if len(result.Changes) == 0 {
			fmt.Fprintln(a.out, "no changes")
			return nil
		}
		fmt.Fprintln(a.out, "would update:")
		printChanges(a.out, result.Changes)
		if a.verbose {
			fmt.Fprintln(a.out, "request body:")
			return printJSON(a.out, result.Body)
		}
		return nil
	}

	if result.Action == "create" {
		fmt.Fprintln(a.out, "created")
	} else {
		fmt.Fprintln(a.out, "updated")
	}
	if len(result.Changes) > 0 {
		printChanges(a.out, result.Changes)
	}
	if result.OperationID != "" && result.Container == nil {
		fmt.Fprintf(a.out, "operation: %s\n", result.OperationID)
	}
	if result.Container != nil {
		printContainerSummary(a.out, result.Container)
	}
	return nil
}

func printChanges(w io.Writer, changes []apply.Change) {
	for _, change := range changes {
		fmt.Fprintf(w, "  ~ %s: %s -> %s\n", change.Path, display(change.Old), display(change.New))
	}
}

func display(v any) string {
	if v == nil {
		return "<empty>"
	}
	if s, ok := v.(string); ok {
		if s == "" {
			return "<empty>"
		}
		return s
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return truncate(string(data), 200)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func printContainerSummary(w io.Writer, container map[string]any) {
	name := stringAt(container, "name")
	status := stringAt(container, "status")
	public := publicURL(stringAt(container, "configuration", "ingress", "publicUri"))
	fmt.Fprintf(w, "container: %s\n", name)
	fmt.Fprintf(w, "status:    %s\n", status)
	if public != "" {
		fmt.Fprintf(w, "url:       %s\n", public)
	}
}

func statusView(container map[string]any) map[string]any {
	domainValues := sliceAt(container, "configuration", "ingress", "customDomains")
	domains := make([]string, 0, len(domainValues))
	for _, item := range domainValues {
		if m, ok := item.(map[string]any); ok {
			domains = append(domains, stringAt(m, "domain"))
		}
	}
	containerMap := firstContainer(container)
	return map[string]any{
		"name":          stringAt(container, "name"),
		"status":        stringAt(container, "status"),
		"publicUrl":     publicURL(stringAt(container, "configuration", "ingress", "publicUri")),
		"customDomains": domains,
		"image":         stringAt(containerMap, "image"),
		"cpu":           stringAt(containerMap, "resources", "cpu"),
		"memory":        stringAt(containerMap, "resources", "memory"),
		"minInstances":  intAt(container, "template", "scaling", "minInstanceCount"),
		"maxInstances":  intAt(container, "template", "scaling", "maxInstanceCount"),
		"idleTimeout":   stringAt(container, "template", "idleTimeout"),
		"timeout":       stringAt(container, "template", "timeout"),
	}
}

func printStatus(w io.Writer, container map[string]any) {
	view := statusView(container)
	fmt.Fprintf(w, "name:          %s\n", view["name"])
	fmt.Fprintf(w, "status:        %s\n", view["status"])
	fmt.Fprintf(w, "url:           %s\n", view["publicUrl"])
	if domains := view["customDomains"].([]string); len(domains) > 0 {
		fmt.Fprintf(w, "domains:       %s\n", strings.Join(domains, ", "))
	}
	fmt.Fprintf(w, "image:         %s\n", view["image"])
	fmt.Fprintf(w, "cpu/memory:    %s / %s\n", view["cpu"], view["memory"])
	fmt.Fprintf(w, "instances:     %v..%v\n", view["minInstances"], view["maxInstances"])
	fmt.Fprintf(w, "idle timeout:  %s\n", view["idleTimeout"])
	fmt.Fprintf(w, "req timeout:   %s\n", view["timeout"])
}

func printLogs(w io.Writer, logs []api.LogLine) {
	for _, line := range logs {
		ts := line.Timestamp
		if ts == "" {
			ts = line.LastTimestamp
		}
		level := line.Level
		if level == "" {
			level = line.Reason
		}
		message := line.Message
		if strings.TrimSpace(message) == "" {
			message = line.EventType
		}
		fmt.Fprintf(w, "%s %s %s\n", ts, level, message)
	}
}

func printCertificates(w io.Writer, certs []api.Certificate) {
	for _, cert := range certs {
		fmt.Fprintf(w, "%s  %-30s %-10s %s\n", cert.ID, cert.Name, cert.Status, strings.Join(cert.DNSNames, ","))
	}
}

func publicURL(value string) string {
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return value
	}
	return "https://" + value
}

func firstContainer(container map[string]any) map[string]any {
	containers := sliceAt(container, "template", "containers")
	if len(containers) == 0 {
		return map[string]any{}
	}
	if m, ok := containers[0].(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func stringAt(root map[string]any, path ...string) string {
	value, ok := at(root, path...)
	if !ok {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func intAt(root map[string]any, path ...string) int {
	value, ok := at(root, path...)
	if !ok {
		return 0
	}
	switch n := value.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

func sliceAt(root map[string]any, path ...string) []any {
	value, ok := at(root, path...)
	if !ok {
		return nil
	}
	if items, ok := value.([]any); ok {
		return items
	}
	return nil
}

func at(root map[string]any, path ...string) (any, bool) {
	var current any = root
	for _, key := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = m[key]
		if !ok {
			return nil, false
		}
	}
	return current, true
}
