package authtui

import (
	"net/url"
	"sort"
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/chatview"
)

// Agent links (authapi/links.go) in a conversation: the authority resolves each ref once (GET
// /api/links), and the pack keeps its status live. Opening one shows that agent's conversation;
// esc comes back to the one it was in.

// Links is GET /api/links: each ref resolved.
func (c *Client) Links(refs []string) ([]authapi.AgentLink, error) {
	q := url.Values{"ref": refs}
	var out []authapi.AgentLink
	err := c.do("GET", "/api/links?"+q.Encode(), nil, &out)
	return out, err
}

// linksMsg is what a GET /api/links brought.
type linksMsg struct {
	refs  []string
	links []authapi.AgentLink
	err   error
}

// linkCache holds the links resolved so far, and the refs the transcript asked about since.
type linkCache struct {
	got      map[string]authapi.AgentLink
	want     map[string]bool
	inflight bool

	prs        map[string]prItem // pull requests, by authapi.PRKey
	prWant     map[string]prWant
	prInflight bool
}

// lookup is chatview's Conv.Links: the link as resolved, with its live status from pack.
func (lc *linkCache) lookup(pack *authapi.Pack) func(string) (authapi.AgentLink, bool) {
	return func(ref string) (authapi.AgentLink, bool) {
		l, ok := lc.got[ref]
		if !ok {
			if lc.want == nil {
				lc.want = map[string]bool{}
			}
			lc.want[ref] = true
			return l, false
		}
		return liveLink(l, pack), true
	}
}

// fetch asks the authority about the refs wanted, one request at a time; nil when there are none.
func (lc *linkCache) fetch(c *Client) tea.Cmd {
	if lc.inflight || len(lc.want) == 0 {
		return nil
	}
	refs := make([]string, 0, len(lc.want))
	for r := range lc.want {
		refs = append(refs, r)
	}
	sort.Strings(refs)
	lc.want, lc.inflight = nil, true
	return func() tea.Msg {
		ls, err := c.Links(refs)
		return linksMsg{refs, ls, err}
	}
}

// apply keeps what a fetch brought. A failed fetch marks its refs unresolved for good rather than
// asking again on every frame.
func (lc *linkCache) apply(msg linksMsg) {
	lc.inflight = false
	if lc.got == nil {
		lc.got = map[string]authapi.AgentLink{}
	}
	for i, r := range msg.refs {
		switch {
		case msg.err == nil && i < len(msg.links):
			lc.got[r] = msg.links[i]
		default:
			lc.got[r] = authapi.AgentLink{Ref: r, State: authapi.LinkMissing, Error: "couldn't ask the authority"}
		}
	}
}

// liveLink is l with its thread's status as the pack has it now.
func liveLink(l authapi.AgentLink, pack *authapi.Pack) authapi.AgentLink {
	if pack == nil || l.State != authapi.LinkOK || l.Thread == "" {
		return l
	}
	for _, a := range pack.Authorities {
		for _, t := range a.Threads {
			if t.ID != l.Thread {
				continue
			}
			if t.Archived {
				l.State, l.Status = authapi.LinkArchived, "archived"
				return l
			}
			l.Status, l.Updated = t.Status, cmpOr(t.Updated, l.Updated)
			if l.Sub != "" {
				if s := subOf(&t, l.Sub); s != nil {
					l.Status = s.Status
				}
			}
			return l
		}
	}
	return l
}

// linkStop is a conversation a link was opened from, for esc to come back to.
type linkStop struct {
	thread, sub string
	tg          Target   // rux agent's target then
	mgr         *mgrConv // the authority TUI's not-yet-started manager or lead, if that was open
	sel         int      // the link that was opened
	docked      bool     // it was the list's docked panel
}

// openable says why l can't be opened, or "" when it can.
func openable(l authapi.AgentLink, known bool) string {
	switch {
	case !known:
		return "Still looking that link up"
	case l.State == authapi.LinkMissing:
		return "That agent wasn't found"
	case l.State == authapi.LinkArchived:
		return "That agent is archived"
	case l.Thread == "":
		return "That agent hasn't started yet"
	}
	return ""
}

// linkQuote is the quote link i of the view points at.
func linkQuote(v *chatview.View, i int) string {
	if ls := v.Links(); i >= 0 && i < len(ls) {
		return ls[i].Quote
	}
	return ""
}

// openLink opens link a of the open conversation, keeping the way back.
func (m *Model) openLink(a chatview.Action) tea.Cmd {
	l, known := m.links.lookup(&m.pack)(a.Text)
	if why := openable(l, known); why != "" {
		m.flash = why
		m.chat.Flash = why
		return nil
	}
	m.linkBack = append(m.linkBack, linkStop{thread: m.convID, sub: m.convSub, mgr: m.mgr, sel: a.Index})
	quote := linkQuote(m.chat, a.Index)
	if m.opts.Simple {
		m.linkBack = m.linkBack[:len(m.linkBack)-1]
	}
	cmd := m.openConv(l.Thread, l.Sub)
	m.chat.Highlight(quote)
	return cmd
}

