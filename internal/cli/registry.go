package cli

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/wett1988/cloud-ca/internal/auth"
)

func (a *App) newRegistryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "registry",
		Short: "Artifact Registry helpers for build/push",
	}
	cmd.AddCommand(
		a.newRegistryLoginCmd(),
		a.newRegistryImageCmd(),
	)
	return cmd
}

func (a *App) newRegistryLoginCmd() *cobra.Command {
	var engine string
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log the container engine in to Artifact Registry",
		RunE: func(cmd *cobra.Command, _ []string) error {
			settings, err := auth.Load(a.profile, a.flags)
			if err != nil {
				return fail(3, "%v", err)
			}
			if settings.Registry == "" {
				return fail(3, "registry is required: set registry in ~/.config/cloud-ca/config.yaml, $CLOUDRU_REGISTRY, or --registry")
			}
			if _, err := exec.LookPath(engine); err != nil {
				return fail(2, "container engine %q not found in PATH", engine)
			}
			args := []string{"login", settings.Registry, "-u", settings.KeyID, "--password-stdin"}
			login := exec.CommandContext(normalizeContext(cmd), engine, args...)
			login.Stdin = strings.NewReader(settings.KeySecret)
			login.Stdout = a.out
			login.Stderr = a.errOut
			if err := login.Run(); err != nil {
				return fail(4, "%s login failed: %v", engine, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&engine, "engine", "podman", "Container engine: podman or docker")
	return cmd
}

func (a *App) newRegistryImageCmd() *cobra.Command {
	var tag string
	cmd := &cobra.Command{
		Use:   "image",
		Short: "Print the full image URI from the registry and repository",
		RunE: func(cmd *cobra.Command, _ []string) error {
			settings, err := auth.Load(a.profile, a.flags)
			if err != nil {
				return fail(3, "%v", err)
			}
			if settings.Registry == "" {
				return fail(3, "registry is required: set registry in ~/.config/cloud-ca/config.yaml, $CLOUDRU_REGISTRY, or --registry")
			}
			if settings.Repository == "" {
				return fail(3, "repository is required: set repository in ~/.config/cloud-ca/config.yaml, $CLOUDRU_REPOSITORY, or --repository")
			}
			if tag == "" {
				return fail(2, "--tag is required")
			}
			fmt.Fprintf(a.out, "%s/%s:%s\n", settings.Registry, settings.Repository, tag)
			return nil
		},
	}
	cmd.Flags().StringVar(&tag, "tag", "", "Image tag")
	return cmd
}
