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

func stubExtract(t *testing.T, f func(slack.AuthSource) (string, []BrowserTeam, error)) {
	t.Helper()
	orig := extractFrom
	extractFrom = f
	t.Cleanup(func() { extractFrom = orig })
}

func TestResolveClient_FirstRunAutoImports(t *testing.T) {
	defer setupTestCredentials(t)()
	t.Setenv("SLACK_TOKEN", "")
	var tried []slack.AuthSource
	stubExtract(t, func(src slack.AuthSource) (string, []BrowserTeam, error) {
		tried = append(tried, src)
		if src != slack.SourceChrome {
			return "", nil, os.ErrNotExist
		}
		return "xoxd-%2Bc", []BrowserTeam{{URL: "https://myteam.slack.com", Name: "My Team", Token: "xoxc-1"}}, nil
	})

	c, ws, err := ResolveClient("")
	if err != nil || c == nil {
		t.Fatalf("ResolveClient: %v", err)
	}
	if ws.WorkspaceURL != "https://myteam.slack.com" || ws.Auth.Source != slack.SourceChrome {
		t.Errorf("ws = %+v", ws)
	}
	if ws.Auth.XoxdCookie != "xoxd-+c" {
		t.Errorf("cookie not decoded: %q", ws.Auth.XoxdCookie)
	}
	if len(tried) != 2 || tried[0] != slack.SourceDesktop {
		t.Errorf("tried = %v, want desktop then chrome", tried)
	}
	// Stored for next time: no second import.
	tried = nil
	if _, _, err := ResolveClient(""); err != nil || len(tried) != 0 {
		t.Errorf("second resolve: err=%v tried=%v", err, tried)
	}
}

func TestResolveClient_FirstRunNothingFound(t *testing.T) {
	defer setupTestCredentials(t)()
	t.Setenv("SLACK_TOKEN", "")
	stubExtract(t, func(slack.AuthSource) (string, []BrowserTeam, error) {
		return "", nil, os.ErrNotExist
	})
	_, _, err := ResolveClient("")
	if err == nil || !strings.Contains(err.Error(), "no Slack credentials available") {
		t.Fatalf("err = %v", err)
	}
}

func TestRefresher_ReimportsFromOriginalSource(t *testing.T) {
	defer setupTestCredentials(t)()
	stubExtract(t, func(src slack.AuthSource) (string, []BrowserTeam, error) {
		if src != slack.SourceFirefox {
			t.Errorf("re-import from %s, want firefox", src)
		}
		return "d-new", []BrowserTeam{{URL: "https://myteam.slack.com", Token: "xoxc-new"}}, nil
	})
	ws := Workspace{WorkspaceURL: "https://myteam.slack.com",
		Auth: slack.Auth{Type: slack.AuthBrowser, Source: slack.SourceFirefox, XoxcToken: "xoxc-old"}}
	fresh, err := refresherFor(ws)()
	if err != nil || fresh.XoxcToken != "xoxc-new" || fresh.XoxdCookie != "d-new" {
		t.Fatalf("fresh=%+v err=%v", fresh, err)
	}
	stored, _ := ResolveWorkspaceForURL("https://myteam.slack.com")
	if stored == nil || stored.Auth.XoxcToken != "xoxc-new" {
		t.Errorf("fresh creds not stored: %+v", stored)
	}
}
