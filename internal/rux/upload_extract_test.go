package rux

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type tarEntry struct {
	name, link string
	dir        bool
	body       []byte
	size       int64 // for a zero-filled body of this size
}

func uploadTar(t *testing.T, entries ...tarEntry) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	write := func(hd *tar.Header, body []byte) {
		if err := tw.WriteHeader(hd); err != nil {
			t.Fatal(err)
		}
		if body != nil {
			if _, err := tw.Write(body); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(&tar.Header{Name: "rux-run.json", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg}, []byte("{}"))
	for _, e := range entries {
		hd := &tar.Header{Name: e.name, Mode: 0o644}
		switch {
		case e.dir:
			hd.Typeflag, hd.Mode = tar.TypeDir, 0o755
		case e.link != "":
			hd.Typeflag, hd.Linkname = tar.TypeSymlink, e.link
		default:
			hd.Typeflag = tar.TypeReg
			if e.size > 0 {
				e.body = make([]byte, e.size)
			}
			hd.Size = int64(len(e.body))
		}
		write(hd, e.body)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	return &buf
}

var uploadSpec = &toolSpec{Name: "t", Args: []toolArg{{Name: "src", Type: "file"}}}

func TestRunUploadAppBundleLinks(t *testing.T) {
	in := t.TempDir()
	body := uploadTar(t,
		tarEntry{name: "files/src/My.app/Contents/Frameworks/Foo.framework/Versions/A/Foo", body: []byte("bin")},
		tarEntry{name: "files/src/My.app/Contents/Frameworks/Foo.framework/Versions/A/Resources/Info.plist", body: []byte("plist")},
		tarEntry{name: "files/src/My.app/Contents/Frameworks/Foo.framework/Versions/Current", link: "A"},
		tarEntry{name: "files/src/My.app/Contents/Frameworks/Foo.framework/Foo", link: "Versions/Current/Foo"},
		tarEntry{name: "files/src/My.app/Contents/Frameworks/Foo.framework/Resources", link: "Versions/Current/Resources"},
		tarEntry{name: "files/src/My.app/Contents/Frameworks/Bar", link: "./Foo.framework/../Foo.framework/Foo"},
		tarEntry{name: "files/src/My.app/Contents/Frameworks/Later", link: "Gone/Foo"},
	)
	_, files, err := readRunUpload(body, in, uploadSpec, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(in, "src", "My.app"); files["src"] != want {
		t.Fatalf("files = %v, want %s", files, want)
	}
	fw := filepath.Join(files["src"], "Contents", "Frameworks")
	for _, p := range []string{"Foo.framework/Foo", "Bar"} {
		b, err := os.ReadFile(filepath.Join(fw, p))
		if err != nil || string(b) != "bin" {
			t.Fatalf("%s: %q, %v", p, b, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(fw, "Foo.framework/Resources/Info.plist")); err != nil || string(b) != "plist" {
		t.Fatalf("Resources: %q, %v", b, err)
	}
}

func TestRunUploadRefusesLinksLeavingTheArgument(t *testing.T) {
	cases := map[string][]tarEntry{
		"absolute":   {{name: "files/src/a/x", link: "/etc"}},
		"dotdot":     {{name: "files/src/a/x", link: "../../.."}},
		"top dotdot": {{name: "files/src/x", link: ".."}},
		"chain": {
			{name: "files/src/a/d", link: "."},
			{name: "files/src/a/f1", link: "d/.."},
			{name: "files/src/a/f2", link: "f1/.."},
		},
		"through a link to the root": {
			{name: "files/src/a/up", link: ".."},
			{name: "files/src/a/x", link: "up/.."},
		},
		"dotdot after a missing path": {
			{name: "files/src/a/x", link: "b/../../.."},
		},
		"dotdot after a path made later": {
			{name: "files/src/a/x", link: "b/../c"},
			{name: "files/src/a/b", link: ".."},
		},
		"loop": {
			{name: "files/src/a/p", link: "q"},
			{name: "files/src/a/q", link: "p/x"},
			{name: "files/src/a/r", link: "q/.."},
		},
		"write through a link": {
			{name: "files/src/a/d", link: "."},
			{name: "files/src/a/d/f", body: []byte("x")},
		},
		"overwrite a link": {
			{name: "files/src/a/l", link: "f"},
			{name: "files/src/a/l", body: []byte("x")},
		},
		"hard link": nil, // added below
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			in := t.TempDir()
			var body *bytes.Buffer
			if name == "hard link" {
				var buf bytes.Buffer
				zw := gzip.NewWriter(&buf)
				tw := tar.NewWriter(zw)
				tw.WriteHeader(&tar.Header{Name: "rux-run.json", Size: 2, Mode: 0o644})
				tw.Write([]byte("{}"))
				tw.WriteHeader(&tar.Header{Name: "files/src/a/h", Typeflag: tar.TypeLink, Linkname: "/etc/passwd"})
				tw.Close()
				zw.Close()
				body = &buf
			} else {
				body = uploadTar(t, entries...)
			}
			if _, _, err := readRunUpload(body, in, uploadSpec, 1<<20); err == nil {
				t.Fatal("upload was accepted")
			}
			// Nothing extracted resolves outside the argument.
			src := filepath.Join(in, "src")
			filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
				if err != nil || info.Mode()&os.ModeSymlink == 0 {
					return nil
				}
				real, err := filepath.EvalSymlinks(p)
				if err != nil {
					return nil
				}
				root, _ := filepath.EvalSymlinks(src)
				if real != root && !strings.HasPrefix(real, root+string(filepath.Separator)) {
					t.Errorf("%s resolves to %s, outside the argument", p, real)
				}
				return nil
			})
		})
	}
}

func TestRunUploadOverTheUnpackedLimit(t *testing.T) {
	in := t.TempDir()
	body := uploadTar(t, tarEntry{name: "files/src/big", size: 8 << 20})
	if body.Len() > 1<<20 {
		t.Fatalf("test upload is %d bytes compressed", body.Len())
	}
	_, _, err := readRunUpload(body, in, uploadSpec, 4<<20)
	if err == nil || !strings.Contains(err.Error(), "unpacked limit") {
		t.Fatalf("err = %v, want the unpacked limit", err)
	}
	// Within the limit, the same upload is fine.
	if _, _, err := readRunUpload(uploadTar(t, tarEntry{name: "files/src/big", size: 8 << 20}), t.TempDir(), uploadSpec, 16<<20); err != nil {
		t.Fatal(err)
	}
}

func TestRunUploadEntryLimit(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	tw.WriteHeader(&tar.Header{Name: "rux-run.json", Size: 2, Mode: 0o644})
	tw.Write([]byte("{}"))
	tw.WriteHeader(&tar.Header{Name: "files/src/d/", Typeflag: tar.TypeDir, Mode: 0o755})
	for range uploadMaxEntries {
		tw.WriteHeader(&tar.Header{Name: "files/src/d/", Typeflag: tar.TypeDir, Mode: 0o755})
	}
	tw.Close()
	zw.Close()
	_, _, err := readRunUpload(&buf, t.TempDir(), uploadSpec, 1<<30)
	if err == nil || !strings.Contains(err.Error(), "entries") {
		t.Fatalf("err = %v, want the entry limit", err)
	}
}
