package chatview

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Attaching files in the terminal: /attach PATH... adds them to the next message, and so does
// pasting paths (dropping files on most terminals pastes their paths, shell-quoted). /detach
// [N] takes them off again. The host reads the files when the message is sent.

// maxAttached is how many files can go with one message (the server's limit).
const maxAttached = 10

// Attached is a file waiting to go with the next message.
type Attached struct {
	Path string
	Size int64
}

// Label is how the composer shows it: its name and size.
func (a Attached) Label() string { return filepath.Base(a.Path) + " · " + humanSize(a.Size) }

// Attached is the files for the next message.
func (v *View) Attached() []Attached { return v.attached }

// splitPaths splits text into shell words: whitespace separates them, unless quoted ('…'
// or "…") or escaped with a backslash, as terminals quote a dropped file's path.
func splitPaths(s string) []string {
	var out []string
	var cur strings.Builder
	in, quote, esc := false, rune(0), false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc, in = false, true
		case r == '\\' && quote != '\'':
			esc = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// filePath is a word as a path on this machine: ~ is the home folder, a file:// URL its path.
func filePath(w string) string {
	if u, err := url.Parse(w); err == nil && u.Scheme == "file" {
		return u.Path
	}
	if w == "~" || strings.HasPrefix(w, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, w[1:])
		}
	}
	return w
}

// pastedFiles are the files a paste names, when every word of it is a file that exists;
// otherwise nil, and the paste is text.
func pastedFiles(s string) []Attached {
	words := splitPaths(strings.TrimSpace(s))
	if len(words) == 0 {
		return nil
	}
	var out []Attached
	for _, w := range words {
		p := filePath(w)
		if !filepath.IsAbs(p) {
			return nil // a word, not a path someone dropped
		}
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			return nil
		}
		out = append(out, Attached{Path: p, Size: st.Size()})
	}
	return out
}

// attach adds files named by words (relative to the working directory), saying in Flash what
// it did or why it couldn't.
func (v *View) attach(words []string) {
	if !v.c.Attach {
		v.Flash = "Files go with a message to a conversation that's started; send a first message, then /attach"
		return
	}
	if len(words) == 0 {
		v.Flash = "/attach PATH… adds files to your next message (or paste or drop them here)"
		return
	}
	var added []string
	for _, w := range words {
		p, err := filepath.Abs(filePath(w))
		if err == nil {
			var st os.FileInfo
			if st, err = os.Stat(p); err == nil && !st.Mode().IsRegular() {
				err = fmt.Errorf("not a file")
			}
			if err == nil {
				if len(v.attached) >= maxAttached {
					v.Flash = fmt.Sprintf("At most %d files per message", maxAttached)
					return
				}
				v.attached = append(v.attached, Attached{Path: p, Size: st.Size()})
				added = append(added, filepath.Base(p))
				continue
			}
		}
		if os.IsNotExist(err) {
			err = fmt.Errorf("no such file")
		}
		v.Flash = fmt.Sprintf("Can't attach %s: %v", w, err)
		return
	}
	v.Flash = "Attached " + strings.Join(added, ", ")
}

// detach takes file n (from 1) off the next message, or all of them with "".
func (v *View) detach(arg string) {
	if arg == "" {
		v.attached = nil
		v.Flash = "No attachments"
		return
	}
	n, err := strconv.Atoi(arg)
	if err != nil || n < 1 || n > len(v.attached) {
		v.Flash = fmt.Sprintf("/detach N takes file N (1 to %d) off, /detach all of them", len(v.attached))
		return
	}
	v.Flash = "Detached " + filepath.Base(v.attached[n-1].Path)
	v.attached = append(v.attached[:n-1:n-1], v.attached[n:]...)
}

func (v *View) attachedPaths() []string {
	var out []string
	for _, a := range v.attached {
		out = append(out, a.Path)
	}
	return out
}
