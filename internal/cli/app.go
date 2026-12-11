package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/wett1988/cloud-ca/internal/api"
	"github.com/wett1988/cloud-ca/internal/apply"
	"github.com/wett1988/cloud-ca/internal/manifest"
)

func (a *App) newAppCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "app",
		Short: "Manage a Container Apps application",
	}
	cmd.AddCommand(
		a.newApplyCmd(),
		a.newStatusCmd(),
		a.newLogsCmd(),
		a.newStartCmd(),
		a.newStopCmd(),
		a.newDeleteCmd(),
		a.newDomainCmd(),
	)
	return cmd
}

func (a *App) newApplyCmd() *cobra.Command {
	var file, image string
	var dryRun, wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Create or update a container app from a manifest",
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := manifest.Load(file)
			if err != nil {
				return fail(2, "%v", err)
			}
			client, settings, err := a.client(m.Spec.ProjectID)
			if err != nil {
				return asExitError(err, 3)
			}
			result, err := apply.Run(normalizeContext(cmd), client, m, apply.Options{
				ProjectID: firstNonEmpty(settings.ProjectID, m.Spec.ProjectID),
				Image:     image,
				DryRun:    dryRun,
				Wait:      wait,
				Timeout:   timeout,
			})
			if err != nil {
				return applyError(err)
			}
			return a.printApplyResult(result)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	cmd.Flags().StringVar(&image, "image", "", "Override spec.image")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show changes without calling the API")
	cmd.Flags().BoolVar(&wait, "wait", true, "Wait until the container is running")
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Minute, "Wait timeout")
	return cmd
}

func (a *App) newStatusCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Print container status and settings",
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := manifest.Load(file)
			if err != nil {
				return fail(2, "%v", err)
			}
			client, _, err := a.client(m.Spec.ProjectID)
			if err != nil {
				return asExitError(err, 3)
			}
			current, err := client.GetContainer(normalizeContext(cmd), m.Metadata.Name)
			if err != nil {
				return applyError(err)
			}
			if a.json {
				return printJSON(a.out, current)
			}
			printStatus(a.out, current)
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	return cmd
}

func (a *App) newLogsCmd() *cobra.Command {
	var file string
	var system bool
	var tail int
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Print application or system logs",
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := manifest.Load(file)
			if err != nil {
				return fail(2, "%v", err)
			}
			client, _, err := a.client(m.Spec.ProjectID)
			if err != nil {
				return asExitError(err, 3)
			}
			logs, err := client.Logs(normalizeContext(cmd), m.Metadata.Name, system, tail)
			if err != nil {
				return applyError(err)
			}
			if a.json {
				return printJSON(a.out, logs)
			}
			printLogs(a.out, logs)
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	cmd.Flags().BoolVar(&system, "system", false, "Print platform system logs")
	cmd.Flags().IntVar(&tail, "tail", 100, "Number of lines")
	return cmd
}

func (a *App) newStartCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start a stopped container app",
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, client, err := a.manifestAndClient(file)
			if err != nil {
				return err
			}
			op, err := client.StartContainer(normalizeContext(cmd), m.Metadata.Name)
			if err != nil {
				return applyError(err)
			}
			return a.printOperation("started", op)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	return cmd
}

func (a *App) newStopCmd() *cobra.Command {
	var file string
	var yes bool
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop a container app",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !yes {
				return fail(2, "stopping the app takes it off the network; pass --yes to confirm")
			}
			m, client, err := a.manifestAndClient(file)
			if err != nil {
				return err
			}
			op, err := client.StopContainer(normalizeContext(cmd), m.Metadata.Name)
			if err != nil {
				return applyError(err)
			}
			return a.printOperation("stopped", op)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	cmd.Flags().BoolVar(&yes, "yes", false, "Confirm the operation")
	return cmd
}

func (a *App) newDeleteCmd() *cobra.Command {
	var file string
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a container app",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !yes {
				return fail(2, "deleting the app is permanent; pass --yes to confirm")
			}
			m, client, err := a.manifestAndClient(file)
			if err != nil {
				return err
			}
			op, err := client.DeleteContainer(normalizeContext(cmd), m.Metadata.Name)
			if err != nil {
				return applyError(err)
			}
			return a.printOperation("deleted", op)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	cmd.Flags().BoolVar(&yes, "yes", false, "Confirm the operation")
	return cmd
}

func (a *App) newDomainCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "domain",
		Short: "Manage custom domains",
	}
	cmd.AddCommand(
		a.newDomainAddCmd(),
		a.newDomainRemoveCmd(),
		a.newDomainListCmd(),
	)
	return cmd
}

