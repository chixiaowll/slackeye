package listen

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestPlainText(t *testing.T) {
	users := map[string]string{"U1": "Alice", "USELF": "张三"}
	chans := map[string]string{"C9": "general"}
	u := func(id string) string { return users[id] }
	c := func(id string) string { return chans[id] }
	cases := map[string]string{
		"hi <@U1>, ping <@USELF>":                    "hi @Alice, ping @张三",
		"<@U404> and <@U405|bob>":                    "@U404 and @bob",
		"see <#C9> and <#C7|random> and <#C8>":       "see #general and #random and #C8",
		"<!here> <!channel> <!subteam^S1|@oncall>":   "@here @channel @oncall",
		"<https://x.io/a?b=1|文档> <https://y.io>":     "文档 https://y.io",
		"<mailto:a@b.com|a@b.com> <mailto:c@d.com>":  "a@b.com c@d.com",
		"a &lt;b&gt; &amp; c":                        "a <b> & c",
		"<!date^1700000000^{date}|Nov 14, 2023> due": "Nov 14, 2023 due",
		"no markup": "no markup",
	}
	for in, want := range cases {
		if got := PlainText(in, u, c); got != want {
			t.Errorf("PlainText(%q) = %q, want %q", in, got, want)
		}
	}
}

// nameConn is a Connector that also resolves names.
type nameConn struct {
	fakeConnector
	users, chans map[string]string
	calls        map[string]int
	failUser     bool
}

func (n *nameConn) UserDisplayName(id string) (string, error) {
	n.calls["u:"+id]++
	if n.failUser {
		return "", errors.New("Slack API error: ratelimited")
	}
	return n.users[id], nil
}

func (n *nameConn) ConversationName(id string) (string, error) {
	n.calls["c:"+id]++
	return n.chans[id], nil
}

func writeEvent(t *testing.T, l *Listener, raw string) Record {
	t.Helper()
	var out bytes.Buffer
	l.out = json.NewEncoder(&out)
	l.outW = &out
	ev, err := ParseEvent([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.write(outItem{ev: &ev, selfID: "USELF"}); err != nil {
		t.Fatal(err)
	}
	var rec Record
	if out.Len() > 0 {
		if err := json.Unmarshal(out.Bytes(), &rec); err != nil {
			t.Fatal(err)
		}
	}
	return rec
}

func TestListener_ResolvesNamesAndCaches(t *testing.T) {
	conn := &nameConn{
		users: map[string]string{"U1": "Alice", "USELF": "张三"},
		chans: map[string]string{"C9": "general"},
		calls: map[string]int{},
	}
	l := NewListener(conn, Filter{Types: ParseTypes("message"), IncludeBots: true}, &bytes.Buffer{}, &bytes.Buffer{})
	l.SetResolveNames(true)

	rec := writeEvent(t, l, `{"type":"message","channel":"C9","user":"U1","text":"hey <@USELF>","ts":"1.1"}`)
	if rec.UserName != "Alice" || rec.ChannelName != "general" || rec.TextPlain != "hey @张三" {
		t.Errorf("rec = %+v", rec)
	}
	writeEvent(t, l, `{"type":"message","channel":"C9","user":"U1","text":"again","ts":"1.2"}`)
	if conn.calls["u:U1"] != 1 || conn.calls["c:C9"] != 1 {
		t.Errorf("lookups not cached: %v", conn.calls)
	}

	// DMs get no channel lookup; bots use their own username.
	dm := writeEvent(t, l, `{"type":"message","channel":"D1","user":"U1","text":"x","ts":"1.3"}`)
	if dm.ChannelName != "" || conn.calls["c:D1"] != 0 {
		t.Errorf("DM channel resolved: %+v %v", dm, conn.calls)
	}
	bot := writeEvent(t, l, `{"type":"message","subtype":"bot_message","channel":"D2","bot_id":"B1","username":"Deploybot","text":"alert","ts":"1.4"}`)
	if bot.UserName != "Deploybot" {
		t.Errorf("bot user_name = %q", bot.UserName)
	}
}

func TestListener_NameLookupFailureOmitsField(t *testing.T) {
	conn := &nameConn{users: map[string]string{}, chans: map[string]string{}, calls: map[string]int{}, failUser: true}
	var log bytes.Buffer
	l := NewListener(conn, Filter{Types: ParseTypes("message"), IncludeBots: true}, &bytes.Buffer{}, &log)
	l.SetResolveNames(true)

	rec := writeEvent(t, l, `{"type":"message","channel":"D1","user":"U1","text":"hi <@U1>","ts":"1.1"}`)
	if rec.UserName != "" || rec.TextPlain != "hi @U1" || rec.Text != "hi <@U1>" {
		t.Errorf("rec = %+v", rec)
	}
	writeEvent(t, l, `{"type":"message","channel":"D1","user":"U1","text":"x","ts":"1.2"}`)
	if conn.calls["u:U1"] < 2 {
		t.Errorf("failed lookup was cached: %v", conn.calls)
	}
	if !bytes.Contains(log.Bytes(), []byte("users.info U1")) {
		t.Errorf("failure not logged: %s", log.String())
	}
}

func TestListener_ResolveNamesOff(t *testing.T) {
	conn := &nameConn{users: map[string]string{"U1": "Alice"}, calls: map[string]int{}}
	l := NewListener(conn, Filter{Types: ParseTypes("message"), IncludeBots: true}, &bytes.Buffer{}, &bytes.Buffer{})
	l.SetResolveNames(false)
	rec := writeEvent(t, l, `{"type":"message","channel":"D1","user":"U1","text":"<@U1>","ts":"1.1"}`)
	if rec.UserName != "" || rec.TextPlain != "" || len(conn.calls) != 0 {
		t.Errorf("rec=%+v calls=%v", rec, conn.calls)
	}
}
