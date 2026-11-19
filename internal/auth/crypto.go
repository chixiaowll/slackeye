package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"fmt"
	"regexp"

	"golang.org/x/crypto/pbkdf2"
)

// DecryptChromiumCookie decrypts a Chromium cookie value using PBKDF2 + AES-128-CBC.
func DecryptChromiumCookie(data []byte, password string, iterations int) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	if iterations < 1 {
		return "", fmt.Errorf("iterations must be >= 1, got %d", iterations)
	}

	salt := []byte("saltysalt")
	iv := []byte("                ") // 16 spaces
	key := pbkdf2.Key([]byte(password), salt, iterations, 16, sha1.New)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	if len(data)%aes.BlockSize != 0 {
		return "", fmt.Errorf("ciphertext is not a multiple of block size")
	}

	mode := cipher.NewCBCDecrypter(block, iv)
	plain := make([]byte, len(data))
	mode.CryptBlocks(plain, data)

	// Remove PKCS7 padding
	if len(plain) > 0 {
		padLen := int(plain[len(plain)-1])
		if padLen > 0 && padLen <= aes.BlockSize && padLen <= len(plain) {
			plain = plain[:len(plain)-padLen]
		}
	}

	// Find xoxd- token in decrypted text
	xoxdRe := regexp.MustCompile(`xoxd-[A-Za-z0-9%/+_=.-]+`)
	match := xoxdRe.FindString(string(plain))
	if match != "" {
		return match, nil
	}
	return string(plain), nil
}

// keychainQuery names one macOS Keychain "Safe Storage" item.
type keychainQuery struct {
	service string
	account string
}

// Keychain items per source. Slack Desktop only needs Slack's own item;
// reading unrelated items (Chrome's) just adds access prompts.
var (
	slackKeychainQueries = []keychainQuery{
		{"Slack Safe Storage", "Slack Key"},
		{"Slack Safe Storage", "Slack App Store Key"},
		{"Slack Safe Storage", ""},
	}
	chromeKeychainQueries = []keychainQuery{
		{"Chrome Safe Storage", ""},
		{"Chromium Safe Storage", ""},
	}
)

// forEachSafeStoragePassword offers candidate Safe Storage passwords to try
// one at a time and stops as soon as try returns true. On macOS each
// Keychain item is read lazily (every read may show an access prompt), so a
// successful first candidate means a single prompt.
func forEachSafeStoragePassword(prefix string, macQueries []keychainQuery, linuxApps []string, try func(pw string) bool) bool {
	return forEachSafeStoragePasswordOS(prefix, macQueries, linuxApps, try)
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool)
	var unique []string
	for _, p := range in {
		if !seen[p] {
			seen[p] = true
			unique = append(unique, p)
		}
	}
	return unique
}

// DecryptCookieWindows decrypts a Chromium v10/v11 cookie on Windows using
// DPAPI + AES-256-GCM. The real implementation lives in crypto_windows.go;
// crypto_other.go provides a stub for non-Windows builds. localStateDir is the
// directory containing the browser's "Local State" file (the Slack data dir, or
// the Chrome "User Data" dir).
