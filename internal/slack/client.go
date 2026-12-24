package slack

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Header profiles per auth source.
// Desktop uses Electron UA; browsers use Chrome UA.
var headerProfiles = map[AuthSource]headerProfile{
	SourceDesktop: {
		UserAgent:     "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Slack/4.49.75 Chrome/146.0.7680.72 Electron/41.0.1 Safari/537.36",
		SecChUa:       `"Chromium";v="146", "Not)A;Brand";v="99", "Electron";v="41"`,
		SecChPlatform: `"macOS"`,
	},
	SourceChrome: {
		UserAgent:     "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
		SecChUa:       `"Chromium";v="136", "Not-A.Brand";v="24", "Google Chrome";v="136"`,
		SecChPlatform: `"macOS"`,
	},
	SourceFirefox: {
		UserAgent:     "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:138.0) Gecko/20100101 Firefox/138.0",
		SecChUa:       "", // Firefox doesn't send sec-ch-ua
		SecChPlatform: "",
	},
	SourceBrave: {
		UserAgent:     "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
		SecChUa:       `"Chromium";v="136", "Not-A.Brand";v="24", "Brave";v="136"`,
		SecChPlatform: `"macOS"`,
	},
}

// defaultProfile is used for manual/env/unknown sources.
var defaultProfile = headerProfiles[SourceChrome]

type headerProfile struct {
	UserAgent     string
	SecChUa       string
	SecChPlatform string
}

func isDebug() bool {
	return os.Getenv("SLACKEYE_DEBUG") != ""
}

// includeAttachments reports whether message attachment bodies should be
// projected. Set by the --attachments flag.
func includeAttachments() bool {
	return os.Getenv("SLACKEYE_ATTACHMENTS") != ""
}

var (
	secretHeaderRe = regexp.MustCompile(`(?im)^(Cookie|Set-Cookie|Authorization):[^\r\n]*`)
	secretTokenRe  = regexp.MustCompile(`xox[a-z]-[A-Za-z0-9%/+=._-]+`)
	secretURLRe    = regexp.MustCompile(`(?i)([?&](?:token|ticket)=)[^&\s"]+`)
)

// redact strips credentials from debug output, which users paste into bug reports.
func redact(s string) string {
	s = secretHeaderRe.ReplaceAllString(s, "$1: [REDACTED]")
	s = secretURLRe.ReplaceAllString(s, "${1}[REDACTED]")
	return secretTokenRe.ReplaceAllString(s, "[REDACTED]")
}

func debugLog(format string, args ...any) {
	if isDebug() {
		log.Print(redact(fmt.Sprintf("[DEBUG] "+format, args...)))
	}
}

func debugRequest(req *http.Request) {
	if !isDebug() {
		return
	}
	dump, _ := httputil.DumpRequestOut(req, false)
	log.Printf("[DEBUG] >>> REQUEST:\n%s", redact(string(dump)))
}

func debugResponse(resp *http.Response, body []byte) {
	if !isDebug() {
		return
	}
	bodyPreview := redact(string(body))
	if len(bodyPreview) > 500 {
		bodyPreview = bodyPreview[:500] + "..."
	}
	log.Printf("[DEBUG] <<< RESPONSE: %d\n%s", resp.StatusCode, bodyPreview)
}

// Client wraps Slack Web API calls, supporting both standard and browser auth.
type Client struct {
	auth               Auth
	workspaceURL       string
	httpClient         *http.Client
	enterpriseResolved bool   // true after resolving enterprise URL to workspace URL
	selfID             string // cached auth.test user_id

	refreshMu   sync.Mutex
	refresher   AuthRefresher
	lastRefresh time.Time
}

// AuthRefresher fetches fresh credentials, e.g. by re-importing them from
// Slack Desktop after the stored session token rotated.
type AuthRefresher func() (Auth, error)

// refreshCooldown stops a still-broken session from re-importing on every
// call, while letting long-running processes (listen) recover from later
// rotations.
const refreshCooldown = 5 * time.Minute

// SetAuthRefresher enables one re-import-and-retry when Slack rejects the
// credentials (invalid_auth, token_expired, ...).
func (c *Client) SetAuthRefresher(r AuthRefresher) { c.refresher = r }

// APIError is a Slack Web API error response ("ok": false).
type APIError struct {
	Method string
	Code   string
}

