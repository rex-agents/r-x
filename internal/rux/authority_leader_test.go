package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rex-agents/r-x/internal/rux/quorum"
)

// leaderPack is a three-member pack: a leads, b and c are members.
func leaderPack(t *testing.T) (a, b, c *testAuthority) {
	t.Helper()
	rix := &fakeRix{vals: map[string]string{}}
	a = newTestAuthority(t, "a", &hostVault{base: rix, local: newLocalVault()})
	b = newTestAuthority(t, "b", rix)
	c = newTestAuthority(t, "c", rix)
	if err := a.s.node.Create(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a leads", 10*time.Second, func() bool { return a.s.node.IsLeader() })
	for _, m := range []*testAuthority{b, c} {
		waitUntil(t, "invite", 10*time.Second, func() bool { _, _, err := a.s.node.Invite(); return err == nil })
		code, _, _ := a.s.node.Invite()
		if err := m.s.node.Join(context.Background(), a.qURL, code); err != nil {
			t.Fatal(err)
		}
	}
	waitUntil(t, "every member follows a", 15*time.Second, func() bool {
		for _, m := range []*testAuthority{b, c} {
			if l, _ := m.s.node.Leader(); l != "a" || m.s.node.Term() != a.s.node.Term() {
				return false
			}
		}
		return len(a.pack(t).Authorities) == 3
	})
	return a, b, c
}

// connectedThread is a thread on ta, in project, whose runner is connected: what it's sent
// lands on the returned channel.
func connectedThread(t *testing.T, ta *testAuthority, id, project string) (*thread, chan wireMsg) {
	t.Helper()
	th := taskThread(t, ta.s, threadMeta{ID: id, Title: "work " + id, Project: project, Token: id + "-tok", Status: "idle", Connected: true, PromptSent: true})
	send := make(chan wireMsg, 16)
	th.mu.Lock()
	th.send = send
	th.mu.Unlock()
	ta.s.node.NotifyChange()
	return th, send
}

func waitInPack(t *testing.T, via *testAuthority, id, owner string) {
	t.Helper()
	waitUntil(t, id+" on "+owner+" in "+via.s.authName()+"'s pack", 10*time.Second, func() bool { return via.s.ownerOf(context.Background(), id) == owner })
}

func post(t *testing.T, url, body string, hdr http.Header) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func gotMsg(t *testing.T, ch chan wireMsg, kind string) wireMsg {
	t.Helper()
	select {
	case m := <-ch:
		if m.T != kind {
			t.Fatalf("the runner got %q, want %q", m.T, kind)
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatalf("the runner got no %s", kind)
	}
	return wireMsg{}
}

// waitQueued waits for a message to th to be queued for its runner (its rux_queued event).
func waitQueued(t *testing.T, th *thread, text string) {
	t.Helper()
	waitUntil(t, "the message "+text+" queued", 5*time.Second, func() bool { return queuedHas(th, text) })
}

func queuedHas(th *thread, text string) bool {
	th.mu.Lock()
	defer th.mu.Unlock()
	for _, e := range th.events {
		if bytes.Contains(e, []byte(`"rux_queued"`)) && bytes.Contains(e, []byte(text)) {
			return true
		}
	}
	return false
}

func noMsg(t *testing.T, ch chan wireMsg, what string) {
	t.Helper()
	select {
	case m := <-ch:
		t.Errorf("%s reached the runner: %+v", what, m)
	default:
	}
}

func leaderActs(t *testing.T, ta *testAuthority) []leaderAct {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(ta.s.dataDir, "quorum-leader-acts.jsonl"))
	var out []leaderAct
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var a leaderAct
		if json.Unmarshal(line, &a) == nil {
			out = append(out, a)
		}
	}
	return out
}

func memberHdr(ta *testAuthority, term uint64) http.Header {
	h := ta.s.node.AuthHeader().Clone()
	if term > 0 {
		h.Set(quorum.LeaderTermHeader, strconv.FormatUint(term, 10))
	}
	return h
}

