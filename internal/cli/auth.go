package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/chixiaowll/slackctl/internal/auth"
	"github.com/chixiaowll/slackctl/internal/slack"
	"github.com/spf13/cobra"
)

func newAuthCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Manage Slack authentication",
	}
	cmd.AddCommand(
		newAuthWhoamiCmd(),
		newAuthTestCmd(),
		newAuthAddCmd(),
		newAuthImportDesktopCmd(),
		newAuthImportChromeCmd(),
		newAuthImportBraveCmd(),
		newAuthImportFirefoxCmd(),
		newAuthParseCurlCmd(),
		newAuthSetDefaultCmd(),
		newAuthRemoveCmd(),
	)
	return cmd
}

func newAuthWhoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show configured workspaces and token sources",
		RunE: func(cmd *cobra.Command, args []string) error {
			creds, err := auth.LoadCredentials()
			if err != nil {
				return err
			}
			type sanitized struct {
				WorkspaceURL  string `json:"workspace_url"`
				WorkspaceName string `json:"workspace_name,omitempty"`
				AuthType      string `json:"auth_type"`
				Token         string `json:"token"`
			}
			var out struct {
				Default    string      `json:"default,omitempty"`
				Workspaces []sanitized `json:"workspaces"`
			}
			out.Default = creds.Default
			for _, w := range creds.Workspaces {
				s := sanitized{
					WorkspaceURL:  w.WorkspaceURL,
					WorkspaceName: w.WorkspaceName,
					AuthType:      string(w.Auth.Type),
				}
				if w.Auth.Type == slack.AuthStandard {
					s.Token = redact(w.Auth.Token)
				} else {
					s.Token = redact(w.Auth.XoxcToken)
				}
				out.Workspaces = append(out.Workspaces, s)
			}
			return printJSON(out)
		},
	}
}

func newAuthTestCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "test",
		Short: "Verify credentials (calls Slack auth.test)",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, _, err := auth.ResolveClient(workspaceFlag)
			if err != nil {
				return err
			}
			resp, err := client.API("auth.test", nil)
			if err != nil {
				return err
			}
			return printJSON(resp)
		},
	}
}

func newAuthAddCmd() *cobra.Command {
	var wsURL, token, xoxc, xoxd string
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add credentials (standard token or browser xoxc/xoxd)",
		RunE: func(cmd *cobra.Command, args []string) error {
			normalized, err := auth.NormalizeURL(wsURL)
			if err != nil {
				return fmt.Errorf("invalid workspace URL: %w", err)
			}
			ws := auth.Workspace{WorkspaceURL: normalized}
			if token != "" {
				ws.Auth = slack.Auth{Type: slack.AuthStandard, Token: token}
			} else if xoxc != "" && xoxd != "" {
				ws.Auth = slack.Auth{Type: slack.AuthBrowser, XoxcToken: xoxc, XoxdCookie: xoxd}
			} else {
				return fmt.Errorf("provide either --token or both --xoxc and --xoxd")
			}
			if err := auth.UpsertWorkspace(ws); err != nil {
				return err
			}
			fmt.Println("Saved credentials.")
			return nil
		},
	}
	cmd.Flags().StringVar(&wsURL, "workspace-url", "", "Workspace URL (required)")
	cmd.Flags().StringVar(&token, "token", "", "Standard Slack token (xoxb/xoxp)")
	cmd.Flags().StringVar(&xoxc, "xoxc", "", "Browser token (xoxc-...)")
	cmd.Flags().StringVar(&xoxd, "xoxd", "", "Browser cookie d (xoxd-...)")
	_ = cmd.MarkFlagRequired("workspace-url")
	return cmd
}

func newAuthSetDefaultCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-default <workspace-url>",
		Short: "Set the default workspace URL",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := auth.SetDefaultWorkspace(args[0]); err != nil {
				return err
			}
			fmt.Println("Default workspace updated.")
			return nil
		},
	}
}

func newAuthRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <workspace-url>",
		Short: "Remove a workspace from local config",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := auth.RemoveWorkspace(args[0]); err != nil {
				return err
			}
			fmt.Println("Removed workspace.")
			return nil
		},
	}
}

func newAuthImportDesktopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "import-desktop",
		Short: "Import xoxc token(s) + d cookie from Slack Desktop",
		RunE: func(cmd *cobra.Command, args []string) error {
			return importAndReport(slack.SourceDesktop, "Desktop")
		},
	}
}

func newAuthImportChromeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "import-chrome",
		Short: "Import xoxc/xoxd from Google Chrome (macOS/Linux/Windows)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return importAndReport(slack.SourceChrome, "Chrome")
		},
	}
}

func newAuthImportBraveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "import-brave",
		Short: "Import xoxc/xoxd from Brave Browser (macOS/Linux/Windows)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return importAndReport(slack.SourceBrave, "Brave")
		},
	}
}

func newAuthImportFirefoxCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "import-firefox",
		Short: "Import xoxc/xoxd from Firefox",
		RunE: func(cmd *cobra.Command, args []string) error {
			return importAndReport(slack.SourceFirefox, "Firefox")
		},
	}
}

func newAuthParseCurlCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "parse-curl",
		Short: "Extract xoxc/xoxd from a cURL command on stdin",
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := os.ReadFile("/dev/stdin")
			if err != nil {
				return err
			}
			parsed, err := auth.ParseSlackCurlCommand(string(data))
			if err != nil {
				return err
			}
			normalized, err := auth.NormalizeURL(parsed.WorkspaceURL)
			if err != nil {
				return err
			}
			if err := auth.UpsertWorkspace(auth.Workspace{
				WorkspaceURL: normalized,
				Auth: slack.Auth{
					Type:       slack.AuthBrowser,
					XoxcToken:  parsed.XoxcToken,
					XoxdCookie: parsed.XoxdCookie,
				},
			}); err != nil {
				return err
			}
			fmt.Printf("Imported tokens for %s.\n", normalized)
			return nil
		},
	}
}

func importAndReport(source slack.AuthSource, label string) error {
	workspaces, err := auth.ImportFrom(source)
	if err != nil {
		return err
	}
	fmt.Printf("Imported %d workspace token(s) from %s.\n", len(workspaces), label)
	return nil
}

func printJSON(v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func redact(s string) string {
	if len(s) <= 10 {
		return "***"
	}
	return s[:6] + "…" + s[len(s)-4:]
}
