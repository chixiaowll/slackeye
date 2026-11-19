package auth

import (
	"os"
	"strings"
	"testing"

	"github.com/chixiaowll/slackctl/internal/slack"
)

// stubKeychain replaces the Keychain with an in-memory map and clears the
// per-process cache. It returns a restore func.
func stubKeychain(t *testing.T, items map[string]string) func() {
	t.Helper()
	orig := keychainLookup
	keychainLookup = func(account string) (string, bool) {
		v, ok := items[account]
		return v, ok
	}
	resetKeychainCache()
	return func() {
		keychainLookup = orig
		resetKeychainCache()
	}
}

func resetKeychainCache() {
	keychainMu.Lock()
	keychainCache = map[string]keychainEntry{}
	keychainMu.Unlock()
}

// agentSlackFile is the shape agent-slack writes on macOS: secrets moved to
// the Keychain, placeholders left in the file.
const agentSlackFile = `{
  "version": 1,
  "default": "https://myteam.slack.com",
  "workspaces": [
    {"workspace_url": "https://myteam.slack.com",
     "auth": {"auth_type": "browser", "xoxc_token": "__KEYCHAIN__", "xoxd_cookie": "__KEYCHAIN__"}},
    {"workspace_url": "https://bot.slack.com",
     "auth": {"auth_type": "standard", "token": "__KEYCHAIN__"}}
  ]
}`

func writeCredsFile(t *testing.T, content string) {
	t.Helper()
	if err := os.WriteFile(credentialsFile(), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadCredentials_HydratesKeychainPlaceholders(t *testing.T) {
	defer setupTestCredentials(t)()
	defer stubKeychain(t, map[string]string{
		"xoxc:https://myteam.slack.com": "xoxc-real",
		"xoxd":                          "xoxd-real",
		"token:https://bot.slack.com":   "xoxb-real",
	})()
	writeCredsFile(t, agentSlackFile)

	creds, err := LoadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	b := creds.Workspaces[0].Auth
	if b.XoxcToken != "xoxc-real" || b.XoxdCookie != "xoxd-real" {
		t.Errorf("browser auth not hydrated: %+v", b)
	}
	if got := creds.Workspaces[1].Auth.Token; got != "xoxb-real" {
		t.Errorf("standard token = %q, want xoxb-real", got)
	}
	for i := range creds.Workspaces {
		if HasUnresolvedSecret(&creds.Workspaces[i]) {
			t.Errorf("workspace %d still has a placeholder", i)
		}
	}
}

func TestSaveCredentials_KeepsKeychainSecretsOffDisk(t *testing.T) {
	defer setupTestCredentials(t)()
	defer stubKeychain(t, map[string]string{
		"xoxc:https://myteam.slack.com": "xoxc-real",
		"xoxd":                          "xoxd-real",
		"token:https://bot.slack.com":   "xoxb-real",
	})()
	writeCredsFile(t, agentSlackFile)

	// A load → modify → save round trip (what set-default does).
	if err := SetDefaultWorkspace("https://bot.slack.com"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(credentialsFile())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"xoxc-real", "xoxd-real", "xoxb-real"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("secret %q leaked to disk:\n%s", secret, data)
		}
	}
	if !strings.Contains(string(data), `"default": "https://bot.slack.com"`) {
		t.Errorf("default not updated:\n%s", data)
	}
}

func TestSaveCredentials_NewSecretWrittenInPlaintext(t *testing.T) {
	defer setupTestCredentials(t)()
	defer stubKeychain(t, map[string]string{"xoxd": "xoxd-old"})()

	// A freshly imported cookie differs from the stale Keychain copy, so it
	// must reach the file rather than be masked by the old placeholder.
	ws := Workspace{WorkspaceURL: "https://myteam.slack.com", Auth: slack.Auth{
		Type: slack.AuthBrowser, XoxcToken: "xoxc-new", XoxdCookie: "xoxd-new"}}
	if err := UpsertWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	creds, err := LoadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	if got := creds.Workspaces[0].Auth.XoxdCookie; got != "xoxd-new" {
		t.Errorf("xoxd = %q, want xoxd-new", got)
	}
}

func TestResolveClient_UnreadableKeychainGivesClearError(t *testing.T) {
	defer setupTestCredentials(t)()
	defer stubKeychain(t, nil)()
	t.Setenv("SLACK_TOKEN", "")
	writeCredsFile(t, agentSlackFile)

	_, _, err := ResolveClient("")
	if err == nil || !strings.Contains(err.Error(), "Keychain") {
		t.Fatalf("want Keychain error, got %v", err)
	}
}

func TestKeychainOrigin(t *testing.T) {
	cases := map[string]string{
		"https://myteam.slack.com/":         "https://myteam.slack.com",
		"https://myteam.slack.com/archives": "https://myteam.slack.com",
		"https://x.enterprise.slack.com":    "https://x.enterprise.slack.com",
	}
	for in, want := range cases {
		if got := keychainOrigin(in); got != want {
			t.Errorf("keychainOrigin(%q) = %q, want %q", in, got, want)
		}
	}
}