// The pack leader acts on a member's thread for its user: its messages, interrupts and archive go
// through to the member that runs it, which audits them. Another member stays read-only, and
// neither its credential, a stale term nor a guest's thread token gets an action through.
func TestLeaderActsOnMembersThreads(t *testing.T) {
	a, b, c := leaderPack(t)
	th, runner := connectedThread(t, b, "TB", "")
	waitInPack(t, a, "TB", "b")
	waitInPack(t, c, "TB", "b")
	url := "/api/threads/TB"

	// The leader messages, interrupts and archives b's thread.
	if code, body := post(t, a.app.URL+url+"/messages", `{"text":"from the leader"}`, nil); code/100 != 2 {
		t.Fatalf("message through the leader: %d %s", code, body)
	}
	waitQueued(t, th, "from the leader")
	if code, body := post(t, a.app.URL+url+"/interrupt", `{}`, nil); code/100 != 2 {
		t.Fatalf("interrupt through the leader: %d %s", code, body)
	}
	gotMsg(t, runner, "interrupt")

	// Another member is refused, and told where to act on it.
	code, body := post(t, c.app.URL+url+"/messages", `{"text":"from c"}`, nil)
	if code != 403 || !strings.Contains(body, "authority b") || !strings.Contains(body, "pack leader a") {
		t.Errorf("message through member c: %d %s", code, body)
	}
	// On b's quorum listener, c's own credential doesn't act, with or without the leader's term.
	term := a.s.node.Term()
	for _, h := range []http.Header{memberHdr(c, 0), memberHdr(c, term)} {
		if code, body := post(t, b.qURL+"/quorum/act"+url+"/messages", `{"text":"c forges"}`, h); code != 403 {
			t.Errorf("c's credential on b's /quorum/act: %d %s", code, body)
		}
	}
	// Nor does the leader's credential without its term, in an older term, or a term to come.
	for _, tm := range []uint64{0, term - 1, term + 5} {
		if code, body := post(t, b.qURL+"/quorum/act"+url+"/messages", `{"text":"stale"}`, memberHdr(a, tm)); code != 403 {
			t.Errorf("a's credential with term %d: %d %s", tm, code, body)
		}
	}
	// A guest's thread token isn't a member credential, wherever it's sent.
	tok := http.Header{"Authorization": {"Bearer " + th.meta.Token}}
	for _, u := range []string{b.qURL + "/quorum/act" + url + "/messages", b.qURL + "/quorum/proxy" + url + "/messages", b.qURL + "/quorum/mcp"} {
		tok.Set(quorum.LeaderTermHeader, strconv.FormatUint(term, 10))
		if code, body := post(t, u, `{"text":"guest","name":"send_message","thread_id":"TB","as":"lead"}`, tok); code != 401 && code != 403 {
			t.Errorf("a guest token on %s: %d %s", u, code, body)
		}
	}
	tok = http.Header{"Authorization": {"Bearer " + th.meta.Token}}
	for _, u := range []string{a.guest.URL + url + "/messages", b.guest.URL + url + "/messages"} {
		if code, _ := post(t, u, `{"text":"guest"}`, tok); code/100 == 2 {
			t.Errorf("a guest token on %s acted: %d", u, code)
		}
	}
	// Routes the leader doesn't act on stay on b, even from the leader.
	req, _ := http.NewRequest("PUT", a.app.URL+url+"/share", strings.NewReader(`{"login":"x@example.com","shared":true}`))
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 403 {
		t.Errorf("share through the leader: %v %v", resp, err)
	}
	noMsg(t, runner, "a refused request")
	for _, text := range []string{"from c", "c forges", "stale", "guest"} {
		if queuedHas(th, text) {
			t.Errorf("a refused message (%q) was queued", text)
		}
	}

	if code, body := post(t, a.app.URL+url+"/archive", `{}`, nil); code != 200 {
		t.Fatalf("archive through the leader: %d %s", code, body)
	}
	if !th.view().Archived {
		t.Error("the leader's archive didn't archive b's thread")
	}

	// b audited who did what, the refusals included.
	acts := leaderActs(t, b)
	ok := map[string]bool{}
	refused := 0
	for _, x := range acts {
		if x.Thread != "TB" {
			t.Errorf("audit entry for %q", x.Thread)
		}
		if x.Leader == "a" && x.Term == term && x.Status/100 == 2 && x.Error == "" {
			ok[x.Action] = true
		}
		if x.Status == 403 && x.Error != "" {
			refused++
		}
	}
	for _, want := range []string{"POST /api/threads/TB/messages", "POST /api/threads/TB/interrupt", "POST /api/threads/TB/archive"} {
		if !ok[want] {
			t.Errorf("no audit of the leader's %s: %+v", want, acts)
		}
	}
	if refused < 5 {
		t.Errorf("the refusals aren't audited (%d): %+v", refused, acts)
	}
}

