package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rix"
)

// A repo project's rox files: .rox.json (rox's per-project settings) and .rox.sh (its setup
// hook). When the thread's branch has either, rux has rox set the guest up the way rox up does
// for that repo: rox fetches the branch on this host with rix's GitHub token (--clone-here),
// copies it into the guest, applies .rox.json, runs .rox.sh or uses the project image it was
// baked into, and the runner works in that checkout. The guest gets no Git keys or token during
// setup. A branch with neither file gets exactly what it always did: an empty guest, and a
// runner that clones the repo itself.

// roxFiles is what a branch has of rox's project files.
type roxFiles struct {
	Config map[string]any // .rox.json, or nil without one; empty when it doesn't parse (rox reports that)
	Hook   bool           // .rox.sh
	// Skills are the repo's own skills (.claude/skills, .agents/skills), which come with the
	// checkout; SkillsRead is false when they couldn't be listed.
	Skills     []rix.SkillInfo
	SkillsRead bool
}

func (f roxFiles) found() bool { return f.Config != nil || f.Hook }

func (f roxFiles) names() string {
	var n []string
	if f.Config != nil {
		n = append(n, ".rox.json")
	}
	if f.Hook {
		n = append(n, ".rox.sh")
	}
	return strings.Join(n, " and ")
}

// setting is .rox.json's value for key in backend's section, such as container.memory.
func (f roxFiles) setting(backend, key string) (any, bool) {
	section, _ := f.Config[backend].(map[string]any)
	v, ok := section[key]
	return v, ok
}

// readLocalRoxFiles reads a local-directory project's .rox.json, which rox up --local applies.
func readLocalRoxFiles(dir string) roxFiles {
	var f roxFiles
	f.Skills, f.SkillsRead = rix.ListSkillsIn(repoSkillRoots(dir)), true
	if data, err := os.ReadFile(filepath.Join(dir, ".rox.json")); err == nil {
		f.Config = map[string]any{}
		_ = json.Unmarshal(data, &f.Config)
	}
	if _, err := os.Stat(filepath.Join(dir, ".rox.sh")); err == nil {
		f.Hook = true
	}
	return f
}

// gitTokenHelper answers git's credential requests with the token in $RUX_GITHUB_TOKEN.
const gitTokenHelper = `!f() { test "$1" = get && printf 'username=x-access-token\npassword=%s\n' "$RUX_GITHUB_TOKEN"; }; f`

// githubGitURL is where the GitHub token is good, a variable for tests.
var githubGitURL = "https://github.com"

// roxFilesGitTimeout bounds the fetch that looks for the files.
var roxFilesGitTimeout = time.Minute

// readRoxFiles looks for .rox.json and .rox.sh at the tip of branch (the default branch when
// it's empty). It fetches only the tip's commit and trees, with no history and no file
// contents but .rox.json's, into a scratch repository. token, when set, is the GitHub token
// git uses for github.com. It never reaches git's arguments or config files.
func readRoxFiles(repo, branch, token string) (roxFiles, error) {
	var f roxFiles
	scratch, err := os.MkdirTemp("", "rux-roxfiles-")
	if err != nil {
		return f, err
	}
	defer os.RemoveAll(scratch)
	ctx, cancel := context.WithTimeout(context.Background(), roxFilesGitTimeout)
	defer cancel()
	// The user's own credential helpers and prompts stay out of it, as for rox's fetches.
	config := [][2]string{{"credential.helper", ""}}
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if token != "" {
		config = append(config, [2]string{"credential." + githubGitURL + ".helper", gitTokenHelper})
		env = append(env, "RUX_GITHUB_TOKEN="+token)
	}
	env = append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(config)))
	for i, kv := range config {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
	}
	git := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", scratch}, args...)...)
		cmd.Env = env
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(errb.String())
			if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
				msg = msg[i+1:]
			}
			if token != "" {
				msg = strings.ReplaceAll(msg, token, "…")
			}
			if msg == "" {
				msg = err.Error()
			}
			return "", errors.New(msg)
		}
		return out.String(), nil
	}
	ref := "HEAD"
	if branch != "" {
		ref = "refs/heads/" + branch
	}
	for _, args := range [][]string{
		{"init", "--quiet", "--bare"},
		{"remote", "add", "origin", repo},
		// A partial clone: git fetches .rox.json's contents from origin when they're read.
		{"config", "remote.origin.promisor", "true"},
		{"config", "remote.origin.partialclonefilter", "blob:none"},
		{"fetch", "--quiet", "--no-tags", "--depth=1", "--filter=blob:none", "origin", ref},
	} {
		if _, err := git(args...); err != nil {
			return f, err
		}
	}
	names, err := git("ls-tree", "--name-only", "FETCH_HEAD")
	if err != nil {
		return f, err
	}
	for _, name := range strings.Split(names, "\n") {
		switch name {
		case ".rox.sh":
			f.Hook = true
		case ".rox.json":
			f.Config = map[string]any{}
		}
	}
	if tree, err := git("ls-tree", "-r", "-l", "FETCH_HEAD", "--", ".claude/skills", ".agents/skills"); err == nil {
		f.Skills, f.SkillsRead = repoSkillsFromTree(tree, func(p string) string {
			text, _ := git("cat-file", "blob", "FETCH_HEAD:"+p)
			return text
		}), true
	}
	if f.Config != nil {
		text, err := git("cat-file", "blob", "FETCH_HEAD:.rox.json")
		if err != nil {
			return f, err
		}
		_ = json.Unmarshal([]byte(text), &f.Config) // a broken file fails in rox up, with rox's message
	}
	return f, nil
}

// threadRoxFiles reads the thread's branch for rox's files. When it can't, the thread starts
// as it would without them, and the setup log says why.
func (s *server) threadRoxFiles(t *thread, m threadMeta) roxFiles {
	token := ""
	if s.gh.enabled() && strings.HasPrefix(m.Repo, githubGitURL+"/") {
		token, _ = s.gh.tokenFrom(context.Background(), s.vaultFor(&m), m.ID) // without one, a public repo still reads
	}
	where := cmpOr(m.Branch, "the default branch")
	f, err := readRoxFiles(m.Repo, m.Branch, token)
	if err != nil {
		t.event(ruxEv("rux_setup", "text", fmt.Sprintf("couldn't read %s for .rox.json and .rox.sh (%v), so the guest starts without them", where, err)))
		return roxFiles{}
	}
	if f.found() {
		t.event(ruxEv("rux_setup", "text", fmt.Sprintf("found %s on %s, so rox sets the guest up from them", f.names(), where)))
	}
	return f
}

// roxProjectID is the id, and so the checkout folder in the guest's home, that rox gives the
// first project named name in a guest (rox.Slugify and Guest.AddProject).
func roxProjectID(name string) string {
	s := strings.Trim(roxSlugChars.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 40 {
		s = s[:40]
	}
	return cmpOr(strings.TrimRight(s, "-"), "project")
}

var roxSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// hookFailed reports whether a line of rox's output says the project's .rox.sh failed.
func hookFailed(line string) bool {
	return strings.Contains(line, ".rox.sh failed in ") || strings.Contains(line, "failed while running .rox.sh")
}

// hookFailure is the thread's error when .rox.sh failed.
func hookFailure(m threadMeta) string {
	return fmt.Sprintf("the project's .rox.sh failed on %s, so the guest isn't set up; its output is in the setup log above. "+
		"Fix .rox.sh on the branch and start a new thread", cmpOr(m.Branch, "the default branch"))
}
