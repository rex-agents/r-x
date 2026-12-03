package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/rex-agents/r-x/internal/minisign"
)

// Download limits: a release's checksums.txt and its signature are small; an archive holds
// four binaries.
const (
	maxManifest  = 1 << 20
	maxSignature = 64 << 10
)

// maxArchive is the largest archive an update downloads; tests lower it.
var maxArchive int64 = 300 << 20

// releaseKey is the key checksums.txt is checked against: ReleaseKey, or a test's.
var releaseKey = ReleaseKey

// AllowUnsigned lets an update install a release whose checksums.txt has no valid
// signature from ReleaseKey (an older release, from before releases were signed). The
// update commands' --allow-unsigned flag sets it; RX_ALLOW_UNSIGNED=1 does too.
var AllowUnsigned bool

// AllowUnsignedEnv is the environment variable that sets AllowUnsigned.
const AllowUnsignedEnv = "RX_ALLOW_UNSIGNED"

func allowUnsigned() bool {
	return AllowUnsigned || os.Getenv(AllowUnsignedEnv) == "1"
}

// note says something about an update on stderr; tests replace it.
var note = func(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }

// UnsignedError is a release self-update won't install because its checksums.txt isn't
// signed with ReleaseKey.
type UnsignedError struct {
	Tag, Why string
}

func (e *UnsignedError) Error() string {
	return fmt.Sprintf("The %s release's checksums.txt %s, so it isn't installed. To install it anyway, run the update again with --allow-unsigned (or %s=1)", e.Tag, e.Why, AllowUnsignedEnv)
}

// signed reports whether this build checks release signatures.
func signed() bool { return releaseKey != "" }

// checkManifest checks sums, tag's checksums.txt, against its signature, checksums.txt.sig.
func checkManifest(tag string, sums []byte) error {
	if !signed() {
		note("This build has no release signing key, so the %s release's checksums.txt signature isn't checked (its SHA-256s are)", tag)
		return nil
	}
	key, err := minisign.ParsePublicKey(releaseKey)
	if err != nil {
		return fmt.Errorf("this build's release signing key is unusable: %v", err)
	}
	refuse := func(why string) error {
		if allowUnsigned() {
			note("The %s release's checksums.txt %s; installing it anyway, as allowed", tag, why)
			return nil
		}
		return &UnsignedError{Tag: tag, Why: why}
	}
	var sig limitedBuffer
	sig.limit = maxSignature
	if err := download(fmt.Sprintf("%s/download/%s/checksums.txt.sig", Releases, tag), &sig); err != nil {
		var nf *notFoundError
		if errors.As(err, &nf) {
			return refuse("isn't signed (there's no checksums.txt.sig)")
		}
		return err
	}
	if _, err := minisign.Verify(key, sums, sig.buf); err != nil {
		return refuse("has no valid signature (" + err.Error() + ")")
	}
	return nil
}

// notFoundError is a download that answered 404.
type notFoundError struct{ url string }

func (e *notFoundError) Error() string { return e.url + " answered 404 Not Found" }

// limitedBuffer collects up to limit bytes, and fails a write past that.
type limitedBuffer struct {
	buf   []byte
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(b.buf)+len(p) > b.limit {
		return 0, fmt.Errorf("larger than %d bytes", b.limit)
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

// limitWriter passes up to max bytes to w, and fails a write past that.
type limitWriter struct {
	w         io.Writer
	max, done int64
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.done+int64(len(p)) > l.max {
		return 0, fmt.Errorf("the download is larger than %d bytes", l.max)
	}
	n, err := l.w.Write(p)
	l.done += int64(n)
	return n, err
}

// SetReleaseKey replaces the key checksums.txt is checked against ("" skips the check) and
// returns a function that restores it. For tests in other packages, whose fake releases
// aren't signed.
func SetReleaseKey(key string) (restore func()) {
	old := releaseKey
	releaseKey = key
	return func() { releaseKey = old }
}