func (a *App) newDomainAddCmd() *cobra.Command {
	var file, domain, certID, certName string
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Attach a custom domain",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if domain == "" {
				return fail(2, "--domain is required")
			}
			if certID == "" && certName == "" {
				return fail(2, "--certificate-id or --certificate-name is required")
			}
			m, client, err := a.manifestAndClient(file)
			if err != nil {
				return err
			}
			current, err := client.GetContainer(normalizeContext(cmd), m.Metadata.Name)
			if err != nil {
				return applyError(err)
			}
			domains := currentDomains(current)
			domains = upsertDomain(domains, manifest.Domain{
				Domain:          domain,
				CertificateID:   certID,
				CertificateName: certName,
			})
			return a.patchDomains(normalizeContext(cmd), client, m, current, domains)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	cmd.Flags().StringVar(&domain, "domain", "", "Domain FQDN")
	cmd.Flags().StringVar(&certID, "certificate-id", "", "Certificate Manager certificate ID")
	cmd.Flags().StringVar(&certName, "certificate-name", "", "Certificate Manager certificate name")
	return cmd
}

func (a *App) newDomainRemoveCmd() *cobra.Command {
	var file, domain string
	cmd := &cobra.Command{
		Use:   "remove",
		Short: "Remove a custom domain",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if domain == "" {
				return fail(2, "--domain is required")
			}
			m, client, err := a.manifestAndClient(file)
			if err != nil {
				return err
			}
			current, err := client.GetContainer(normalizeContext(cmd), m.Metadata.Name)
			if err != nil {
				return applyError(err)
			}
			domains := removeDomain(currentDomains(current), domain)
			return a.patchDomains(normalizeContext(cmd), client, m, current, domains)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	cmd.Flags().StringVar(&domain, "domain", "", "Domain FQDN")
	return cmd
}

func (a *App) newDomainListCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List custom domains",
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, client, err := a.manifestAndClient(file)
			if err != nil {
				return err
			}
			current, err := client.GetContainer(normalizeContext(cmd), m.Metadata.Name)
			if err != nil {
				return applyError(err)
			}
			domains := currentDomains(current)
			if a.json {
				return printJSON(a.out, domains)
			}
			for _, d := range domains {
				fmt.Fprintf(a.out, "%s  %s\n", d.Domain, d.CertificateID)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "cloud-ca.yaml", "YAML manifest")
	return cmd
}

func (a *App) manifestAndClient(file string) (*manifest.Manifest, *api.Client, error) {
	m, err := manifest.Load(file)
	if err != nil {
		return nil, nil, fail(2, "%v", err)
	}
	client, _, err := a.client(m.Spec.ProjectID)
	if err != nil {
		return nil, nil, asExitError(err, 3)
	}
	return m, client, nil
}

func (a *App) patchDomains(ctx context.Context, client *api.Client, m *manifest.Manifest, current map[string]any, domains []manifest.Domain) error {
	synthetic := &manifest.Manifest{
		APIVersion: manifest.APIVersion,
		Kind:       manifest.Kind,
		Metadata:   manifest.Metadata{Name: m.Metadata.Name},
		Spec:       manifest.Spec{Domains: domains},
	}
	if err := synthetic.Validate(); err != nil {
		return fail(2, "%v", err)
	}
	resolved, managed, err := apply.ResolveDomains(ctx, client, synthetic)
	if err != nil {
		return fail(4, "%v", err)
	}
	image := stringAt(firstContainer(current), "image")
	body, changes, err := apply.BuildPatchBody(synthetic, current, client.ProjectID, image, resolved, managed)
	if err != nil {
		return fail(2, "%v", err)
	}
	result := &apply.Result{Action: "update", Changes: changes, Body: body}
	if len(changes) == 0 {
		result.Action = "unchanged"
		result.Container = current
		return a.printApplyResult(result)
	}
	op, err := client.PatchContainer(ctx, m.Metadata.Name, body)
	if err != nil {
		return applyError(err)
	}
	result.OperationID = op
	container, err := client.WaitRunning(ctx, m.Metadata.Name, 5*time.Second)
	if err != nil {
		return applyError(err)
	}
	result.Container = container
	return a.printApplyResult(result)
}

func currentDomains(current map[string]any) []manifest.Domain {
	items := sliceAt(current, "configuration", "ingress", "customDomains")
	domains := make([]manifest.Domain, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		domains = append(domains, manifest.Domain{
			Domain:        stringAt(m, "domain"),
			CertificateID: stringAt(m, "certificateId"),
		})
	}
	return domains
}

func upsertDomain(domains []manifest.Domain, domain manifest.Domain) []manifest.Domain {
	out := make([]manifest.Domain, 0, len(domains)+1)
	for _, d := range domains {
		if d.Domain != domain.Domain {
			out = append(out, d)
		}
	}
	out = append(out, domain)
	return out
}

func removeDomain(domains []manifest.Domain, domain string) []manifest.Domain {
	out := make([]manifest.Domain, 0, len(domains))
	for _, d := range domains {
		if d.Domain != domain {
			out = append(out, d)
		}
	}
	return out
}

func (a *App) printOperation(action, operationID string) error {
	if a.json {
		return printJSON(a.out, map[string]any{"action": action, "operationId": operationID})
	}
	fmt.Fprintf(a.out, "%s (operation %s)\n", action, operationID)
	return nil
}

func applyError(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *api.APIError
	if errors.As(err, &apiErr) {
		return fail(4, "%v", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fail(5, "%v", err)
	}
	var exit *ExitError
	if errors.As(err, &exit) {
		return exit
	}
	return fail(2, "%v", err)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
