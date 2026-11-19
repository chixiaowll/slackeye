package listen

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// RawFile is the subset of a Slack file object carried in message events.
type RawFile struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Title              string `json:"title"`
	Mimetype           string `json:"mimetype"`
	Filetype           string `json:"filetype"`
	Size               int64  `json:"size"`
	Mode               string `json:"mode"` // hosted, external, snippet, hidden_by_limit, tombstone
	URLPrivate         string `json:"url_private"`
	URLPrivateDownload string `json:"url_private_download"`
	Permalink          string `json:"permalink"`
}

// FileRecord is one attachment on an emitted message line.
type FileRecord struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Title     string `json:"title,omitempty"`
	Mimetype  string `json:"mimetype,omitempty"`
	Filetype  string `json:"filetype,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Mode      string `json:"mode,omitempty"` // only when not a normal hosted file
	URL       string `json:"url_private,omitempty"`
	Permalink string `json:"permalink,omitempty"`
	// Path is the local copy when --download-dir is set and the download worked.
	Path string `json:"path,omitempty"`
	// Error says why a file was not downloaded (too large, unavailable, ...).
	Error string `json:"error,omitempty"`

	downloadURL string
}

func projectFiles(files []RawFile) []FileRecord {
	if len(files) == 0 {
		return nil
	}
	out := make([]FileRecord, 0, len(files))
	for _, f := range files {
		mode := f.Mode
		if mode == "hosted" {
			mode = ""
		}
		out = append(out, FileRecord{
			ID:          f.ID,
			Name:        f.Name,
			Title:       f.Title,
			Mimetype:    f.Mimetype,
			Filetype:    f.Filetype,
			Size:        f.Size,
			Mode:        mode,
			URL:         f.URLPrivate,
			Permalink:   f.Permalink,
			downloadURL: firstNonEmpty(f.URLPrivateDownload, f.URLPrivate),
		})
	}
	return out
}

// fileMarkers renders attachments as "[image: a.png]" / "[file: b.pdf]" so a
// message that is only an upload still has readable text.
func fileMarkers(files []FileRecord) string {
	var parts []string
	for _, f := range files {
		kind := "file"
		if strings.HasPrefix(f.Mimetype, "image/") {
			kind = "image"
		}
		name := firstNonEmpty(f.Name, f.Title, f.ID)
		if name == "" {
			name = "unnamed"
		}
		parts = append(parts, "["+kind+": "+name+"]")
	}
	return strings.Join(parts, " ")
}

// FileDownloader is optionally implemented by the Connector (the Slack client
// does) to fetch url_private with the session's credentials.
type FileDownloader interface {
	DownloadFile(fileURL string, dest io.Writer) error
}

// DefaultMaxDownloadBytes caps automatic downloads.
const DefaultMaxDownloadBytes = 20 << 20

type downloader struct {
	d        FileDownloader
	dir      string
	maxBytes int64
	call     func(func() error) error
}

var unsafeNameRe = regexp.MustCompile(`[^\p{L}\p{N}._ -]+`)

// localName is "<file id>-<sanitized name>", unique per Slack file and safe
// as a single path element.
func localName(f FileRecord) string {
	name := unsafeNameRe.ReplaceAllString(firstNonEmpty(f.Name, f.Title), "_")
	name = strings.Trim(name, ". ")
	if len(name) > 120 {
		name = name[len(name)-120:]
	}
	if name == "" {
		name = "file"
		if f.Filetype != "" {
			name += "." + f.Filetype
		}
	}
	return f.ID + "-" + name
}

// fetch downloads every eligible file, setting Path or Error on each.
func (d *downloader) fetch(files []FileRecord) {
	for i := range files {
		f := &files[i]
		switch {
		case f.Mode == "hidden_by_limit" || f.Mode == "tombstone":
			f.Error = "file not available (" + f.Mode + ")"
			continue
		case f.Mode == "external":
			continue // lives elsewhere (Google Drive, ...); nothing to fetch
		case f.downloadURL == "" || f.ID == "":
			f.Error = "no download url"
			continue
		case f.Size > d.maxBytes:
			f.Error = fmt.Sprintf("not downloaded: %d bytes exceeds --max-download-size %d", f.Size, d.maxBytes)
			continue
		}
		dest := filepath.Join(d.dir, localName(*f))
		if st, err := os.Stat(dest); err == nil && (f.Size == 0 || st.Size() == f.Size) {
			f.Path = dest // already downloaded (e.g. the event was re-delivered)
			continue
		}
		if err := d.call(func() error { return d.save(f, dest) }); err != nil {
			f.Error = "download failed: " + err.Error()
			continue
		}
		f.Path = dest
	}
}

func (d *downloader) save(f *FileRecord, dest string) error {
	tmp, err := os.CreateTemp(d.dir, ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	w := &limitedWriter{w: tmp, left: d.maxBytes}
	err = d.d.DownloadFile(f.downloadURL, w)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// With bad credentials Slack answers 200 with its HTML sign-in page.
	if !strings.HasPrefix(f.Mimetype, "text/html") && looksLikeHTML(w.head) {
		return errors.New("got an HTML page instead of the file (credentials expired?)")
	}
	return os.Rename(tmp.Name(), dest)
}

func looksLikeHTML(head []byte) bool {
	h := bytes.ToLower(bytes.TrimSpace(head))
	return bytes.HasPrefix(h, []byte("<!doctype html")) || bytes.HasPrefix(h, []byte("<html"))
}

// limitedWriter stops a download that grows past the cap (size in the event
// can be missing or wrong) and keeps the first bytes for sniffing.
type limitedWriter struct {
	w    io.Writer
	left int64
	head []byte
}

var errTooLarge = errors.New("file exceeds --max-download-size")

func (l *limitedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > l.left {
		return 0, errTooLarge
	}
	if len(l.head) < 512 {
		l.head = append(l.head, p[:min(len(p), 512-len(l.head))]...)
	}
	n, err := l.w.Write(p)
	l.left -= int64(n)
	return n, err
}
