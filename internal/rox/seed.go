package rox

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/sys"
)

// --clone-here: the launcher fetches the project, with the Git access it has, and copies the
// branch into the guest as a Git bundle. The guest never reaches the Git server while it's set
// up, so it needs no SSH keys and no token, and a private repository works the same as a public
// one. The checkout's origin is still the real remote, for whatever Git access the guest gets later.

// gitTokenHelper is a Git credential helper that answers with the token in $ROX_GITHUB_TOKEN.
const gitTokenHelper = `!f() { test "$1" = get && printf 'username=x-access-token\npassword=%s\n' "$ROX_GITHUB_TOKEN"; }; f`

// githubHTTPS reports whether url is a GitHub repository over HTTPS.
func githubHTTPS(url string) bool {
	return strings.HasPrefix(url, "https://github.com/") && githubRepoURL.MatchString(url)
}

// rixGitHubToken is the GitHub token rix keeps on this machine.
func rixGitHubToken() (string, error) {
	if _, err := sys.R.LookPath("rix"); err != nil {
		return "", err
	}
	out, err := sys.Output("rix", "credential", "github", "--json")
	if err != nil {
		return "", err
	}
	var cred struct{ Password string }
	if err := json.Unmarshal([]byte(out), &cred); err != nil || cred.Password == "" {
		return "", errors.New("rix has no GitHub token")
	}
	return cred.Password, nil
}

// checkCloneHere rejects --clone-here where there's nothing for this machine to fetch.
func checkCloneHere(o *UpOptions, src *Source, checkout string) error {
	switch {
	case !o.CloneHere:
		return nil
	case checkout != "":
		return errors.New("--local already copies this checkout into the guest, so it can't be combined with --clone-here")
	case src == nil:
		return errors.New("--clone-here copies a project into the guest. Name one with --repo, or run from a checkout")
	}
	return nil
}

// seedCheckout makes workspace in the guest a checkout of the mirrored branch. It sends only the
// commits the guest lacks, so a project image's checkout gets just what's new since it was built.
func seedCheckout(g *Guest, workspace string, src *Source, b *Branch) error {
	if b == nil || b.Mirror == "" || b.Commit == "" {
		return errors.New("--clone-here has no fetched branch to copy into the guest")
	}
	listed, err := guestRun(g, []string{"bash", "-c", `git -C "$1" for-each-ref --format='%(objectname)' 2>/dev/null || true`, "rox", workspace}, "", 60*time.Second)
	if err != nil {
		return err
	}
	var excluded strings.Builder
	if have := strings.Fields(listed); len(have) > 0 {
		checked, err := sys.OutputWith(sys.Cmd{Argv: []string{"git", "-C", b.Mirror, "cat-file", "--batch-check=%(objectname) %(objecttype)"},
			Input: strings.Join(have, "\n") + "\n"})
		if err != nil {
			return err
		}
		for _, line := range sys.Lines(checked) {
			if strings.HasSuffix(line, " commit") {
				excluded.WriteString("^" + strings.Fields(line)[0] + "\n")
			}
		}
	}
	countOut, err := sys.OutputWith(sys.Cmd{Argv: []string{"git", "-C", b.Mirror, "rev-list", "--count", "--stdin", b.Commit}, Input: excluded.String()})
	if err != nil {
		return err
	}
	ref := branchCacheRef(src.Branch)
	bundle := ""
	if missing, _ := strconv.Atoi(countOut); missing > 0 {
		scratch, err := os.MkdirTemp("", "rox-seed-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(scratch)
		file := filepath.Join(scratch, "branch.bundle")
		if _, err := sys.Run(sys.Cmd{Argv: []string{"git", "-C", b.Mirror, "bundle", "create", "--quiet", file, ref, "--stdin"}, Input: excluded.String()}); err != nil {
			return err
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		bundle = path.Join(g.Base(), "seed.bundle")
		_, err = sys.Run(sys.Cmd{Argv: remoteCommand(g, []string{"bash", "-c", `umask 077; mkdir -p "${1%/*}" && cat > "$1"`, "rox", bundle}, "", false), Stdin: f})
		f.Close()
		if err != nil {
			return err
		}
	}
	_, err = guestStage(g, "seed", stageOpts{Timeout: 30 * time.Minute}, workspace, src.URL, src.Branch, b.Commit, bundle, ref)
	return err
}
