package auth

import (
	"context"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// agent-slack (the Node.js original) stores secrets in the macOS Keychain and
// leaves this placeholder in credentials.json. We read those entries so the
// shared credentials file keeps working, and write the placeholder back for
// secrets that are still in the Keychain so we never spill them to disk.
const (
	keychainPlaceholder = "__KEYCHAIN__"
	keychainService     = "agent-slack"
	keychainTimeout     = 3 * time.Second
)

// keychainLookup returns the secret for account, or ok=false when absent.
// It is a variable so tests can replace it.
var keychainLookup = securityFindGenericPassword

var (
	keychainMu    sync.Mutex
	keychainCache = map[string]keychainEntry{}
)

type keychainEntry struct {
	value string
	ok    bool
}

// keychainGet memoizes lookups for the life of the process: one command may
// load the credentials file several times, and each `security` call costs a
// process spawn (and possibly an access prompt).
func keychainGet(account string) (string, bool) {
	keychainMu.Lock()
	defer keychainMu.Unlock()
	if e, hit := keychainCache[account]; hit {
		return e.value, e.ok
	}
	v, ok := keychainLookup(account)
	keychainCache[account] = keychainEntry{value: v, ok: ok}
	return v, ok
}

func securityFindGenericPassword(account string) (string, bool) {
	if runtime.GOOS != "darwin" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), keychainTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "security", "find-generic-password",
		"-s", keychainService, "-a", account, "-w").Output()
	if err != nil {
		return "", false
	}
	v := strings.TrimSpace(string(out))
	return v, v != ""
}

// keychainOrigin mirrors agent-slack's normalizeWorkspaceUrl: scheme://host.
func keychainOrigin(workspaceURL string) string {
	u, err := url.Parse(workspaceURL)
	if err != nil || u.Host == "" {
		return strings.TrimRight(workspaceURL, "/")
	}
	return u.Scheme + "://" + u.Host
}

func xoxcAccount(workspaceURL string) string  { return "xoxc:" + keychainOrigin(workspaceURL) }
func tokenAccount(workspaceURL string) string { return "token:" + keychainOrigin(workspaceURL) }

const xoxdAccount = "xoxd"

// hydrateSecret resolves a placeholder from the Keychain. If the lookup
// fails the placeholder is kept so callers can report it clearly.
func hydrateSecret(value, account string) string {
	if value != keychainPlaceholder {
		return value
	}
	if v, ok := keychainGet(account); ok {
		return v
	}
	return value
}

// dehydrateSecret writes the placeholder back when the Keychain already
// holds this exact value, so saving never turns a Keychain secret into
// plaintext on disk.
func dehydrateSecret(value, account string) string {
	if value == "" || value == keychainPlaceholder {
		return value
	}
	if v, ok := keychainGet(account); ok && v == value {
		return keychainPlaceholder
	}
	return value
}

func hydrateWorkspace(w *Workspace) {
	a := &w.Auth
	a.Token = hydrateSecret(a.Token, tokenAccount(w.WorkspaceURL))
	a.XoxcToken = hydrateSecret(a.XoxcToken, xoxcAccount(w.WorkspaceURL))
	a.XoxdCookie = hydrateSecret(a.XoxdCookie, xoxdAccount)
}

func dehydrateWorkspace(w *Workspace) {
	a := &w.Auth
	a.Token = dehydrateSecret(a.Token, tokenAccount(w.WorkspaceURL))
	a.XoxcToken = dehydrateSecret(a.XoxcToken, xoxcAccount(w.WorkspaceURL))
	a.XoxdCookie = dehydrateSecret(a.XoxdCookie, xoxdAccount)
}

// HasUnresolvedSecret reports whether a workspace still carries a Keychain
// placeholder that could not be read.
func HasUnresolvedSecret(w *Workspace) bool {
	a := w.Auth
	return a.Token == keychainPlaceholder || a.XoxcToken == keychainPlaceholder ||
		a.XoxdCookie == keychainPlaceholder
}