// linkReturn is esc in a conversation an agent link opened: back to the one it was opened from.
func (m *Model) linkReturn() (tea.Cmd, bool) {
	n := len(m.linkBack)
	if n == 0 {
		return nil, false
	}
	st := m.linkBack[n-1]
	m.linkBack = m.linkBack[:n-1]
	if st.mgr != nil {
		m.mgr, m.convID, m.convSub, m.tab = st.mgr, "", "", tabThread
		m.layoutConversation()
		m.repaint()
		return m.chat.Focus(), true
	}
	cmd := m.openConv(st.thread, st.sub)
	m.chat.FocusLink(st.sel)
	if st.docked {
		if m.tab, m.dockFocus = tabPack, true; !m.docked() {
			m.tab, m.dockFocus = tabThread, false
		}
	}
	return cmd, true
}

// linkChip is the footer's hint for the conversation's agent links, "" when it has none.
func (m *Model) linkChip() string {
	if len(m.chat.Links()) == 0 {
		return ""
	}
	return chip("ctrl+g", "links")
}

// linkBackName is what esc goes back to from a conversation a link opened.
func (m *Model) linkBackName() string {
	st := m.linkBack[len(m.linkBack)-1]
	switch {
	case st.mgr != nil && st.mgr.lead:
		return "lead"
	case st.mgr != nil:
		return "manager"
	case st.sub != "":
		return "sub-agent"
	}
	if t := m.threadByID(st.thread); t != nil {
		return role(t)
	}
	return "conversation"
}

// Pull request cards (authapi/pr.go): the authority fetches each PR from GitHub (GET
// /api/github/pr); a card drawn again after prStale asks again, and the authority's own cache
// keeps that cheap.
const prStale = time.Minute

// PR is GET /api/github/pr: a pull request's card. refresh asks the authority to look again
// unless it just did.
func (c *Client) PR(repo string, number int, refresh bool) (authapi.PullRequest, error) {
	q := url.Values{"repo": {repo}, "number": {strconv.Itoa(number)}}
	if refresh {
		q.Set("refresh", "1")
	}
	var out authapi.PullRequest
	err := c.do("GET", "/api/github/pr?"+q.Encode(), nil, &out)
	return out, err
}

// prsMsg is what a round of GET /api/github/pr brought, by PR key.
type prsMsg struct {
	got map[string]authapi.PullRequest
}

type prItem struct {
	pr      authapi.PullRequest
	at      time.Time
	retried bool // asked again once for a mergeability GitHub hadn't worked out
}

type prWant struct {
	repo    string
	number  int
	refresh bool
}

// prLookup is chatview's Conv.PRs: the PR as fetched; a card not known yet, or stale, is wanted.
func (lc *linkCache) prLookup() func(string, int) (authapi.PullRequest, bool) {
	return func(repo string, n int) (authapi.PullRequest, bool) {
		k := authapi.PRKey(repo, n)
		it, ok := lc.prs[k]
		unknown := ok && !it.retried && it.pr.Mergeable == authapi.PRUnknown && time.Since(it.at) > 6*time.Second
		if unknown {
			it.retried = true
			lc.prs[k] = it
		}
		if !ok || unknown || time.Since(it.at) > prStale {
			if lc.prWant == nil {
				lc.prWant = map[string]prWant{}
			}
			lc.prWant[k] = prWant{repo, n, ok}
		}
		return it.pr, ok
	}
}

// fetchPRs asks the authority about the PRs wanted, a round at a time; nil when there are none.
func (lc *linkCache) fetchPRs(c *Client) tea.Cmd {
	if lc.prInflight || len(lc.prWant) == 0 {
		return nil
	}
	want := lc.prWant
	lc.prWant, lc.prInflight = nil, true
	return func() tea.Msg {
		got := map[string]authapi.PullRequest{}
		for k, w := range want {
			pr, err := c.PR(w.repo, w.number, w.refresh)
			if err != nil {
				pr = authapi.PullRequest{Repo: w.repo, Number: w.number, URL: authapi.PRURL(w.repo, w.number), Error: "couldn't ask the authority"}
			}
			got[k] = pr
		}
		return prsMsg{got}
	}
}

// applyPRs keeps what a round brought. A PR that was known and now failed keeps what it showed.
func (lc *linkCache) applyPRs(msg prsMsg) {
	lc.prInflight = false
	if lc.prs == nil {
		lc.prs = map[string]prItem{}
	}
	for k, pr := range msg.got {
		if old, ok := lc.prs[k]; ok && pr.State == "" && old.pr.State != "" {
			pr = old.pr
		}
		lc.prs[k] = prItem{pr: pr, at: time.Now(), retried: lc.prs[k].retried}
	}
}

// handle keeps what a links or PR fetch brought; false for any other message.
func (lc *linkCache) handle(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case linksMsg:
		lc.apply(msg)
	case prsMsg:
		lc.applyPRs(msg)
	default:
		return false
	}
	return true
}

// fetchAll asks about the agent links and PRs the transcript drew but doesn't know.
func (lc *linkCache) fetchAll(c *Client) tea.Cmd {
	a, b := lc.fetch(c), lc.fetchPRs(c)
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return tea.Batch(a, b)
}
