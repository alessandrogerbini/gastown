package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/steveyegge/gastown/internal/anthropic"
	"github.com/steveyegge/gastown/internal/workspace"
)

var (
	anthropicProbeJSON    bool
	anthropicProbeTimeout time.Duration
)

var anthropicCmd = &cobra.Command{
	Use:   "anthropic",
	Short: "Broker Anthropic API access using the town's active credential",
}

var anthropicProbeCmd = &cobra.Command{
	Use:   "probe",
	Short: "Probe the Anthropic API and report status",
	Long: `Issue a minimum-cost request to the Anthropic API using the active
credential (Keychain OAuth, .credentials.json, or env fallback) and return
the resulting status + rate-limit headers. The raw credential is never echoed.

Exit codes:
  0  probe succeeded
  2  credential rejected (HTTP 401)
  3  no credential available
  4  network or other error`,
	RunE: runAnthropicProbe,
}

var anthropicWhoamiCmd = &cobra.Command{
	Use:   "whoami",
	Short: "Report which credential source would be used (no API call)",
	RunE:  runAnthropicWhoami,
}

func init() {
	anthropicProbeCmd.Flags().BoolVar(&anthropicProbeJSON, "json", true, "Emit structured JSON output")
	anthropicProbeCmd.Flags().DurationVar(&anthropicProbeTimeout, "timeout", 10*time.Second, "HTTP timeout")

	anthropicCmd.AddCommand(anthropicProbeCmd)
	anthropicCmd.AddCommand(anthropicWhoamiCmd)
	rootCmd.AddCommand(anthropicCmd)
}

func runAnthropicProbe(cmd *cobra.Command, args []string) error {
	townRoot, _ := workspace.FindFromCwd()
	cred, err := anthropic.ResolveCredential(townRoot)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "no credential: set ANTHROPIC_API_KEY or configure a gt account")
		os.Exit(3)
	}

	url := os.Getenv("GT_ANTHROPIC_PROBE_URL")
	if url == "" {
		url = "https://api.anthropic.com/v1/messages"
	}

	ctx, cancel := context.WithTimeout(context.Background(), anthropicProbeTimeout)
	defer cancel()

	res, err := probeWith(ctx, url, cred)
	if err == anthropic.ErrCredentialRejected {
		fmt.Fprintln(cmd.ErrOrStderr(), "credential rejected (HTTP 401). Rotate or re-authenticate.")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "probe failed:", err)
		os.Exit(4)
	}

	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}

func runAnthropicWhoami(cmd *cobra.Command, args []string) error {
	townRoot, _ := workspace.FindFromCwd()
	cred, err := anthropic.ResolveCredential(townRoot)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "no credential available")
		os.Exit(3)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "source=%s header=%s token_len=%d expires_at=%d\n",
		cred.Source, cred.HeaderKey, len(cred.Token), cred.ExpiresAt)
	return nil
}

func probeWith(ctx context.Context, url string, c *anthropic.Credential) (*anthropic.ProbeResult, error) {
	return anthropic.ProbeAt(ctx, url, c, anthropicProbeTimeout)
}
