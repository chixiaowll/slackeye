package auth

import (
	"fmt"
	"os"
	"strings"

	"github.com/chixiaowll/slackctl/internal/slack"
)

// ResolveClient resolves a Slack API client from available credential sources.
// Priority: env vars → stored creds (selector match) → default workspace.
func ResolveClient(workspaceSelector string) (*slack.Client, *Workspace, error) {
	selector := strings.TrimSpace(workspaceSelector)

	// 1. Environment variables
	if token := strings.TrimSpace(os.Getenv("SLACK_TOKEN")); token != "" {
		auth := envAuth(token)
		wsURL := os.Getenv("SLACK_WORKSPACE_URL")
		return slack.NewClient(auth, wsURL), &Workspace{WorkspaceURL: wsURL, Auth: auth}, nil
	}

	// 2. Stored credentials with selector
	if selector != "" {
		// Try as full URL first
		if normalized, err := NormalizeURL(selector); err == nil {
			ws, err := ResolveWorkspaceForURL(normalized)
			if err != nil {
				return nil, nil, err
			}
			if ws != nil {
				return clientFor(ws)
			}
		}
		// Try fuzzy match
		ws, err := ResolveWorkspaceSelector(selector)
		if err != nil {
			return nil, nil, err
		}
		if ws != nil {
			return clientFor(ws)
		}
		return nil, nil, fmt.Errorf("no workspace matches selector %q", selector)
	}

	// 3. Default workspace
	ws, err := ResolveDefaultWorkspace()
	if err != nil {
		return nil, nil, err
	}
	if ws != nil {
		return clientFor(ws)
	}

	// 4. First run: nothing stored yet, so import from local apps.
	if err := AutoImport(); err != nil {
		return nil, nil, fmt.Errorf("no Slack credentials available (%v). Sign in to Slack Desktop or a browser, "+
			"or run \"slackctl auth add\", or set SLACK_TOKEN", err)
	}
	ws, err = ResolveDefaultWorkspace()
	if err != nil {
		return nil, nil, err
	}
	if ws == nil {
		return nil, nil, fmt.Errorf("auto-import found no usable workspace")
	}
	return clientFor(ws)
}

// autoImportOrder is the order sources are tried on first run.
var autoImportOrder = []slack.AuthSource{
	slack.SourceDesktop, slack.SourceChrome, slack.SourceBrave, slack.SourceFirefox,
}

// AutoImport imports credentials from the first local source that has a
// signed-in Slack session. Progress goes to stderr so stdout stays JSON.
func AutoImport() error {
	var failures []string
	for _, src := range autoImportOrder {
		workspaces, err := ImportFrom(src)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", src, err))
			continue
		}
		fmt.Fprintf(os.Stderr, "slackctl: imported %d workspace(s) from %s\n", len(workspaces), src)
		return nil
	}
	return fmt.Errorf("tried %s", strings.Join(failures, "; "))
}

// ResolveEnterpriseClient finds a stored workspace with an enterprise URL
// and returns a client for it. Used as fallback for APIs that require
// enterprise-level access (e.g. client.counts).
func ResolveEnterpriseClient() (*slack.Client, *Workspace, error) {
	creds, err := LoadCredentials()
	if err != nil {
		return nil, nil, err
	}
	for _, w := range creds.Workspaces {
		if IsEnterpriseURL(w.WorkspaceURL) {
			return clientFor(&w)
		}
	}
	return nil, nil, fmt.Errorf("no enterprise workspace found")
}

// clientFor builds a client for a stored workspace, refusing credentials
// that still hold an unreadable Keychain placeholder (agent-slack layout).
func clientFor(ws *Workspace) (*slack.Client, *Workspace, error) {
	if HasUnresolvedSecret(ws) {
		return nil, nil, fmt.Errorf("credentials for %s are stored in the macOS Keychain (service %q) by agent-slack and could not be read; "+
			"allow Keychain access, or re-import with \"slackctl auth import-desktop\"", ws.WorkspaceURL, keychainService)
	}
	c := slack.NewClient(ws.Auth, ws.WorkspaceURL)
	c.SetAuthRefresher(refresherFor(*ws))
	return c, ws, nil
}

func envAuth(token string) slack.Auth {
	if strings.HasPrefix(token, "xoxc-") {
		cookie := strings.TrimSpace(os.Getenv("SLACK_COOKIE_D"))
		if cookie == "" {
			cookie = strings.TrimSpace(os.Getenv("SLACK_COOKIE"))
		}
		return slack.Auth{
			Type:       slack.AuthBrowser,
			XoxcToken:  token,
			XoxdCookie: cookie,
		}
	}
	return slack.Auth{
		Type:  slack.AuthStandard,
		Token: token,
	}
}
