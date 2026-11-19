package slack

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnnotateMessages(t *testing.T) {
	userCalls := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch {
		case strings.HasSuffix(r.URL.Path, "/auth.test"):
			_, _ = w.Write([]byte(`{"ok":true,"user_id":"UME"}`))
		case strings.HasSuffix(r.URL.Path, "/users.info"):
			id := r.PostForm.Get("user")
			userCalls[id]++
			if id == "UBAD" {
				_, _ = w.Write([]byte(`{"ok":false,"error":"user_not_found"}`))
				return
			}
			names := map[string]string{"UME": "小明", "U2": "小王"}
			_, _ = w.Write([]byte(`{"ok":true,"user":{"id":"` + id + `","profile":{"display_name":"` + names[id] + `"}}}`))
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := browserClient(srv, "xoxc")

	msgs := []MessageSummary{
		{User: "U2", Text: "上面那个点你看下"},
		{User: "UME", Text: "我先看下"},
		{User: "U2", Text: "好"},
		{User: "UBAD", Text: "?"},
		{UserName: "Deploybot", Text: "bot msg"},
	}
	c.AnnotateMessages(msgs)

	if msgs[0].UserName != "小王" || msgs[0].FromSelf {
		t.Errorf("msg0 = %+v", msgs[0])
	}
	if msgs[1].UserName != "小明" || !msgs[1].FromSelf {
		t.Errorf("msg1 = %+v", msgs[1])
	}
	if msgs[3].UserName != "" || msgs[3].FromSelf {
		t.Errorf("failed lookup: %+v", msgs[3])
	}
	if msgs[4].UserName != "Deploybot" || msgs[4].FromSelf {
		t.Errorf("bot: %+v", msgs[4])
	}
	if userCalls["U2"] != 1 {
		t.Errorf("U2 looked up %d times, want 1", userCalls["U2"])
	}
}