func (e *APIError) Error() string {
	if e.Code == "" {
		return "Slack API error calling " + e.Method
	}
	return "Slack API error: " + e.Code
}

// IsAuthErrorCode reports whether a Slack error code means the credentials
// are no longer valid.
func IsAuthErrorCode(code string) bool {
	switch code {
	case "invalid_auth", "not_authed", "token_revoked", "token_expired", "account_inactive":
		return true
	}
	return false
}

func NewClient(auth Auth, workspaceURL string) *Client {
	return &Client{
		auth:         auth,
		workspaceURL: strings.TrimRight(workspaceURL, "/"),
		httpClient:   newHTTPClient(auth.Source),
	}
}

// API calls a Slack Web API method and returns the parsed JSON response.
// When Slack rejects the credentials and a refresher is set, it re-imports
// them once and retries.
func (c *Client) API(method string, params map[string]string) (map[string]any, error) {
	data, err := c.apiOnce(method, params)
	var apiErr *APIError
	if err == nil || !errors.As(err, &apiErr) || !IsAuthErrorCode(apiErr.Code) {
		return data, err
	}
	if !c.refreshAuth() {
		return data, err
	}
	return c.apiOnce(method, params)
}

// refreshAuth swaps in fresh credentials. It reports whether the caller
// should retry.
func (c *Client) refreshAuth() bool {
	if c.refresher == nil {
		return false
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	if !c.lastRefresh.IsZero() && time.Since(c.lastRefresh) < refreshCooldown {
		return false
	}
	c.lastRefresh = time.Now()
	fresh, err := c.refresher()
	if err != nil {
		fmt.Fprintf(os.Stderr, "slackeye: credentials rejected and auto re-import failed: %v\n", err)
		return false
	}
	fmt.Fprintln(os.Stderr, "slackeye: credentials rejected; re-imported fresh ones and retrying")
	if fresh.Source != c.auth.Source {
		c.httpClient = newHTTPClient(fresh.Source)
	}
	c.auth = fresh
	return true
}

func (c *Client) apiOnce(method string, params map[string]string) (map[string]any, error) {
	if c.auth.Type == AuthBrowser {
		return c.browserAPI(method, params, 0)
	}
	return c.standardAPI(method, params)
}

func (c *Client) standardAPI(method string, params map[string]string) (map[string]any, error) {
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}

	req, err := http.NewRequest("POST", "https://slack.com/api/"+method, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.auth.Token)
	c.setSourceHeaders(req)

	return c.doRequest(req, method)
}

func (c *Client) browserAPI(method string, params map[string]string, attempt int) (map[string]any, error) {
	if c.workspaceURL == "" {
		return nil, fmt.Errorf("browser auth requires workspace URL")
	}

	form := url.Values{}
	form.Set("token", c.auth.XoxcToken)
	for k, v := range params {
		form.Set(k, v)
	}

	// Enterprise Grid: browser tokens are bound to the enterprise org URL.
	// Route through enterprise URL like the real browser does.
	baseURL := c.workspaceURL
	if c.auth.EnterpriseURL != "" {
		baseURL = c.auth.EnterpriseURL
	}
	apiURL := baseURL + "/api/" + method
	req, err := http.NewRequest("POST", apiURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", "d="+percentEncodeCookie(c.auth.XoxdCookie))
	req.Header.Set("Origin", "https://app.slack.com")
	c.setSourceHeaders(req)

	debugLog("API %s → %s (source=%s)", method, apiURL, c.auth.Source)
	debugRequest(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// Rate limit retry
	if resp.StatusCode == 429 && attempt < 3 {
		retryAfter := 5.0
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			if v, err := strconv.ParseFloat(ra, 64); err == nil {
				retryAfter = v
			}
		}
		delay := time.Duration(math.Min(math.Max(retryAfter, 1)*1000, 30000)) * time.Millisecond
		time.Sleep(delay)
		return c.browserAPI(method, params, attempt+1)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response for %s: %w", method, err)
	}
	debugResponse(resp, body)

	var data map[string]any
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("failed to decode response for %s: %w", method, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Slack HTTP %d calling %s", resp.StatusCode, method)
	}
	if ok, _ := data["ok"].(bool); !ok {
		errStr, _ := data["error"].(string)

		// Enterprise Grid: enterprise URL can't serve most APIs.
		if errStr == "enterprise_is_restricted" && !c.enterpriseResolved && method != "auth.test" {
			if resolved := c.resolveEnterpriseWorkspaceURL(); resolved != "" {
				debugLog("Enterprise resolve: %s → %s", c.workspaceURL, resolved)
				c.workspaceURL = resolved
				c.enterpriseResolved = true
				return c.browserAPI(method, params, 0)
			}
		}

		return nil, &APIError{Method: method, Code: errStr}
	}
	return data, nil
}

func (c *Client) doRequest(req *http.Request, method string) (map[string]any, error) {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, fmt.Errorf("failed to decode response for %s: %w", method, err)
	}

	if ok, _ := data["ok"].(bool); !ok {
		errStr, _ := data["error"].(string)
		return nil, &APIError{Method: method, Code: errStr}
	}
	return data, nil
}

