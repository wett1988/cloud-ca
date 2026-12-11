package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/wett1988/cloud-ca/internal/auth"
)

func (a *App) newAuthCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Check Cloud.ru authentication",
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "check",
			Short: "Verify that the IAM key can obtain a token",
			RunE:  a.runAuthCheck,
		},
		&cobra.Command{
			Use:   "whoami",
			Short: "Print the service account and project from the IAM token",
			RunE:  a.runAuthWhoami,
		},
	)
	return cmd
}

func (a *App) runAuthCheck(cmd *cobra.Command, _ []string) error {
	ctx := normalizeContext(cmd)
	settings, err := auth.Load(a.profile, a.flags)
	if err != nil {
		return fail(3, "%v", err)
	}
	tokens := auth.NewTokenSource(settings)
	token, err := tokens.Token(ctx)
	if err != nil {
		return fail(3, "%v", err)
	}
	claims, _ := auth.ParseClaims(token)
	if a.json {
		return printJSON(a.out, map[string]any{
			"status":    "ok",
			"profile":   settings.Profile,
			"projectId": claims.ProjectID,
			"username":  claims.Username,
			"expiresAt": formatExpiry(claims.ExpiresAt),
		})
	}
	fmt.Fprintln(a.out, "auth OK")
	if claims.ProjectID != "" {
		fmt.Fprintf(a.out, "project: %s\n", claims.ProjectID)
	}
	if claims.Username != "" {
		fmt.Fprintf(a.out, "account: %s\n", claims.Username)
	}
	if claims.ExpiresAt > 0 {
		fmt.Fprintf(a.out, "expires: %s\n", formatExpiry(claims.ExpiresAt))
	}
	return nil
}

func (a *App) runAuthWhoami(cmd *cobra.Command, _ []string) error {
	ctx := normalizeContext(cmd)
	settings, err := auth.Load(a.profile, a.flags)
	if err != nil {
		return fail(3, "%v", err)
	}
	tokens := auth.NewTokenSource(settings)
	token, err := tokens.Token(ctx)
	if err != nil {
		return fail(3, "%v", err)
	}
	claims, err := auth.ParseClaims(token)
	if err != nil {
		return fail(3, "%v", err)
	}
	if a.json {
		return printJSON(a.out, claims)
	}
	fmt.Fprintf(a.out, "profile:  %s\n", settings.Profile)
	fmt.Fprintf(a.out, "subject:  %s\n", claims.Subject)
	fmt.Fprintf(a.out, "username: %s\n", claims.Username)
	fmt.Fprintf(a.out, "type:     %s\n", claims.SubjectType)
	fmt.Fprintf(a.out, "project:  %s\n", claims.ProjectID)
	fmt.Fprintf(a.out, "expires:  %s\n", formatExpiry(claims.ExpiresAt))
	return nil
}

func formatExpiry(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}
