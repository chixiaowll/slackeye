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

	return nil, nil, fmt.Errorf("no Slack credentials available. Run \"slackctl auth add\" or set SLACK_TOKEN")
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
	return slack.NewClient(ws.Auth, ws.WorkspaceURL), ws, nil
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
