package auth

import (
	"fmt"
	"net/url"

	"github.com/chixiaowll/slackeye/internal/slack"
)

// extractFrom pulls the d cookie and team tokens from one local source.
// It is a variable so tests can replace it.
var extractFrom = func(source slack.AuthSource) (cookieD string, teams []BrowserTeam, err error) {
	switch source {
	case slack.SourceDesktop:
		e, err := ExtractFromDesktop()
		if err != nil {
			return "", nil, err
		}
		return e.CookieD, e.Teams, nil
	case slack.SourceChrome:
		if e := ExtractFromChrome(); e != nil {
			return e.CookieD, e.Teams, nil
		}
	case slack.SourceBrave:
		if e := ExtractFromBrave(); e != nil {
			return e.CookieD, e.Teams, nil
		}
	case slack.SourceFirefox:
		if e := ExtractFromFirefox(""); e != nil {
			return e.CookieD, e.Teams, nil
		}
	default:
		return "", nil, fmt.Errorf("cannot import from source %q", source)
	}
	return "", nil, fmt.Errorf("could not extract tokens from %s", source)
}

// ImportFrom extracts credentials from a local source and stores every
// workspace found. It returns the stored workspaces.
func ImportFrom(source slack.AuthSource) ([]Workspace, error) {
	cookieD, teams, err := extractFrom(source)
	if err != nil {
		return nil, err
	}
	if len(teams) == 0 {
		return nil, fmt.Errorf("no Slack workspaces found in %s", source)
	}
	workspaces := BuildWorkspaces(cookieD, teams, source)
	if err := UpsertWorkspaces(workspaces); err != nil {
		return nil, err
	}
	return workspaces, nil
}

// BuildWorkspaces turns extracted teams into stored workspaces. Browser
// tokens for Enterprise Grid member workspaces are bound to the org URL, so
// that URL is recorded for API routing.
func BuildWorkspaces(cookieD string, teams []BrowserTeam, source slack.AuthSource) []Workspace {
	// Store the cookie decoded; the client re-encodes it on send.
	cookieD = decodeRepeatedly(cookieD)

	enterpriseURLs := make(map[string]string) // enterprise_id → enterprise URL
	for _, t := range teams {
		if t.EnterpriseID != "" && IsEnterpriseURL(t.URL) {
			normalized, _ := NormalizeURL(t.URL)
			enterpriseURLs[t.EnterpriseID] = normalized
		}
		if t.EnterpriseDomain != "" && t.EnterpriseID != "" {
			enterpriseURLs[t.EnterpriseID] = "https://" + t.EnterpriseDomain + ".enterprise.slack.com"
		}
	}

	workspaces := make([]Workspace, 0, len(teams))
	for _, t := range teams {
		normalized, err := NormalizeURL(t.URL)
		if err != nil {
			normalized = t.URL
		}
		a := slack.Auth{
			Type:       slack.AuthBrowser,
			Source:     source,
			XoxcToken:  t.Token,
			XoxdCookie: cookieD,
		}
		if t.EnterpriseID != "" && !IsEnterpriseURL(normalized) {
			if eURL, ok := enterpriseURLs[t.EnterpriseID]; ok {
				a.EnterpriseURL = eURL
			}
		}
		workspaces = append(workspaces, Workspace{
			WorkspaceURL:  normalized,
			WorkspaceName: t.Name,
			Auth:          a,
		})
	}
	return workspaces
}

// refresherFor returns a function that re-imports fresh credentials for ws
// from the source they originally came from (Slack Desktop when unknown or
// added by hand), stores them, and returns the new auth for ws.
func refresherFor(ws Workspace) slack.AuthRefresher {
	source := ws.Auth.Source
	switch source {
	case slack.SourceDesktop, slack.SourceChrome, slack.SourceBrave, slack.SourceFirefox:
	default:
		source = slack.SourceDesktop
	}
	return func() (slack.Auth, error) {
		workspaces, err := ImportFrom(source)
		if err != nil {
			return slack.Auth{}, fmt.Errorf("re-import from %s: %w", source, err)
		}
		for _, w := range workspaces {
			if w.WorkspaceURL == ws.WorkspaceURL {
				return w.Auth, nil
			}
		}
		return slack.Auth{}, fmt.Errorf("re-import from %s: %s is not signed in there", source, ws.WorkspaceURL)
	}
}

// decodeRepeatedly applies percent-decoding until the string stabilizes.
// Uses PathUnescape (not QueryUnescape) to preserve '+' as literal '+'.
func decodeRepeatedly(s string) string {
	current := s
	for range 3 {
		next, err := url.PathUnescape(current)
		if err != nil || next == current {
			break
		}
		current = next
	}
	return current
}
