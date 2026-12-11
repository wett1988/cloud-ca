package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/wett1988/cloud-ca/internal/api"
)

func (a *App) newCertCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cert",
		Short: "Look up Certificate Manager certificates",
	}
	cmd.AddCommand(
		a.newCertListCmd(),
		a.newCertGetCmd(),
	)
	return cmd
}

func (a *App) newCertListCmd() *cobra.Command {
	var name, domain string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List certificates",
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, _, err := a.client("")
			if err != nil {
				return asExitError(err, 3)
			}
			certs, err := client.ListCertificates(normalizeContext(cmd), name, domain)
			if err != nil {
				return applyError(err)
			}
			if a.json {
				return printJSON(a.out, certs)
			}
			printCertificates(a.out, certs)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Filter by certificate name")
	cmd.Flags().StringVar(&domain, "domain", "", "Filter by DNS name")
	return cmd
}

func (a *App) newCertGetCmd() *cobra.Command {
	var id, name, domain string
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Show one certificate",
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, _, err := a.client("")
			if err != nil {
				return asExitError(err, 3)
			}
			certs, err := client.ListCertificates(normalizeContext(cmd), name, domain)
			if err != nil {
				return applyError(err)
			}
			matches := filterCertificates(certs, id, name)
			if len(matches) == 0 {
				return fail(4, "certificate not found")
			}
			if len(matches) > 1 {
				return fail(4, "certificate is ambiguous; narrow by --name, --domain or --id")
			}
			if a.json {
				return printJSON(a.out, matches[0])
			}
			cert := matches[0]
			fmt.Fprintf(a.out, "id:      %s\n", cert.ID)
			fmt.Fprintf(a.out, "name:    %s\n", cert.Name)
			fmt.Fprintf(a.out, "status:  %s\n", cert.Status)
			fmt.Fprintf(a.out, "type:    %s\n", cert.Type)
			if len(cert.DNSNames) > 0 {
				fmt.Fprintf(a.out, "domains: %v\n", cert.DNSNames)
			}
			if cert.NotAfter != "" {
				fmt.Fprintf(a.out, "expires: %s\n", cert.NotAfter)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "Certificate ID")
	cmd.Flags().StringVar(&name, "name", "", "Certificate name")
	cmd.Flags().StringVar(&domain, "domain", "", "DNS name")
	return cmd
}

func filterCertificates(certs []api.Certificate, id, name string) []api.Certificate {
	out := make([]api.Certificate, 0, len(certs))
	for _, cert := range certs {
		if id != "" && cert.ID != id {
			continue
		}
		if name != "" && cert.Name != name {
			continue
		}
		out = append(out, cert)
	}
	return out
}