// The leader's project manager acts on a thread of its project that a member runs, with its MCP
// tools; a manager on another member gets an error saying where to act instead, and quickly.
func TestLeaderManagerToolsOnMembersThread(t *testing.T) {
	a, b, c := leaderPack(t)
	th, runner := connectedThread(t, b, "TW", "acme/shop")
	connectedThread(t, b, "TX", "other/repo")
	waitUntil(t, "b's threads in a's and c's pack, with their projects", 10*time.Second, func() bool {
		for _, via := range []*testAuthority{a, c} {
			p, _ := via.s.packSource().Pack(context.Background())
			n := 0
			for _, x := range p.Authorities {
				for _, t := range x.Threads {
					if (t.ID == "TW" && t.Project == "acme/shop") || t.ID == "TX" {
						n++
					}
				}
			}
			if n != 2 {
				return false
			}
		}
		return true
	})
	mgr := taskThread(t, a.s, threadMeta{ID: "MA", Kind: "manager", Project: "acme/shop", Token: "MA-tok", Status: "idle"})
	call := func(s *server, boss *thread, name, args string) (string, error) {
		out, err := s.callManagerTool(boss, name, json.RawMessage(args))
		b, _ := json.Marshal(out)
		return string(b), err
	}
	if out, err := call(a.s, mgr, "send_message", `{"thread_id":"TW","text":"from the manager"}`); err != nil || !strings.Contains(out, "Sent") {
		t.Fatalf("send_message from the leader's manager: %s %v", out, err)
	}
	waitQueued(t, th, "from the manager")
	if out, err := call(a.s, mgr, "interrupt_thread", `{"thread_id":"TW"}`); err != nil || !strings.Contains(out, "Interrupted") {
		t.Fatalf("interrupt_thread: %s %v", out, err)
	}
	gotMsg(t, runner, "interrupt")
	// Outside its project, it's no worker of the manager's, there or here.
	if out, err := call(a.s, mgr, "send_message", `{"thread_id":"TX","text":"x"}`); err == nil {
		t.Errorf("the manager messaged another project's thread: %s", out)
	}
	// A manager on member c is refused, without waiting on anything, and told where to act.
	mgrC := taskThread(t, c.s, threadMeta{ID: "MC", Kind: "manager", Project: "acme/shop", Token: "MC-tok", Status: "idle"})
	start := time.Now()
	_, err := call(c.s, mgrC, "remove_thread", `{"thread_id":"TW"}`)
	if err == nil || !strings.Contains(err.Error(), "authority b") || !strings.Contains(err.Error(), "pack leader (a)") || time.Since(start) > 3*time.Second {
		t.Errorf("remove_thread from c's manager: %v after %s", err, time.Since(start))
	}
	noMsg(t, runner, "c's manager")
	if out, err := call(a.s, mgr, "remove_thread", `{"thread_id":"TW"}`); err != nil || !strings.Contains(out, "Archived") {
		t.Fatalf("remove_thread from the leader's manager: %s %v", out, err)
	}
	if !th.view().Archived {
		t.Error("remove_thread didn't archive b's thread")
	}
	var mcp []leaderAct
	for _, x := range leaderActs(t, b) {
		if strings.HasPrefix(x.Action, "mcp ") && x.Leader == "a" && x.As == "manager acme/shop" && x.Error == "" {
			mcp = append(mcp, x)
		}
	}
	if len(mcp) < 3 {
		t.Errorf("the manager's tool calls aren't audited on b: %+v", leaderActs(t, b))
	}
}

