package auth

import (
	"os/exec"
	"strings"
	"sync"
)

var (
	safeStorageMu    sync.Mutex
	safeStorageCache = map[keychainQuery]string{} // "" = absent or denied
)

// readSafeStorage reads one Keychain item, at most once per process.
func readSafeStorage(q keychainQuery) string {
	safeStorageMu.Lock()
	defer safeStorageMu.Unlock()
	if v, ok := safeStorageCache[q]; ok {
		return v
	}
	args := []string{"find-generic-password", "-w", "-s", q.service}
	if q.account != "" {
		args = append(args, "-a", q.account)
	}
	v := ""
	if out, err := exec.Command("security", args...).Output(); err == nil {
		v = strings.TrimSpace(string(out))
	}
	safeStorageCache[q] = v
	return v
}

func forEachSafeStoragePasswordOS(_ string, macQueries []keychainQuery, _ []string, try func(string) bool) bool {
	tried := map[string]bool{}
	for _, q := range macQueries {
		pw := readSafeStorage(q)
		if pw == "" || tried[pw] {
			continue
		}
		tried[pw] = true
		if try(pw) {
			return true
		}
	}
	return false
}
