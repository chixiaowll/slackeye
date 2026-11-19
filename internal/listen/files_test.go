package listen

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fileConn serves downloads from an in-memory map keyed by URL.
type fileConn struct {
	nameConn
	bodies    map[string]string
	downloads int
}

func (f *fileConn) DownloadFile(url string, dest io.Writer) error {
	f.downloads++
	_, err := io.WriteString(dest, f.bodies[url])
	return err
}

const imageEvent = `{"type":"message","subtype":"file_share","channel":"D1","user":"U1","text":"","ts":"1.1",
 "files":[
  {"id":"F1","name":"shot.png","mimetype":"image/png","filetype":"png","size":4,"mode":"hosted",
   "url_private":"https://files/F1","url_private_download":"https://files/F1/dl","permalink":"https://x/F1"},
  {"id":"F2","name":"big.pdf","mimetype":"application/pdf","size":999999,"mode":"hosted","url_private":"https://files/F2"},
  {"id":"F3","name":"gone.txt","mode":"hidden_by_limit"}]}`

func newFileListener(t *testing.T) (*Listener, *fileConn, string) {
	t.Helper()
	conn := &fileConn{
		nameConn: nameConn{users: map[string]string{"U1": "Alice"}, chans: map[string]string{}, calls: map[string]int{}},
		bodies:   map[string]string{"https://files/F1/dl": "\x89PNG"},
	}
	l := NewListener(conn, Filter{Types: ParseTypes("message"), IncludeBots: true}, &bytes.Buffer{}, &bytes.Buffer{})
	l.SetResolveNames(true)
	dir := filepath.Join(t.TempDir(), "dl")
	if err := l.SetDownloadDir(dir, 1000); err != nil {
		t.Fatal(err)
	}
	return l, conn, dir
}

func TestFiles_ProjectedAndMarkedWithoutDownload(t *testing.T) {
	conn := &nameConn{users: map[string]string{"U1": "Alice"}, chans: map[string]string{}, calls: map[string]int{}}
	l := NewListener(conn, Filter{Types: ParseTypes("message"), IncludeBots: true}, &bytes.Buffer{}, &bytes.Buffer{})
	l.SetResolveNames(true)
	rec := writeEvent(t, l, imageEvent)

	if len(rec.Files) != 3 {
		t.Fatalf("files = %+v", rec.Files)
	}
	f := rec.Files[0]
	if f.ID != "F1" || f.Mimetype != "image/png" || f.URL != "https://files/F1" || f.Mode != "" || f.Path != "" {
		t.Errorf("file[0] = %+v", f)
	}
	if rec.Files[2].Mode != "hidden_by_limit" {
		t.Errorf("mode not kept: %+v", rec.Files[2])
	}
	if rec.TextPlain != "[image: shot.png] [file: big.pdf] [file: gone.txt]" {
		t.Errorf("text_plain = %q", rec.TextPlain)
	}
}

func TestFiles_DownloadSizeLimitAndUnavailable(t *testing.T) {
	l, conn, dir := newFileListener(t)
	rec := writeEvent(t, l, imageEvent)

	want := filepath.Join(dir, "F1-shot.png")
	if rec.Files[0].Path != want || rec.Files[0].Error != "" {
		t.Errorf("file[0] = %+v", rec.Files[0])
	}
	if data, _ := os.ReadFile(want); string(data) != "\x89PNG" {
		t.Errorf("content = %q", data)
	}
	if rec.Files[1].Path != "" || !strings.Contains(rec.Files[1].Error, "exceeds --max-download-size") {
		t.Errorf("big file = %+v", rec.Files[1])
	}
	if rec.Files[2].Path != "" || !strings.Contains(rec.Files[2].Error, "hidden_by_limit") {
		t.Errorf("hidden file = %+v", rec.Files[2])
	}
	if conn.downloads != 1 {
		t.Errorf("downloads = %d, want 1", conn.downloads)
	}

	// A re-delivered event reuses the local copy.
	writeEvent(t, l, imageEvent)
	if conn.downloads != 1 {
		t.Errorf("re-downloaded: %d", conn.downloads)
	}
	// No temp files left behind.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("dir has %d entries", len(entries))
	}
}

func TestFiles_HTMLSignInPageIsRejected(t *testing.T) {
	l, conn, dir := newFileListener(t)
	conn.bodies["https://files/F1/dl"] = "<!DOCTYPE html><html>Sign in to Slack</html>"
	rec := writeEvent(t, l, imageEvent)
	if rec.Files[0].Path != "" || !strings.Contains(rec.Files[0].Error, "HTML page") {
		t.Errorf("file[0] = %+v", rec.Files[0])
	}
	if _, err := os.Stat(filepath.Join(dir, "F1-shot.png")); !os.IsNotExist(err) {
		t.Error("HTML page saved as the image")
	}
}

func TestFiles_StreamLargerThanCapIsAborted(t *testing.T) {
	l, conn, _ := newFileListener(t)
	// Event claims 4 bytes but the server sends more than the 1000-byte cap.
	conn.bodies["https://files/F1/dl"] = strings.Repeat("x", 2000)
	rec := writeEvent(t, l, imageEvent)
	if rec.Files[0].Path != "" || !strings.Contains(rec.Files[0].Error, "exceeds") {
		t.Errorf("file[0] = %+v", rec.Files[0])
	}
}

func TestLocalName_IsSinglePathElement(t *testing.T) {
	cases := map[string]FileRecord{
		"F1-_.._etc_passwd": {ID: "F1", Name: "../../etc/passwd"},
		"F2-截图 2026.png":    {ID: "F2", Name: "截图 2026.png"},
		"F3-file.pdf":       {ID: "F3", Filetype: "pdf"},
		"F4-a_b":            {ID: "F4", Name: "a:b"},
	}
	for want, f := range cases {
		got := localName(f)
		if got != want {
			t.Errorf("localName(%q) = %q, want %q", f.Name, got, want)
		}
		if strings.ContainsAny(got, `/\`) || filepath.Base(got) != got {
			t.Errorf("%q is not a single path element", got)
		}
	}
}

func TestEventEnv_FilePaths(t *testing.T) {
	line, _ := json.Marshal(map[string]any{"type": "message", "files": []map[string]string{{"path": "/a/x.png"}, {"id": "F2"}, {"path": "/a/y.pdf"}}})
	env := strings.Join(EventEnv(line), "\n")
	if !strings.Contains(env, "SLACK_FILE_COUNT=3") || !strings.Contains(env, "SLACK_FILE_PATHS=/a/x.png\n/a/y.pdf") {
		t.Errorf("env:\n%s", env)
	}
}