// After leadership moves, the authority that led is a member like any other: its app refuses to
// act on another member's thread, and b refuses its credential in the term it led in.
func TestExLeaderCantAct(t *testing.T) {
	a, b, _ := leaderPack(t)
	th, runner := connectedThread(t, b, "TB", "")
	waitInPack(t, a, "TB", "b")
	old := a.s.node.Term()
	if err := a.s.node.Promote(context.Background(), "c"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "c leads, as b sees it", 15*time.Second, func() bool { l, _ := b.s.node.Leader(); return l == "c" && !a.s.node.IsLeader() })
	b.s.node.NotifyChange()
	waitInPack(t, a, "TB", "b")
	if code, body := post(t, a.app.URL+"/api/threads/TB/messages", `{"text":"ex-leader"}`, nil); code != 403 || !strings.Contains(body, "pack leader c") {
		t.Errorf("message through the ex-leader: %d %s", code, body)
	}
	if code, body := post(t, b.qURL+"/quorum/act/api/threads/TB/messages", `{"text":"ex-leader"}`, memberHdr(a, old)); code != 403 || !strings.Contains(body, "term") {
		t.Errorf("the ex-leader's credential in its old term: %d %s", code, body)
	}
	noMsg(t, runner, "the ex-leader's message")
	if queuedHas(th, "ex-leader") {
		t.Error("the ex-leader's message was queued")
	}
}

// A tool call on another authority that doesn't answer fails within the timeout, saying which
// authority and address didn't answer.
func TestRemoteToolTimeout(t *testing.T) {
	a, b, _ := leaderPack(t)
	connectedThread(t, b, "TW", "acme/shop")
	waitInPack(t, a, "TW", "b")
	mgr := taskThread(t, a.s, threadMeta{ID: "MA", Kind: "manager", Project: "acme/shop", Token: "MA-tok", Status: "idle"})
	defer func(d time.Duration) { remoteToolTimeout = d }(remoteToolTimeout)
	remoteToolTimeout = 300 * time.Millisecond
	// b's quorum listener stops, and something on its address takes requests but never answers.
	addr := b.qln.Addr().String()
	b.cancel()
	waitUntil(t, "b's quorum listener to close", 5*time.Second, func() bool {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return false
		}
		hang := make(chan struct{})
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-hang })}
		go srv.Serve(ln)
		t.Cleanup(func() { close(hang); srv.Close() })
		return true
	})
	start := time.Now()
	_, err := a.s.callManagerTool(mgr, "send_message", json.RawMessage(`{"thread_id":"TW","text":"x"}`))
	if err == nil || !strings.Contains(err.Error(), "authority b didn't answer") || time.Since(start) > 5*time.Second {
		t.Errorf("a call to an authority that doesn't answer: %v after %s", err, time.Since(start))
	}
}

// The web app on the pack leader offers a member's thread's actions; on another member, the
// thread is read-only, and says where to act on it.
func TestWebLeaderActsOnMembersThread(t *testing.T) {
	a, b, c := leaderPack(t)
	connectedThread(t, b, "TB", "")
	waitInPack(t, a, "TB", "b")
	waitInPack(t, c, "TB", "b")
	for _, x := range []struct {
		via    *testAuthority
		leader bool
	}{{a, true}, {c, false}} {
		p := openWebPage(t, x.via.app.Config.Handler, "/#/t/TB", 390, 844, true)
		p.wait("b's thread opens on "+x.via.s.authName(), `!!document.querySelector("#hdr .menu .icon-btn") && document.body.innerText.includes("work TB")`)
		if x.leader {
			p.wait("the composer takes a message on the leader", `!document.querySelector(".locked")`)
		} else {
			p.wait("the composer is locked on member c, naming b and the leader", `(() => {
				const el = document.querySelector(".locked");
				return !!el && el.querySelector("[aria-placeholder]")?.getAttribute("aria-placeholder") === "read-only · act on b or a";
			})()`)
		}
		p.b.eval(`document.querySelector("#hdr .menu .icon-btn").click()`, nil)
		if x.leader {
			p.wait("the leader's menu archives and removes the guest, but doesn't share", `(() => {
				const pop = document.querySelector(".menu-pop"), names = [...(pop?.querySelectorAll("button") || [])].map(b => b.textContent);
				return !!pop && names.includes("archive") && names.includes("remove guest") && !names.some(n => n.startsWith("share")) &&
					pop.innerText.includes("acted on there, as the pack leader");
			})()`)
			p.shot("phone-leader-member-thread-menu.png")
		} else {
			p.wait("member c's menu only reads", `(() => {
				const pop = document.querySelector(".menu-pop"), names = [...(pop?.querySelectorAll("button") || [])].map(b => b.textContent);
				return !!pop && !names.length && pop.innerText.includes("read-only here: act on it on b or on the pack leader, a");
			})()`)
			p.shot("phone-member-thread-menu.png")
		}
		p.noErrors()
	}
}
