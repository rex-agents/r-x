package rux

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// GitHub access comes from rix (rix credential github): the token rix stores, or gh's
// login on this machine. The repo picker lists what that account can see, and guests fetch
// the same token on demand through a git credential helper (rux git-credential), so it's
// never written into a guest's disk, config or command line.
//
// The token comes through a vault source like the model keys: a thread's own vault for its
// guest's git credential helper and its branch read, the authority's default vault for the repo
// picker and pull request cards. In a pack that is usually the vault host's rix ("leader").
type github struct {
	off bool
	// fetch reads the token from a vault source; thread is "" for the authority's own use.
	// nil reads this host's rix (tests).
	fetch func(ctx context.Context, vault, thread string) (*rixGitHubCred, error)
	// vault is the authority's default vault source; nil is "local".
	vault func() string

	mu       sync.Mutex
	token    string    // the local vault's token, asked again every few minutes
	tokenAt  time.Time //
	ident    *ghIdent  // the commit identity for identTok
	identTok string
	repos    []ghRepo
	reposAt  time.Time
	reposErr error
	loading  chan struct{} // closed when the in-flight fetch finishes

	prs prCache // pull request cards (github_pr.go)
}

type ghIdent struct {
	Login string `json:"login"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type ghRepo struct {
	Name          string `json:"name"` // owner/name
	Private       bool   `json:"private"`
	Pushed        string `json:"pushed"`
	DefaultBranch string `json:"default_branch"`
	Description   string `json:"description,omitempty"`
}

// hostGitIdentity is the user's global git user.name and user.email on this machine,
// empty when either is unset. It's a variable so tests can replace it.
var hostGitIdentity = func() (name, email string) {
	get := func(key string) string {
		out, err := exec.Command("git", "config", "--global", "--get", key).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	return get("user.name"), get("user.email")
}

func (g *github) enabled() bool { return g != nil && !g.off }

var ghClient = &http.Client{Timeout: 30 * time.Second}

// ghRESTURL is GitHub's REST API; a variable so tests can point it at a fake.
var ghRESTURL = "https://api.github.com/"

// api GETs a GitHub REST path (or a full URL) with token, decoding JSON into v, and
// returns the next page's URL from the Link header.
func ghAPI(token, path string, v any) (string, error) {
	u := path
	if !strings.HasPrefix(u, "https://") {
		u = ghRESTURL + strings.TrimPrefix(path, "/")
	}
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := ghClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("GitHub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e struct{ Message string }
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Message == "" {
			e.Message = resp.Status
		}
		return "", fmt.Errorf("GitHub %s: %s", strings.SplitN(strings.TrimPrefix(path, "/"), "?", 2)[0], e.Message)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return "", fmt.Errorf("GitHub: %w", err)
	}
	return nextLink(resp.Header.Get("Link")), nil
}

func nextLink(link string) string {
	for _, part := range strings.Split(link, ",") {
		if url, rel, ok := strings.Cut(part, ";"); ok && strings.Contains(rel, `rel="next"`) {
			return strings.Trim(strings.TrimSpace(url), "<>")
		}
	}
	return ""
}

// defaultVault is the vault source for the authority's own GitHub use.
func (g *github) defaultVault() string {
	if g.vault == nil {
		return "local"
	}
	return g.vault()
}

// tokenFrom is the token from a vault source. The local one is asked again every few minutes,
// in case it changed or gh refreshed it. Others are asked every time: the leader vault keeps
// what the vault host answered in memory for its TTL, and tells the vault host which thread
// used it, so its audit names every thread.
func (g *github) tokenFrom(ctx context.Context, vault, thread string) (string, error) {
	fetch := func() (*rixGitHubCred, error) {
		if g.fetch == nil {
			return rixGitHubCredential()
		}
		return g.fetch(ctx, vault, thread)
	}
	if vault != "local" {
		c, err := fetch()
		if err != nil {
			return "", err
		}
		return c.Password, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.token == "" || time.Since(g.tokenAt) > 5*time.Minute {
		c, err := fetch()
		if err != nil {
			g.token = ""
			return "", err
		}
		g.token, g.tokenAt = c.Password, time.Now()
	}
	return g.token, nil
}

// credential returns the token from a vault source for a thread ("" for the authority's own
// use) and the commit identity for that account.
func (g *github) credential(ctx context.Context, vault, thread string) (string, *ghIdent, error) {
	token, err := g.tokenFrom(ctx, vault, thread)
	if err != nil {
		return "", nil, err
	}
	g.mu.Lock()
	ident := g.ident
	if g.identTok != token {
		ident = nil
	}
	g.mu.Unlock()
	if ident == nil {
		var u struct {
			ID    int64  `json:"id"`
			Login string `json:"login"`
			Name  string `json:"name"`
		}
		if _, err := ghAPI(token, "user", &u); err != nil {
			return "", nil, err
		}
		name := u.Name
		if name == "" {
			name = u.Login
		}
		ident = &ghIdent{Login: u.Login, Name: name, Email: fmt.Sprintf("%d+%s@users.noreply.github.com", u.ID, u.Login)}
		g.mu.Lock()
		g.ident, g.identTok = ident, token
		g.mu.Unlock()
	}
	return token, ident, nil
}

// listRepos returns the cached repo list, refreshing it in the background once
// it's a few minutes old. The first call waits for the fetch.
func (g *github) listRepos() ([]ghRepo, error) {
	g.mu.Lock()
	if time.Since(g.reposAt) > 3*time.Minute && g.loading == nil {
		done := make(chan struct{})
		g.loading = done
		go func() { g.fetchRepos(); close(done) }()
	}
	if wait := g.loading; g.repos == nil && wait != nil {
		g.mu.Unlock()
		<-wait
		g.mu.Lock()
	}
	defer g.mu.Unlock()
	return g.repos, g.reposErr
}

func (g *github) fetchRepos() {
	repos, err := func() ([]ghRepo, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		token, err := g.tokenFrom(ctx, g.defaultVault(), "")
		if err != nil {
			return nil, err
		}
		repos := []ghRepo{}
		next := "user/repos?sort=pushed&per_page=100&affiliation=owner,collaborator,organization_member"
		for page := 0; next != "" && page < 50; page++ {
			var batch []struct {
				FullName      string `json:"full_name"`
				Private       bool   `json:"private"`
				PushedAt      string `json:"pushed_at"`
				DefaultBranch string `json:"default_branch"`
				Description   string `json:"description"`
			}
			if next, err = ghAPI(token, next, &batch); err != nil {
				return nil, err
			}
			for _, r := range batch {
				repos = append(repos, ghRepo{Name: r.FullName, Private: r.Private, Pushed: r.PushedAt,
					DefaultBranch: r.DefaultBranch, Description: r.Description})
			}
		}
		return repos, nil
	}()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loading = nil
	if err != nil {
		log.Printf("listing GitHub repos: %v", err)
		g.reposErr = err
		if g.repos == nil {
			g.reposAt = time.Time{}
		}
		return
	}
	g.repos, g.reposAt, g.reposErr = repos, time.Now(), nil
}

func (s *server) handleRepos(w http.ResponseWriter, r *http.Request) {
	if !s.gh.enabled() {
		writeJSONResp(w, 200, map[string]any{"enabled": false, "repos": []ghRepo{}})
		return
	}
	repos, err := s.gh.listRepos()
	resp := map[string]any{"enabled": true, "repos": repos}
	if repos == nil {
		resp["repos"] = []ghRepo{}
	}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSONResp(w, 200, resp)
}

// handleGitCredential serves the runner's git credential helper. It's on the
// runner listener and needs the thread's token, like /runner.
func (s *server) handleGitCredential(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.URL.Query().Get("thread"))
	if t == nil {
		http.Error(w, "forbidden", 403)
		return
	}
	t.mu.Lock()
	tok, gone, meta := t.meta.Token, t.meta.Status == "destroyed", t.meta
	t.mu.Unlock()
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if gone || subtle.ConstantTimeCompare([]byte(auth), []byte(tok)) != 1 {
		http.Error(w, "forbidden", 403)
		return
	}
	if !s.gh.enabled() {
		http.Error(w, "GitHub access is off (rux serve --github=false)", 404)
		return
	}
	// A read-only agent can't push: it gets the token only to clone, and not at all when it
	// works in a worktree of its task's checkout.
	if meta.ReadOnly && !t.readOnlyGitAllowed() {
		http.Error(w, "a read-only agent gets a GitHub credential only for its clone, which is past", 403)
		return
	}
	// The thread's vault: the vault host's token for a thread on the leader vault, never this
	// host's instead.
	token, ident, err := s.gh.credential(r.Context(), s.vaultFor(&meta), meta.ID)
	if err != nil {
		log.Printf("git credential for thread %s: %v", meta.ID, err)
		http.Error(w, "rux has no GitHub token for this thread: "+err.Error(), 502)
		return
	}
	name, email := ident.Name, ident.Email
	if n, e := hostGitIdentity(); n != "" && e != "" {
		name, email = n, e // the user's own git config beats the GitHub-derived identity
	}
	writeJSONResp(w, 200, map[string]any{"username": "x-access-token", "password": token,
		"name": name, "email": email, "login": ident.Login})
}

// readOnlyGitWindow and readOnlyGitAnswers bound a read-only agent's GitHub credentials: its
// runner asks once for the commit identity and git asks once for the clone, which starts as the
// runner does; one more allows a retry.
var (
	readOnlyGitWindow  = 2 * time.Minute
	readOnlyGitAnswers = 3
)

// readOnlyGitAllowed reports whether a read-only agent may have a GitHub credential now, and
// counts the answer when it may. The window is the authority's own: it opens when the runner
// first connects or first asks, whichever comes first, and closes after readOnlyGitWindow or
// readOnlyGitAnswers answers, for good. A worktree agent never gets one, and a reported
// checkout closes the window early.
func (t *thread) readOnlyGitAllowed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := &t.meta
	if m.Worktree != "" || m.CheckedOut {
		return false
	}
	now := time.Now()
	if m.GitOpened.IsZero() {
		m.GitOpened = now
	}
	if now.Sub(m.GitOpened) > readOnlyGitWindow || m.GitAnswers >= readOnlyGitAnswers {
		return false
	}
	m.GitAnswers++
	t.saveMeta()
	return true
}
