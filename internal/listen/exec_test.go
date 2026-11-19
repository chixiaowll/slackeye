package listen

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a goroutine-safe log sink.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func skipOnWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
}

func TestExecutor_StdinEnvAndOrder(t *testing.T) {
	skipOnWindows(t)
	out := filepath.Join(t.TempDir(), "out.txt")
	var log syncBuffer
	// Append stdin and two env vars for every line.
	ex := NewExecutor(`{ cat; echo "$SLACK_CHANNEL|$SLACK_IS_DM|$SLACK_PERMALINK"; } >> `+out, 5*time.Second, &log)
	ex.Submit([]byte(`{"type":"message","channel":"D1","is_dm":true,"text":"a","permalink":"https://x/p1"}`))
	ex.Submit([]byte(`{"type":"message","channel":"C2","is_dm":false,"text":"b"}`))
	ex.Close()

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"message","channel":"D1","is_dm":true,"text":"a","permalink":"https://x/p1"}
D1|true|https://x/p1
{"type":"message","channel":"C2","is_dm":false,"text":"b"}
C2|false|
`
	if string(data) != want {
		t.Errorf("got:\n%s\nwant:\n%s\nlog: %s", data, want, log.String())
	}
}

func TestExecutor_TimeoutAndFailureAreLoggedNotFatal(t *testing.T) {
	skipOnWindows(t)
	var log syncBuffer
	ex := NewExecutor(`if [ "$SLACK_TEXT" = slow ]; then sleep 5; else exit 3; fi`, 200*time.Millisecond, &log)
	start := time.Now()
	ex.Submit([]byte(`{"type":"message","text":"slow"}`))
	ex.Submit([]byte(`{"type":"message","text":"fail"}`))
	ex.Close()
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("timeout not enforced, took %s", d)
	}
	got := log.String()
	if !strings.Contains(got, "timed out") || !strings.Contains(got, "exit status 3") {
		t.Errorf("log = %q", got)
	}
}

func TestEventEnv_ControlAndObjectFields(t *testing.T) {
	env := EventEnv([]byte(`{"type":"reaction_added","user":{"id":"U9"},"channel":{"id":"C9"}}`))
	joined := strings.Join(env, "\n")
	for _, want := range []string{"SLACK_EVENT_TYPE=reaction_added", "SLACK_USER=U9", "SLACK_CHANNEL=C9", "SLACK_IS_DM=false"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s in\n%s", want, joined)
		}
	}
}

func TestPermalink(t *testing.T) {
	base := "https://myteam.slack.com"
	cases := []struct {
		rec  Record
		want string
	}{
		{Record{Channel: "C1", TS: "1700000000.000100"}, base + "/archives/C1/p1700000000000100"},
		{Record{Channel: "C1", TS: "1700000001.000200", ThreadTS: "1700000000.000100"},
			base + "/archives/C1/p1700000001000200?thread_ts=1700000000.000100&cid=C1"},
		{Record{Channel: "C1", TS: "1700000000.000100", ThreadTS: "1700000000.000100"}, base + "/archives/C1/p1700000000000100"},
		{Record{Channel: "C1", TS: "1700000009.000000", DeletedTS: "1700000000.000100"}, base + "/archives/C1/p1700000000000100"},
		{Record{Channel: "", TS: "1"}, ""},
	}
	for _, c := range cases {
		if got := Permalink(base, c.rec); got != c.want {
			t.Errorf("Permalink(%+v) = %q, want %q", c.rec, got, c.want)
		}
	}
	if Permalink("", Record{Channel: "C1", TS: "1.2"}) != "" {
		t.Error("want empty permalink without workspace URL")
	}
}

func TestListenerWrite_PermalinkAndHook(t *testing.T) {
	var out bytes.Buffer
	l := NewListener(nil, Filter{Types: ParseTypes("message"), IncludeBots: true}, &out, &bytes.Buffer{})
	l.SetPermalinkBase("https://myteam.slack.com/")
	var hooked [][]byte
	l.SetHook(func(line []byte) { hooked = append(hooked, append([]byte(nil), line...)) })

	ev, err := ParseEvent([]byte(`{"type":"message","channel":"D1","user":"U2","text":"hi <b>","ts":"1700000000.000100"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.write(outItem{ev: &ev, selfID: "USELF"}); err != nil {
		t.Fatal(err)
	}
	if err := l.write(outItem{line: map[string]string{"type": "_connected"}}); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 2 || len(hooked) != 2 {
		t.Fatalf("stdout lines=%d hooked=%d\n%s", len(lines), len(hooked), out.String())
	}
	if lines[0] != string(hooked[0]) {
		t.Errorf("hook line differs from stdout:\n%s\n%s", lines[0], hooked[0])
	}
	var rec Record
	if err := json.Unmarshal(hooked[0], &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Permalink != "https://myteam.slack.com/archives/D1/p1700000000000100" {
		t.Errorf("permalink = %q", rec.Permalink)
	}
	if !strings.Contains(lines[0], `"hi <b>"`) {
		t.Errorf("HTML escaped: %s", lines[0])
	}
}