// WorkspaceURL returns the configured workspace URL.
func (c *Client) WorkspaceURL() string {
	return c.workspaceURL
}

// resolveEnterpriseWorkspaceURL discovers a usable workspace URL for Enterprise Grid.
// Tries auth.teams.list first (returns all workspaces), then falls back to auth.test.
func (c *Client) resolveEnterpriseWorkspaceURL() string {
	// Try auth.teams.list to get workspace-level URLs
	c.enterpriseResolved = true // prevent recursion
	resp, err := c.browserAPI("auth.teams.list", nil, 0)
	if err == nil {
		teams := getArray(resp, "teams")
		for _, t := range teams {
			rec := toRecord(t)
			domain := stringVal(rec, "domain")
			if domain != "" && !strings.Contains(domain, ".enterprise.") {
				return "https://" + domain + ".slack.com"
			}
		}
	}
	// Fallback: auth.test url field
	resp, err = c.browserAPI("auth.test", nil, 0)
	if err == nil {
		if wsURL, ok := resp["url"].(string); ok && wsURL != "" {
			resolved := strings.TrimRight(wsURL, "/")
			if !strings.Contains(resolved, ".enterprise.") {
				return resolved
			}
		}
	}
	c.enterpriseResolved = false
	return ""
}

// percentEncodeCookie mimics JavaScript's encodeURIComponent for cookie values.
// Unlike url.QueryEscape, it encodes spaces as %20 (not +) and preserves
// the same set of unreserved characters as encodeURIComponent.
func percentEncodeCookie(s string) string {
	var buf strings.Builder
	for _, b := range []byte(s) {
		if isUnreserved(b) {
			buf.WriteByte(b)
		} else {
			fmt.Fprintf(&buf, "%%%02X", b)
		}
	}
	return buf.String()
}

func isUnreserved(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') ||
		(c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' ||
		c == '!' || c == '\'' || c == '(' || c == ')' || c == '*'
}

// profile returns the header profile matching the auth source.
func (c *Client) profile() headerProfile {
	if p, ok := headerProfiles[c.auth.Source]; ok {
		return p
	}
	return defaultProfile
}

// AuthHeaders returns the authentication headers for this client.
func (c *Client) AuthHeaders() map[string]string {
	headers := map[string]string{}
	if c.auth.Type == AuthBrowser {
		headers["Cookie"] = "d=" + percentEncodeCookie(c.auth.XoxdCookie)
	} else {
		headers["Authorization"] = "Bearer " + c.auth.Token
	}
	return headers
}

// RawRequest performs an HTTP request using the client's httpClient and auth headers.
// Used for file upload (POST multipart to external URL) and download (GET with auth).
func (c *Client) RawRequest(method, url string, body io.Reader, contentType string) (*http.Response, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range c.AuthHeaders() {
		req.Header.Set(k, v)
	}
	c.setSourceHeaders(req)
	debugLog("RawRequest %s %s", method, url)
	debugRequest(req)
	return c.httpClient.Do(req)
}

// setSourceHeaders sets User-Agent and fingerprint headers based on auth source.
func (c *Client) setSourceHeaders(req *http.Request) {
	p := c.profile()
	req.Header.Set("User-Agent", p.UserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Sec-Fetch-Dest", "empty")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-site")

	if p.SecChUa != "" {
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		req.Header.Set("Sec-Ch-Ua", p.SecChUa)
		req.Header.Set("Sec-Ch-Ua-Mobile", "?0")
		req.Header.Set("Sec-Ch-Ua-Platform", p.SecChPlatform)
	} else {
		// Firefox style
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7")
	}
}
