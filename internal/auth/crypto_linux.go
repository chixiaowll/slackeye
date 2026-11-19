package auth

import (
	"os/exec"
	"strings"
)

func getSafeStoragePasswordsOS(prefix string, _ []string, linuxApps []string) []string {
	attributes := [][]string{
		{"application", "com.slack.Slack"},
		{"application", "Slack"},
		{"application", "slack"},
		{"service", "Slack Safe Storage"},
	}
	for _, app := range linuxApps {
		attributes = append(attributes, []string{"application", app})
	}
	var passwords []string
	for _, pair := range attributes {
		out, err := exec.Command("secret-tool", append([]string{"lookup"}, pair...)...).Output()
		if err != nil {
			continue
		}
		if s := strings.TrimSpace(string(out)); s != "" {
			passwords = append(passwords, s)
		}
	}
	// Chromium Linux OSCrypt v10 fallback
	if prefix == "v11" {
		passwords = append(passwords, "")
	}
	passwords = append(passwords, "peanuts")
	return passwords
}

func forEachSafeStoragePasswordOS(prefix string, _ []keychainQuery, linuxApps []string, try func(string) bool) bool {
	for _, pw := range dedupeStrings(getSafeStoragePasswordsOS(prefix, nil, linuxApps)) {
		if try(pw) {
			return true
		}
	}
	return false
}
