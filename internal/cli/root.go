// Package cli implements the cloud-ca command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/wett1988/cloud-ca/internal/api"
	"github.com/wett1988/cloud-ca/internal/auth"
	"github.com/wett1988/cloud-ca/internal/version"
)

// App holds persistent command state.
type App struct {
	flags   auth.Flags
	profile string
	json    bool
	verbose bool
	noColor bool
	out     io.Writer
	errOut  io.Writer
}

// ExitError carries a process exit code.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

func fail(code int, format string, args ...any) error {
	return &ExitError{Code: code, Err: fmt.Errorf(format, args...)}
}

// NewRootCmd builds the command tree.
func NewRootCmd() *cobra.Command {
	app := &App{out: os.Stdout, errOut: os.Stderr}
	root := &cobra.Command{
		Use:           "cloud-ca",
		Short:         "Deploy and manage Cloud.ru Container Apps",
		Long:          "cloud-ca applies a YAML manifest to Cloud.ru Container Apps: create, update, custom domains, logs and status.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&app.profile, "profile", "", "Cloud.ru credential profile (default $CLOUDRU_PROFILE or \"default\")")
	root.PersistentFlags().StringVar(&app.flags.ProjectID, "project-id", "", "Cloud.ru project UUID (default $CLOUDRU_PROJECT_ID)")
	root.PersistentFlags().StringVar(&app.flags.KeyID, "key-id", "", "IAM key ID (default $CLOUDRU_KEY_ID)")
	root.PersistentFlags().StringVar(&app.flags.KeySecret, "key-secret", "", "IAM key secret (default $CLOUDRU_KEY_SECRET)")
	root.PersistentFlags().StringVar(&app.flags.Registry, "registry", "", "Artifact Registry host (default $CLOUDRU_REGISTRY or profile)")
	root.PersistentFlags().StringVar(&app.flags.Repository, "repository", "", "Artifact Registry repository (default $CLOUDRU_REPOSITORY or profile)")
	root.PersistentFlags().BoolVar(&app.json, "json", false, "Print JSON")
	root.PersistentFlags().BoolVar(&app.verbose, "verbose", false, "Print extra details")
	root.PersistentFlags().BoolVar(&app.noColor, "no-color", false, "Disable color")

	root.AddCommand(
		app.newAuthCmd(),
		app.newAppCmd(),
		app.newCertCmd(),
		app.newRegistryCmd(),
		newVersionCmd(),
	)
	return root
}

// Execute runs the CLI.
func Execute() error {
	return NewRootCmd().Execute()
}

func (a *App) client(fallbackProjectID string) (*api.Client, auth.Settings, error) {
	settings, err := auth.Load(a.profile, a.flags)
	if err != nil {
		return nil, settings, fail(3, "%v", err)
	}
	projectID := settings.ProjectID
	if projectID == "" {
		projectID = fallbackProjectID
	}
	if projectID == "" {
		return nil, settings, fail(3, "project ID is required: use --project-id, CLOUDRU_PROJECT_ID, or spec.projectId")
	}
	tokens := auth.NewTokenSource(settings)
	client := api.New(projectID, tokens)
	client.UserAgent = "cloud-ca/" + version.Version
	return client, settings, nil
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the cloud-ca version",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), version.Version)
			return nil
		},
	}
}

// normalizeContext is a small helper for commands that need a context.
func normalizeContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// asExitError converts an error to an ExitError with a fallback code.
func asExitError(err error, fallback int) error {
	if err == nil {
		return nil
	}
	var exit *ExitError
	if errors.As(err, &exit) {
		return exit
	}
	return &ExitError{Code: fallback, Err: err}
}
