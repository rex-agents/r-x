package rux

import (
	"cmp"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Assets are files a guest shares into its thread (`rux share`, `rux
// screenshot`): screenshots, recordings, PDFs, logs. They're stored with the
// thread and shown inline in the app.

const maxAssetBytes = 25 << 20

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func safeAssetName(name string) string {
	name = strings.Trim(unsafeName.ReplaceAllString(filepath.Base(name), "-"), "-.")
	if len(name) > 80 {
		ext := filepath.Ext(name)
		if len(ext) > 12 {
			ext = ""
		}
		name = name[:80-len(ext)] + ext
	}
	if name == "" {
		name = "file"
	}
	return name
}

// assetType is the content type the app serves an asset with. Only types that
// are safe to render inline get their real type; everything else is served as
// a download.
func assetType(name string) (ctype string, inline bool) {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg":
		return mime.TypeByExtension(ext), true
	case ".mp4", ".webm", ".mov":
		if ext == ".mov" {
			return "video/quicktime", true
		}
		return mime.TypeByExtension(ext), true
	case ".pdf":
		return "application/pdf", true
	case ".txt", ".log", ".md", ".json", ".csv", ".diff", ".patch", ".yaml", ".yml", ".html":
		return "text/plain; charset=utf-8", true // shown as text, never rendered as HTML
	}
	return "application/octet-stream", false
}

func (t *thread) assetsDir() string { return filepath.Join(t.dir, "assets") }

// handleAssetUpload is on the runner listener: POST /assets?thread=ID with the
// thread token, the file as the body, and X-Rux-Name / X-Rux-Caption headers.
func (s *server) handleAssetUpload(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.URL.Query().Get("thread"))
	if t == nil {
		http.Error(w, "forbidden", 403)
		return
	}
	t.mu.Lock()
	tok, gone := t.meta.Token, t.meta.Status == "destroyed"
	t.mu.Unlock()
	if gone || subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")), []byte(tok)) != 1 {
		http.Error(w, "forbidden", 403)
		return
	}
	name, _ := url.QueryUnescape(r.Header.Get("X-Rux-Name"))
	caption, _ := url.QueryUnescape(r.Header.Get("X-Rux-Caption"))
	if len(caption) > 2000 {
		caption = caption[:2000]
	}
	name = safeAssetName(name)
	if err := os.MkdirAll(t.assetsDir(), 0o700); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	f, err := os.CreateTemp(t.assetsDir(), ".upload-*")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, http.MaxBytesReader(w, r.Body, maxAssetBytes))
	f.Close()
	if err != nil {
		http.Error(w, fmt.Sprintf("upload failed (limit %d MB): %v", maxAssetBytes>>20, err), 413)
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	file, err := s.placeAsset(t, f.Name(), name, n)
	if err != nil {
		http.Error(w, err.Error(), assetErrCode(err))
		return
	}
	ctype, inline := assetType(file)
	u := "/api/threads/" + url.PathEscape(t.meta.ID) + "/assets/" + url.PathEscape(file)
	t.appendLocked("rux", 0, ruxEv("rux_asset", "file", file, "name", name, "caption", caption,
		"mime", strings.Split(ctype, ";")[0], "inline", inline, "size", n, "url", u, "quiet", r.Header.Get("X-Rux-Quiet") != ""))
	writeJSONResp(w, 201, map[string]any{"url": u, "file": file, "size": n})
}

func (s *server) handleAssetGet(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	file := r.PathValue("file")
	if t == nil || file != filepath.Base(file) || strings.HasPrefix(file, ".") {
		http.NotFound(w, r)
		return
	}
	ctype, inline := assetType(file)
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("X-Content-Type-Options", "nosniff")
	// Even an SVG opened directly can't run script or reach anything. Browsers' PDF viewers don't
	// run in a sandboxed document, so a PDF is always a download.
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	if !inline || ctype == "application/pdf" || r.URL.Query().Has("download") {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file}))
	}
	f, err := os.Open(filepath.Join(t.assetsDir(), file))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, "", st.ModTime(), f) // empty name: keep our Content-Type
}

