package slack

import (
	"bytes"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestDebugOutputHidesCredentials(t *testing.T) {
	t.Setenv("SLACKEYE_DEBUG", "1")
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)

	req, _ := http.NewRequest("POST", "https://example.slack.com/api/auth.test?token=plain-secret", strings.NewReader("x"))
	req.Header.Set("Cookie", "d=xoxd-cookie%2Bsecret; other=session-secret")
	req.Header.Set("Authorization", "Bearer xoxb-bearer-secret")
	debugRequest(req)
	debugResponse(&http.Response{StatusCode: 200}, []byte(strings.Repeat("a", 490)+` xoxc-body-secret-0123456789`))
	debugLog("url=%s", "wss://example.com/?ticket=ticket-secret&x=1")

	if s := out.String(); strings.Contains(s, "secret") {
		t.Fatalf("credentials leaked into debug output:\n%s", s)
	} else if !strings.Contains(s, "REQUEST") || !strings.Contains(s, "x=1") {
		t.Fatalf("debug output lost its content:\n%s", s)
	}
}
