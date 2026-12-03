package rux

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// uploadMaxEntries caps the number of files, folders and links in one action upload.
const uploadMaxEntries = 200_000

// uploadMaxLinkHops caps how many symlinks resolving one upload link may follow.
const uploadMaxLinkHops = 40

var errUnpackedLimit = errors.New("upload is over the unpacked size limit")

// capReader reads at most left bytes from r, failing once r has more.
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if int64(len(p)) > c.left+1 {
		p = p[:c.left+1]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	if c.left < 0 {
		return 0, errUnpackedLimit
	}
	return n, err
}

// uploadRoots holds an os.Root per file argument, so every write stays inside it.
type uploadRoots map[string]*os.Root

func (u uploadRoots) get(in, arg string) (*os.Root, error) {
	if r := u[arg]; r != nil {
		return r, nil
	}
	dir := filepath.Join(in, arg)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	u[arg] = r
	return r, nil
}

func (u uploadRoots) close() {
	for _, r := range u {
		r.Close()
	}
}

// noSymlinkParents makes sure writing to rel (relative to r) doesn't go through a symlink:
// none of its parent folders, nor rel itself, may be one.
func noSymlinkParents(r *os.Root, rel string) error {
	p := ""
	for _, c := range strings.Split(rel, string(filepath.Separator)) {
		if c == "." || c == "" {
			continue
		}
		p = filepath.Join(p, c)
		st, err := r.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			if p == rel {
				return fmt.Errorf("upload overwrites a symlink at %s", rel)
			}
			return fmt.Errorf("upload writes through a symlink at %s", p)
		}
	}
	return nil
}

// checkUploadLink checks that a symlink at rel (relative to r) with the given target resolves
// inside r, following the links already extracted. Relative links to siblings and children,
// and through other links that stay inside (Foo.framework/Foo -> Versions/Current/Foo), are
// fine. Once a component doesn't exist yet, the rest of the target may not use "..", since
// what is extracted there later decides where ".." leads.
func checkUploadLink(r *os.Root, rel, target string) error {
	if target == "" || filepath.IsAbs(target) || strings.HasPrefix(target, "/") {
		return fmt.Errorf("symlink %q must be relative", rel)
	}
	base := splitRel(filepath.Dir(rel))
	hops := 0
	if _, _, err := resolveUploadLink(r, base, target, &hops); err != nil {
		return fmt.Errorf("symlink %q: %v", rel, err)
	}
	return nil
}

// resolveUploadLink resolves target from the folder base (components relative to the root),
// returning the resolved components and whether some of them don't exist yet.
func resolveUploadLink(r *os.Root, base []string, target string, hops *int) ([]string, bool, error) {
	if filepath.IsAbs(target) || strings.HasPrefix(target, "/") {
		return nil, false, errors.New("points to an absolute path")
	}
	cur := slices.Clone(base)
	missing := false
	for _, c := range strings.Split(filepath.ToSlash(target), "/") {
		switch c {
		case "", ".":
			continue
		case "..":
			if missing {
				return nil, false, errors.New("uses .. after a path that doesn't exist yet")
			}
			if len(cur) == 0 {
				return nil, false, errors.New("points outside the upload")
			}
			cur = cur[:len(cur)-1]
			continue
		}
		next := append(slices.Clone(cur), c)
		if missing {
			cur = next
			continue
		}
		p := filepath.Join(next...)
		st, err := r.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			missing = true
			cur = next
		case err != nil:
			return nil, false, err
		case st.Mode()&os.ModeSymlink != 0:
			if *hops++; *hops > uploadMaxLinkHops {
				return nil, false, errors.New("too many levels of symlinks")
			}
			l, err := r.Readlink(p)
			if err != nil {
				return nil, false, err
			}
			var m bool
			if cur, m, err = resolveUploadLink(r, cur, l, hops); err != nil {
				return nil, false, err
			}
			missing = missing || m
		default:
			cur = next
		}
	}
	return cur, missing, nil
}

func splitRel(rel string) []string {
	var out []string
	for _, c := range strings.Split(rel, string(filepath.Separator)) {
		if c != "" && c != "." {
			out = append(out, c)
		}
	}
	return out
}