// Shared files have quotas: each thread's together (--files-per-thread) and all threads'
// together (--files-total). A file that would go over one is refused with an error saying so.
const (
	defaultFilesPerThread int64 = 1 << 30
	defaultFilesTotal     int64 = 20 << 30
)

// fileQuota tracks the shared files' total size across threads, recounted from disk at most
// once a minute (threads removed since free theirs) and kept up to date in between.
type fileQuota struct {
	mu    sync.Mutex
	total int64
	at    time.Time
}

// errFilesQuota is a shared file refused for a quota.
type errFilesQuota struct{ msg string }

func (e *errFilesQuota) Error() string { return e.msg }

// fileLimits are the quotas in force: per thread and in all.
func (s *server) fileLimits() (perThread, total int64) {
	return cmp.Or(s.filesPerThread, defaultFilesPerThread), cmp.Or(s.filesTotal, defaultFilesTotal)
}

// assetsSize is the size of a thread's shared files, leaving out uploads under way.
func assetsSize(dir string) int64 {
	ents, _ := os.ReadDir(dir)
	var n int64
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
	}
	return n
}

// placeAsset moves tmp, a finished upload of size bytes in t's assets folder, to a name of
// its own there, NNN-name, numbered after the files already there, once the quotas allow it.
// A name is claimed with O_EXCL first, so two shares never get the same one. Callers hold t.mu.
func (s *server) placeAsset(t *thread, tmp, name string, size int64) (string, error) {
	perThread, total := s.fileLimits()
	q := &s.files
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.at.IsZero() || time.Since(q.at) > time.Minute {
		q.total, q.at = 0, time.Now()
		dirs, _ := os.ReadDir(s.threadsDir())
		for _, d := range dirs {
			if d.IsDir() {
				q.total += assetsSize(filepath.Join(s.threadsDir(), d.Name(), "assets"))
			}
		}
	}
	dir := t.assetsDir()
	if used := assetsSize(dir); used+size > perThread {
		return "", &errFilesQuota{fmt.Sprintf("this thread's shared files are at %s of their %s limit, so %s more doesn't fit (rux serve --files-per-thread)",
			fmtBytes(used), fmtBytes(perThread), fmtBytes(size))}
	}
	if q.total+size > total {
		return "", &errFilesQuota{fmt.Sprintf("the authority's shared files are at %s of their %s limit, so %s more doesn't fit (rux serve --files-total)",
			fmtBytes(q.total), fmtBytes(total), fmtBytes(size))}
	}
	next := 1
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if pre, _, ok := strings.Cut(e.Name(), "-"); ok {
			if n, err := strconv.Atoi(pre); err == nil && n >= next {
				next = n + 1
			}
		}
	}
	for tries := 0; ; tries++ {
		file := fmt.Sprintf("%03d-%s", next+tries, name)
		f, err := os.OpenFile(filepath.Join(dir, file), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) && tries < 1000 {
			continue
		}
		if err != nil {
			return "", err
		}
		f.Close()
		if err := os.Rename(tmp, filepath.Join(dir, file)); err != nil {
			os.Remove(filepath.Join(dir, file))
			return "", err
		}
		q.total += size
		return file, nil
	}
}

// assetErrCode is the HTTP status for a failed share.
func assetErrCode(err error) int {
	var qe *errFilesQuota
	if errors.As(err, &qe) {
		return http.StatusInsufficientStorage
	}
	return 500
}

// sizeFlag defines a flag taking a size such as 512M or 2G.
func sizeFlag(flags *flag.FlagSet, p *int64, name, usage string, def int64) {
	flags.Func(name, fmt.Sprintf("%s (default %s)", usage, strings.ReplaceAll(fmtBytes(def), " ", "")), func(v string) error {
		n := memoryBytes(strings.TrimSpace(v))
		if n == 0 || n > 1<<62 {
			return fmt.Errorf("want a size such as 512M or 2G")
		}
		*p = int64(n)
		return nil
	})
}
