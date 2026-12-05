package rux

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/quorum"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

//go:embed web
var webFS embed.FS

type server struct {
	dataDir    string
	advertise  string // host:port guests use to reach the runner listener
	agent      string // default agent CLI for threads with no model: claude or codex
	runnerBin  string
	roxBin     string
	sleepAfter time.Duration // stop a thread's guest after this long idle; 0 never
	memory     string
	backend    string // "rox" or "local" (no sandbox; for testing the app itself)
	allowUser  string
	allowHosts string       // extra Host names the web app answers to, comma-separated (webguard.go)
	membersMu  sync.Mutex   // members.json (members.go)
	friendApp  http.Handler // what a friend's requests reach (guestApp)
	guestNets  []*net.IPNet
	nets       *guestNetState // local guests' networks (guestnet.go)
	selfBin    string
	gh         *github
	models     *modelCache
	// Picks (pick.go): one at a time per task (task id -> chan struct{}), and where a task's ref
	// is pushed (a test's bare repo; nil: https://github.com/OWNER/NAME.git).
	pickLocks  sync.Map
	pickRemote func(repo string) string
	tools      *toolHost
	// Shared files (assets.go): the quotas (0: the defaults) and the authority-wide total.
	filesPerThread, filesTotal int64
	files                      fileQuota

	name         string // this authority's name, from authority.json; "" before the first-run setup
	nameMu       sync.RWMutex
	actsMu       sync.Mutex                                                                      // the audit of the pack leader's actions on threads here (authority_quorum.go)
	mon          monitorHist                                                                     // the monitor's samples, spend and usage (monitor.go)
	themeMu      sync.Mutex                                                                      // serializes theme changes (theme.go)
	mascotMu     sync.Mutex                                                                      // guards mascotAt
	mascotAt     time.Time                                                                       // when an agent last had a mascot drawn (authority_persona.go)
	prefsMu      sync.Mutex                                                                      // serializes display-preference changes (prefs.go)
	skills       skillsCache                                                                     // skill listings (skills.go)
	skillsHome   string                                                                          // tests: a home-shaped folder to list skills from instead of this machine's
	recap        recaps                                                                          // the day recaps being written (days.go)
	askModel     func(ctx context.Context, system, user string) (reply, model string, err error) // tests: stands in for Claude
	selfURL      string                                                                          // the authority's own HTTP URL, once listening
	started      time.Time                                                                       // when this authority started
	hub          packHub
	packMu       sync.Mutex
	pack         PackSource // see authority_pack.go
	packAdapter  PackSource // the quorum's view, once this authority is in a pack
	packLocal    PackSource
	clients      clientRegistry
	guestLister  func() []roxGuest                            // tests: the host's rox guests
	guestPhases  func() (map[string]string, error)            // tests: rox ls's guest phases by name (watchdog.go)
	guestStats   func() []containerStat                       // tests: their CPU and memory
	nodes        nodePoller                                   // the Proxmox nodes rox drives (nodes.go)
	nodeTargets  func() ([]rox.ProxmoxTarget, error)          // tests: the nodes in rox's config
	nodeProbe    func(rox.ProxmoxTarget) rox.ProxmoxNodeState // tests: reads one
	nodeEvery    time.Duration                                // tests: how often nodes are read
	vaults       map[string]VaultSource                       // by name: "local", and "leader" once a quorum adds it
	vaultDefault string                                       // the vault source threads use unless they say otherwise
	proxy        *modelProxy
	node         *quorum.Node // this authority's place in a pack; nil without quorum wiring
	inner        http.Handler // the web app's routes, without user checks and federation

	mu       sync.Mutex
	threads  map[string]*thread
	projects map[string]*project
	caps     capsState   // what this machine can run (caps.go)
	update   updateState // the latest r-x release, and how to update to it (update.go)
	viewers  viewers
	pushOnce sync.Once
	push     *pushHub      // Web Push: the VAPID key, devices and pending notes (push.go)
	local    localSessions // rux claude and rux codex sessions on this machine (localsession.go)
	reviews  *reviewHub    // the review host (review.go); nil when off
	roster   rosterHub     // task rosters: coalesced agent changes and the task pages watching (task.go)
}

type threadMeta struct {
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Project         string            `json:"project"`
	Kind            string            `json:"kind,omitempty"`             // "" for a worker, "manager" for a project's manager, "lead" for the authority's lead
	Parent          string            `json:"parent,omitempty"`           // the thread that started this one: a task (its agent) or a manager or the lead (Worker)
	ParentAuthority string            `json:"parent_authority,omitempty"` // where the parent runs; empty: here
	Worker          bool              `json:"worker,omitempty"`           // a manager or the lead started it: a project thread of its own, never an agent (task.go's isWorker)
	Depth           int               `json:"depth,omitempty"`            // how many threads started this one, directly or not
	Archived        bool              `json:"archived,omitempty"`
	Replied         time.Time         `json:"replied,omitempty"` // when claude last finished a turn
	Repo            string            `json:"repo"`
	Branch          string            `json:"branch"`
	LocalDir        string            `json:"local_dir,omitempty"` // the project's directory on this host, copied into the guest by rox up --local
	Checkout        string            `json:"checkout,omitempty"`  // the guest folder rox checked the repo out in, for a branch with .rox.json or .rox.sh; the runner works there
	Model           string            `json:"model,omitempty"`     // claude --model; empty for the default
	Effort          string            `json:"effort,omitempty"`    // claude --effort; empty for the default
	Prompt          string            `json:"prompt"`
	Status          string            `json:"status"` // provisioning, starting, running, idle, failed, destroying, destroyed
	Guest           string            `json:"guest"`
	Backend         string            `json:"backend"`
	Runtime         string            `json:"runtime,omitempty"`      // rox up's backend: container, linux, macos, proxmox, proxmox-vm, fly or railway
	GuestEngine     string            `json:"guest_engine,omitempty"` // rox up --engine for a container (container, docker or podman); empty: rox's default
	GuestKind       string            `json:"guest_kind,omitempty"`   // the guest's kind (zone.go), once known: container:docker, macos, …; macos:xcode from the start
	GuestImage      string            `json:"guest_image,omitempty"`  // rox up --image: the Xcode template a macos:xcode guest came from
	ZoneFlag        string            `json:"zone_flag,omitempty"`    // why it runs outside its project's zone; computed, never stored
	Zone            []string          `json:"zone,omitempty"`         // the zone a placed thread brought, which its sub-agents keep to where the project isn't
	SharedGuest     bool              `json:"shared_guest,omitempty"` // runs in an existing guest that rux didn't start, and mustn't stop or remove
	Created         time.Time         `json:"created"`
	Updated         time.Time         `json:"updated"`
	PromptSent      bool              `json:"prompt_sent"`
	SetupFailed     bool              `json:"setup_failed,omitempty"` // the runner couldn't check out the repo, so claude hasn't run
	Connected       bool              `json:"connected"`
	Token           string            `json:"token,omitempty"`
	Shared          []string          `json:"shared,omitempty"`   // Tailscale logins of friends who can watch it (members.go)
	Vault           string            `json:"vault,omitempty"`    // which vault source serves this thread's model keys: "local" or "leader"
	Engine          string            `json:"engine,omitempty"`   // "" or claude-code: claude -p; "harness": rux's own agent loop (anthropic/… or openai/… models) via the model proxy
	Accounts        map[string]string `json:"accounts,omitempty"` // named model accounts, {proxy provider: account}, pinned at creation from the project (or the parent); unlisted: default
	CPUs            int               `json:"cpus,omitempty"`     // the guest's rox up --cpus; 0: the default
	Memory          string            `json:"memory,omitempty"`   // the guest's rox up --memory; "": the default
	Day             string            `json:"day,omitempty"`      // a lead: the local day (YYYY-MM-DD) its session is for; days.go
	// A task's agent (#53): its name in the task (unique there; used in rux:thread/TASK/NAME and @name),
	// its role (free text: orchestrator, implementer, reviewer, …), what it may spend (stored and
	// shown; not enforced yet) and the result it reported with report_result. A task is a thread with
	// agents; its own agent, the orchestrator, has none of these.
	Name   string               `json:"name,omitempty"`
	Role   string               `json:"role,omitempty"`
	Budget *authapi.Budget      `json:"budget,omitempty"`
	Result *authapi.AgentResult `json:"result,omitempty"`
	// TaskBudget is this thread's limit as a task: its own spend and its agents' together
	// (metering.go). nil: its project's default, if any.
	TaskBudget *authapi.Budget `json:"task_budget,omitempty"`
	// On a task (decision.go): the question waiting for the user (request_decision), how the last
	// one was answered, and the PR an open_pr action opened. LegacyPick is a pick saved before
	// decisions replaced picks: it loads as the task's PR.
	Decision     *authapi.Decision        `json:"decision,omitempty"`
	LastDecision *authapi.DecisionOutcome `json:"last_decision,omitempty"`
	PR           *authapi.TaskPR          `json:"task_pr,omitempty"`
	LegacyPick   *authapi.TaskPR          `json:"pick,omitempty"`
	// What a task's PRs are pinned to (the repo, the base and its commit, from when its first agent
	// started), and the open_pr under way (persisted, so one cut short shows).
	PickPin  *taskPin  `json:"pick_pin,omitempty"`
	PickBusy *pickBusy `json:"pick_busy,omitempty"`
	// On an agent: the branch rux made for it (its worktree's, or the one its own guest checks
	// out), which an open_pr's PR comes from; and what rux worked out itself about its work.
	AgentBranch string             `json:"agent_branch,omitempty"`
	Work        *authapi.AgentWork `json:"work,omitempty"`
	// Where a task's agent works (worktree.go). Workspace is start_thread's: worktree, shared,
	// none or own-guest ("" for threads that aren't agents, and agents from before workspaces,
	// which are worktree or own-guest by Placement). Placement is "shared" for an agent in its
	// task's guest (any workspace but own-guest: a runner, process and transcript of its own
	// there) or "own" (a guest of its own, as any worker). Worktree is the folder a shared agent
	// works in (its worktree, the task's checkout, or an empty folder), WorktreeOf the task's
	// checkout and WorktreeBase the task's branch it started from. ReadOnly is access read: its
	// editing tools are off and pushes refused (and a worktree or clone of its own is made
	// unwritable). WorkDir is where a thread's runner works, as it reported.
	Workspace    string `json:"workspace,omitempty"`
	Placement    string `json:"placement,omitempty"`
	Worktree     string `json:"worktree,omitempty"`
	WorktreeOf   string `json:"worktree_of,omitempty"`
	WorktreeBase string `json:"worktree_base,omitempty"`
	ReadOnly     bool   `json:"read_only,omitempty"`
	// A read-only agent gets GitHub credentials only for its clone (handleGitCredential): from
	// GitOpened, when its runner first connected or first asked (whichever came first, as the
	// authority saw it), for readOnlyGitWindow, at most readOnlyGitAnswers times, and never after
	// CheckedOut (its runner reported its checkout).
	CheckedOut bool      `json:"checked_out,omitempty"`
	GitOpened  time.Time `json:"git_opened,omitzero"`
	GitAnswers int       `json:"git_answers,omitempty"`
	WorkDir    string    `json:"work_dir,omitempty"`
	// View is where you are in it, for every device: viewstate.go.
	View *viewState `json:"view,omitempty"`
	// SkillPolicy is the skills policy a placed thread brought from the authority whose project it
	// is; nil: its project's here. SkillSync is what its guest has (skills.go).
	SkillPolicy *skillPolicy `json:"skill_policy,omitempty"`
	SkillSync   *skillSync   `json:"skill_sync,omitempty"`
	// RemoteAgents are the sub-agents this thread started on other authorities: thread id -> the
	// authority that runs it. Only those may wake it, and its tools reach only those there.
	RemoteAgents map[string]string `json:"remote_agents,omitempty"`
}

type storedEvent struct {
	ID   int64           `json:"id"`
	TS   int64           `json:"ts"` // unix ms
	Src  string          `json:"src"`
	RSeq int64           `json:"rseq,omitempty"`
	Ev   json.RawMessage `json:"ev"`
}

type sseItem struct {
	id   int64
	line []byte
}

type thread struct {
	mu        sync.Mutex
	dir       string
	meta      threadMeta
	events    [][]byte // the window of latest events: events[i] has id evBase+i+1 (eventlog.go)
	evBase    int64    // events before the window, only in events.jsonl
	evBytes   int64    // the window's size
	evMarks   []evMark // where every evMarkEvery-th event starts in events.jsonl
	logSize   int64    // events.jsonl's size, as this server wrote it; -1 once unknown
	rseq      int64    // highest runner seq stored
	logf      *os.File
	subs      map[chan sseItem]struct{}
	send      chan wireMsg // current runner connection; nil if none
	cancel    context.CancelFunc
	cost      float64            // summed total_cost_usd of the thread's result events
	costDays  map[string]float64 // the same by local day (YYYY-MM-DD), for the monitor's windows
	acts      []int64            // the quarter hours (unix seconds / 900) its log has events in, ascending; days.go
	pastSleep time.Time          // when this past lead was last put to sleep for being done; retries wait (leadsleep.go)
	authority string             // set on a stand-in for a parent that runs on another authority

	onEvent  func(line []byte) // set by server.attach; called with t.mu held
	onStatus func()            // likewise, on a status change

	upgradeTried bool                 // runner upgrade attempted this server run
	lastText     string               // the latest assistant text, for wake-ups and summaries
	lastSnip     string               // lastText as ThreadSummary.Last shows it (lastSnippet), made when lastText changes
	outbox       []outItem            // user messages the runner hasn't acked; see outbox.go
	queued       map[string]queuedMsg // user messages queued for the runner and not yet reported back, by id (runnerevents.go)
	queuedSeq    uint64               // order of the entries in queued
	queuedLines  int                  // lines in queued.jsonl
	outLog       *os.File
	kick         chan struct{} // wakes the current connection to send the outbox

	// For rosters (task.go): what it's doing and what its turns reported.
	step   string      // the last tool it started in the current turn; "" between turns
	tokens int64       // tokens its results reported
	usage  threadUsage // what the model proxy metered (metering.go), saved in usage.json
	turns  int         // results seen
	asked  string      // the ui id of a question it asked that isn't answered yet
	// The timeline's digest of its events (task.go), built as events arrive and cached.
	digest   []tlItem
	digested int64 // the latest event id in it
	// What the user told this agent directly since its parent last heard from it, for the parent's
	// next wake-up (task.go).
	directNotes  []string
	resultNew    bool // it reported a result its parent hasn't been told of
	skillSyncing bool // rix is changing the guest's skills: the outbox waits (skills.go)
	// Storage and delivery health (storage.go): failed writes, events waiting for the disk, what
	// the runner reported, messages not delivered.
	store threadStore
}

// serveFlags are rux serve's flags that aren't fields of the server.
type serveFlags struct {
	listen, runnerListen, cidrs, claudeBin, quorumListen, quorumURL, vault *string
	github, modelProxy                                                     *bool
	review                                                                 reviewFlags
}

// defineServeFlags defines rux serve's flags on flags, setting s's fields; rux authority start
// --help lists them too.
func defineServeFlags(flags *flag.FlagSet, s *server) serveFlags {
	var o serveFlags
	o.listen = flags.String("listen", "127.0.0.1:7700", "web app listen address (front it with `tailscale serve`)")
	o.runnerListen = flags.String("runner-listen", "0.0.0.0:7701", "listen address for guest runners")
	o.cidrs = flags.String("guest-cidrs", "", "comma-separated networks allowed to reach the runner listener, replacing the defaults: Apple container's default network and this host's vmnet networks, where Tart's guests are (loopback always allowed)")
	flags.StringVar(&s.advertise, "advertise", "", "host:port every local guest uses to reach the runner listener (default: Apple container's gateway for container guests; Tart guests dial their own default gateway; runner port)")
	flags.StringVar(&s.dataDir, "data", authorityHome(), "data directory")
	flags.StringVar(&s.runnerBin, "runner-bin", "", "Linux rux binary served to guests (default: rux-linux-ARCH beside rux, or this version's release)")
	flags.StringVar(&s.roxBin, "rox", "rox", "rox binary")
	flags.StringVar(&s.memory, "memory", "4G", "guest memory")
	flags.DurationVar(&s.sleepAfter, "sleep-after", 15*time.Minute, "stop a thread's guest after it's been idle this long, and start it again on the next message (0 to keep guests running)")
	flags.StringVar(&s.backend, "backend", "rox", `"rox", or "local" to run threads unsandboxed on this host (testing only)`)
	flags.StringVar(&s.allowUser, "allow-user", "", "only allow this Tailscale login through `tailscale serve` (recommended)")
	flags.StringVar(&s.allowHosts, "allow-host", "", "comma-separated extra host names the web app is served at (IP addresses, localhost, single-label and *.ts.net names always work)")
	flags.StringVar(&s.agent, "agent", "claude", "agent CLI new threads run in their guests when no model is chosen: claude or codex (a thread's model 'codex[/MODEL]' or 'claude-code[/MODEL]' picks one)")
	o.claudeBin = flags.String("claude", "claude", "claude binary on this host, used only to list the models Claude Code offers")
	o.github = flags.Bool("github", true, "give guests GitHub access and list repos with the token from rix credential github")
	o.modelProxy = flags.Bool("model-proxy", true, "give guests the model proxy instead of model keys")
	o.quorumListen = flags.String("quorum-listen", "0.0.0.0:7710", "listen address for other authorities in a pack")
	o.quorumURL = flags.String("quorum-url", "", "where other authorities reach the quorum listener (default: the tailnet address, port 7710)")
	o.vault = flags.String("vault", "", `default vault source for model keys: "local" (this host's rix) or "leader" (default: authority.json, else local)`)
	sizeFlag(flags, &s.filesPerThread, "files-per-thread", "the most a thread's shared files (rux share, rux screenshot, attachments, reported results) may take together, such as 2G", defaultFilesPerThread)
	sizeFlag(flags, &s.filesTotal, "files-total", "the most all threads' shared files may take together, such as 50G", defaultFilesTotal)
	o.review = defineReviewFlags(flags)
	return o
}

func runServe(args []string) {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	exe, _ := os.Executable()
	s := &server{threads: map[string]*thread{}, selfBin: exe}
	o := defineServeFlags(flags, s)
	listen, runnerListen, cidrs, claudeBin, ghOn, proxyOn := o.listen, o.runnerListen, o.cidrs, o.claudeBin, o.github, o.modelProxy
	quorumListen, quorumURLFlag, vaultDef := o.quorumListen, o.quorumURL, o.vault
	flags.Parse(args)
	if s.agent != "claude" && s.agent != "codex" {
		log.Fatal("rux serve: --agent must be claude or codex")
	}
	s.started = time.Now()
	cfg := loadAuthorityConfig(s.dataDir)
	s.name = cfg.Name
	s.vaultDefault = cmpOr(*vaultDef, cfg.Vault)
	s.SetVaultSource("local", newLocalVault())
	if *proxyOn {
		s.proxy = newModelProxy(s)
	}

	s.nets = &guestNetState{auto: *cidrs == "", fixedAddr: s.advertise != ""}
	if s.advertise == "" || *cidrs == "" {
		gw, subnet, err := containerNetwork()
		if err != nil && s.backend == "rox" {
			// Tart guests still work: they find this host as their default gateway.
			log.Printf("warning: can't detect Apple container's network (%v); container guests need --advertise and --guest-cidrs", err)
		}
		_, port, _ := net.SplitHostPort(*runnerListen)
		if s.advertise == "" {
			s.advertise = net.JoinHostPort(gw, port)
			if gw == "" {
				s.advertise = net.JoinHostPort("127.0.0.1", port)
			}
		}
		if *cidrs == "" {
			*cidrs = defaultGuestCIDRs(subnet, s.nets)
		}
	}
	for _, c := range strings.Split(*cidrs, ",") {
		if c = strings.TrimSpace(c); c == "" {
			continue
		}
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			log.Fatalf("bad --guest-cidrs entry %q: %v", c, err)
		}
		s.guestNets = append(s.guestNets, n)
	}
	s.allowTailnet()
	s.models = &modelCache{claudeBin: *claudeBin, dir: filepath.Join(s.dataDir, "tmp")}
	go s.models.list()
	s.gh = &github{off: !*ghOn, fetch: s.vaultGitHub, vault: s.defaultVault}
	s.tools = newToolHost(s.dataDir)
	s.tools.leaderVault = func() bool { return s.defaultVault() == "leader" }
	if err := s.loadThreads(); err != nil {
		log.Fatal(err)
	}
	s.adoptAllWorkers() // workers an older rux left with a replaced manager
	if err := s.loadProjects(); err != nil {
		log.Fatal(err)
	}
	if old := filepath.Join(s.dataDir, "secrets.env"); fileExists(old) {
		log.Printf("rux gets action secrets from rix now, and ignores %s. Move them with: rix secret import %s", old, old)
	}
	if _, err := rixBin(); err != nil {
		log.Printf("warning: %v", err)
	}
	if s.allowUser == "" {
		log.Print("warning: --allow-user not set; anyone who can reach the web app can use it")
	}

	app, guest := s.routes()
	s.inner = app
	if *o.review.on {
		if h, err := newReviewHub(s); err != nil {
			log.Printf("warning: no review host: %v", err)
		} else {
			s.reviews = h
			go h.start(o.review)
		}
	}
	go s.statsLoop()
	go s.capsLoop()
	go s.updateLoop()
	go s.nodeLoop()
	go s.monitorLoop()
	go s.sleepLoop()
	go s.healthLoop() // the host's disk, stale threads, failed writes (hostdisk.go, watchdog.go)
	go s.skillSyncLoop()
	go s.recapLoop(context.Background())
	go s.pastLeadLoop()
	go fetchContainerStats() // warm the cache so the first monitor view is instant
	go func() {
		log.Printf("runner listener on %s (container guests use %s; Tart guests their default gateway, else %s)", *runnerListen, s.advertise, s.advertiseFor("macos"))
		log.Fatal(http.ListenAndServe(*runnerListen, s.guestOnly(guest)))
	}()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	sockLn, err := listenUnix(authorityPath(s.dataDir, "sock"))
	if err != nil {
		log.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	s.registerAuthority("http://" + net.JoinHostPort(host, port))
	qln, err := net.Listen("tcp", *quorumListen)
	if err != nil {
		log.Printf("warning: no quorum listener on %s (%v); this authority can't join a pack", *quorumListen, err)
	}
	if err := s.startQuorum(context.Background(), quorumOptions{Listener: qln, Advertise: quorumURL(*quorumURLFlag)}); err != nil {
		log.Fatalf("quorum: %v", err)
	}
	if err := s.node.ServeAdmin(context.Background()); err != nil {
		log.Printf("warning: no quorum admin socket (%v), so rux quorum can't manage this authority while it runs", err)
	}
	if s.gh.enabled() {
		go s.gh.listRepos() // warm the repo picker, from the vault the authority uses once it is in its pack
	}
	go func() { log.Fatal(serveUnix(sockLn, s.userOnly(s.federate(app)))) }()
	log.Printf("authority %s: web app on %s and %s (backend %s, data %s)", s.authName(), s.selfURL, sockLn.Addr(), s.backend, s.dataDir)
	log.Fatal(http.Serve(ln, s.userOnly(s.federate(app))))
}

// containerNetwork reads the gateway and subnet of Apple container's default network.
func containerNetwork() (gateway, subnet string, err error) {
	out, err := exec.Command("container", "network", "inspect", "default").Output()
	if err != nil {
		return "", "", err
	}
	var nets []struct {
		Status struct {
			IPv4Gateway string `json:"ipv4Gateway"`
			IPv4Subnet  string `json:"ipv4Subnet"`
		} `json:"status"`
	}
	if err := json.Unmarshal(out, &nets); err != nil {
		return "", "", err
	}
	if len(nets) == 0 || nets[0].Status.IPv4Gateway == "" {
		return "", "", errors.New("no default network gateway")
	}
	return nets[0].Status.IPv4Gateway, nets[0].Status.IPv4Subnet, nil
}

// userOnly enforces --allow-user for requests proxied by `tailscale serve`,
// which sets Tailscale-User-Login. Only unproxied requests from loopback skip
// the check (e.g. curl on this machine). The owner's and friends' requests both pass
// webGuard's checks first.
func (s *server) userOnly(h http.Handler) http.Handler {
	var seen onceSet // what was logged already
	return s.webGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		login := r.Header.Get("Tailscale-User-Login")
		if s.allowUser != "" {
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			ip := net.ParseIP(host)
			proxied := login != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Tailscale-Headers-Info") != ""
			onSock, _ := r.Context().Value(unixConnKey).(bool)
			direct := (onSock || ip != nil && ip.IsLoopback()) && !proxied
			if !direct && !strings.EqualFold(login, s.allowUser) {
				if m := s.memberFor(login); m != nil && login != "" && s.friendApp != nil {
					// A friend: only the threads shared with them (members.go).
					if seen.first("friend:" + login) {
						log.Printf("web app used by friend %s", login)
					}
					s.viewers.note(r)
					s.friendApp.ServeHTTP(w, withGuest(r, m))
					return
				}
				if seen.first("deny:" + login) {
					log.Printf("denied web request from %q (login %q)", r.RemoteAddr, login)
				}
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		s.viewers.note(r)
		if login != "" {
			if seen.first(login) {
				log.Printf("web app used by %s", login)
			}
		}
		h.ServeHTTP(w, r)
	}))
}

func (s *server) guestOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !s.guestAllowed(net.ParseIP(host)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// guestAllowed reports whether a peer at ip may use the runner listener: loopback,
// --guest-cidrs (or its defaults), the tailnet, or a vmnet network Tart's guests are on.
func (s *server) guestAllowed(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, n := range s.guestNets {
		if n.Contains(ip) {
			return true
		}
	}
	return s.nets.allowedVmnet(ip)
}

// ---- thread store ----

func (s *server) threadsDir() string { return filepath.Join(s.dataDir, "threads") }

func (s *server) loadThreads() error {
	if err := os.MkdirAll(s.threadsDir(), 0o700); err != nil {
		return err
	}
	ents, err := os.ReadDir(s.threadsDir())
	if err != nil {
		return err
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(s.threadsDir(), e.Name())
		t, err := openThread(dir, nil)
		if err != nil {
			log.Printf("skipping thread %s: %v", e.Name(), err)
			continue
		}
		t.meta.Connected = false
		if t.meta.Status == "sleeping" || t.meta.Status == "waking" {
			t.meta.Status = "asleep" // the next message starts it, whichever way the stop or start went
		}
		if t.meta.Status == "provisioning" {
			t.meta.Status = "starting" // its runner may still dial in
		}
		s.threads[t.meta.ID] = t
		s.attach(t)
	}
	return nil
}

// openThread loads a thread directory, or creates it when meta is non-nil.
func openThread(dir string, meta *threadMeta) (*thread, error) {
	t := &thread{dir: dir, subs: map[chan sseItem]struct{}{}, kick: make(chan struct{}, 1)}
	if meta != nil {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		t.meta = *meta
		if err := t.saveMeta(); err != nil {
			return nil, err
		}
	} else {
		b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &t.meta); err != nil {
			return nil, err
		}
		if t.meta.LegacyPick != nil { // a pick from before decisions: the task's PR now
			if t.meta.PR == nil {
				t.meta.PR = t.meta.LegacyPick
			}
			t.meta.LegacyPick = nil
		}
	}
	f, err := os.OpenFile(filepath.Join(dir, "events.jsonl"), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	t.loadQueued()
	// One pass over the log: the totals and state come from every event, but only the latest
	// stay in memory (eventlog.go). Each line's payload is only decoded when a check needs it.
	t.logf = f
	lr := newLineReader(f)
	var off int64
	var readErr error
	for {
		line, n, err := lr.nextN()
		if len(line) > 0 && errors.Is(err, io.EOF) {
			// A last line with no newline is half a write cut short (a crash, a full disk): it's
			// dropped, and cut off the file when it's writable, so the next append starts on a
			// line of its own.
			if f.Truncate(off) != nil {
				off = -1 // the file's size isn't what was read: no index marks for later writes
			}
			break
		}
		if err == nil { // every line has an id, an empty one too (not what follows the last newline)
			line = append([]byte(nil), line...)
			if bytes.Contains(line, []byte(`"src":"runner"`)) && bytes.Contains(line, []byte(`"rux_`)) {
				line = t.vetStoredLocked(line) // as it would be stored now (runnerevents.go)
			}
			if h, ev, ok := parseHead(line); ok {
				line = t.placeEventLocked(line, h.ID, off) // ids stay unique and in order across lost writes
				t.noteQueuedEvent(h.Src, h.TS, ev)
				t.rseq = max(t.rseq, h.RSeq)
				if h.Src == "rux" && bytes.Contains(ev, []byte(`"rux_reprovision"`)) {
					t.rseq = 0 // a new guest's runner counts from 1
				}
				if h.TS > 0 {
					t.meta.Updated = time.UnixMilli(h.TS)
					t.noteActive(h.TS)
				}
				t.noteRoster(ev)
			}
			t.keepEventLocked(line, off)
			t.addCost(line)
		}
		off += n
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
	}
	t.logSize = off
	t.loadUsage()
	if readErr != nil {
		return t, readErr
	}
	err = t.loadOutbox()
	for _, it := range t.outbox {
		t.noteQueuedLocked(it.Msg, true)
	}
	t.finishLoadQueuedLocked()
	return t, err
}

func (t *thread) saveMeta() error {
	b, _ := json.MarshalIndent(t.meta, "", "  ")
	err := writeDurable(filepath.Join(t.dir, "meta.json"), b, 0o600)
	t.store.metaDirty = err != nil // saved again once writes work (storage.go)
	t.noteStorage("meta.json", err)
	return err
}

// appendLocked stores an event and fans it out to SSE subscribers. Hold t.mu.
func (t *thread) appendLocked(src string, rseq int64, ev json.RawMessage) {
	now := time.Now()
	ev = capEvent(ev, maxEventBytes) // eventcap.go
	se := storedEvent{ID: t.lastIDLocked() + 1, TS: now.UnixMilli(), Src: src, RSeq: rseq, Ev: ev}
	line, _ := json.Marshal(se)
	t.writeEventLocked(line) // kept in memory, and written after any still waiting; a failed write keeps it for the next (storage.go)
	t.noteActive(se.TS)
	t.meta.Updated = now
	t.addCost(line)
	t.noteRoster(ev)
	if t.onEvent != nil {
		t.onEvent(line)
	}
	for ch := range t.subs {
		select {
		case ch <- sseItem{se.ID, line}:
		default: // slow client; it reconnects with Last-Event-ID
			delete(t.subs, ch)
			close(ch)
		}
	}
	t.healthEventLocked()
}

func (t *thread) event(ev json.RawMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.appendLocked("rux", 0, ev)
}

func (t *thread) setStatusLocked(st string) {
	if t.meta.Status == st {
		return
	}
	t.meta.Status = st
	t.appendLocked("rux", 0, ruxEv("rux_status", "status", st, "connected", t.meta.Connected))
	if err := t.saveMeta(); err != nil {
		log.Printf("thread %s: saving meta: %v", t.meta.ID, err)
		t.healthEventLocked()
	}
	if t.onStatus != nil {
		t.onStatus()
	}
}

// addCost adds a result event's cost to the thread's total.
func (t *thread) addCost(line []byte) {
	if !bytes.Contains(line, []byte(`"total_cost_usd"`)) {
		return
	}
	var se struct {
		TS int64 `json:"ts"`
		Ev struct {
			Type string  `json:"type"`
			Cost float64 `json:"total_cost_usd"`
		} `json:"ev"`
	}
	if json.Unmarshal(line, &se) == nil && se.Ev.Type == "result" {
		t.cost += se.Ev.Cost
		if se.Ev.Cost != 0 {
			if t.costDays == nil {
				t.costDays = map[string]float64{}
			}
			t.costDays[time.UnixMilli(se.TS).In(time.Local).Format(time.DateOnly)] += se.Ev.Cost
		}
	}
}

func (t *thread) setStatus(st string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.setStatusLocked(st)
}

func (t *thread) view() threadMeta {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := t.meta
	m.Token = ""
	m.Kind = publicKind(&m)
	m.RemoteAgents = nil // internal; and written while views are read
	return m
}

func (s *server) get(id string) *thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.threads[id]
}

// ---- web API ----

func writeJSONResp(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func httpErr(w http.ResponseWriter, code int, msg string) {
	writeJSONResp(w, code, map[string]string{"error": msg})
}

func (s *server) handleList(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	ts := make([]*thread, 0, len(s.threads))
	for _, t := range s.threads {
		ts = append(ts, t)
	}
	s.mu.Unlock()
	// ?authority=NAME lists another authority's threads, and ?authority=all the whole pack's,
	// both as authapi.ThreadSummary.
	if a := r.URL.Query().Get("authority"); a != "" && a != s.authName() {
		if a == "all" {
			a = ""
		}
		sums, err := s.packSource().Threads(r.Context(), a)
		if err != nil {
			httpErr(w, 502, err.Error())
			return
		}
		writeJSONResp(w, 200, sums)
		return
	}
	out := make([]threadView, 0, len(ts))
	for _, t := range ts {
		out = append(out, s.viewOf(t))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	writeJSONResp(w, 200, out)
}

func (s *server) handleGet(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	writeJSONResp(w, 200, s.viewOf(t))
}

var (
	ghShort = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	ghSSH   = regexp.MustCompile(`^(?:ssh://)?git@github\.com[:/]([\w.-]+/[\w.-]+?)(?:\.git)?/?$`)
)

// normalizeRepo turns owner/name and GitHub SSH remotes into HTTPS URLs, which
// the guest clones with the host's gh credentials. Guests get no SSH keys.
func normalizeRepo(repo string) (string, error) {
	if ghShort.MatchString(repo) {
		return "https://github.com/" + strings.TrimSuffix(repo, ".git") + ".git", nil
	}
	if m := ghSSH.FindStringSubmatch(repo); m != nil {
		return "https://github.com/" + m[1] + ".git", nil
	}
	u, err := url.Parse(repo)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		strings.ContainsAny(repo, " \t\n'\"\\") {
		return "", errors.New("use owner/name or an https:// git URL")
	}
	return repo, nil
}

// createReq describes a new thread. Kind is "" for a worker or "manager" for
// a project's manager; Parent is the thread that started it: a task (its agent) or a manager or
// the lead (Worker: a project thread of its own).
type createReq struct {
	Project, Repo, Branch, Prompt, Model, Effort string
	Runtime                                      string   // rox up's backend for a new guest, or container:ENGINE (default: container, or the project's zone's first)
	Guest                                        string   // an existing rox guest to run in instead
	Zone                                         []string `json:"zone,omitempty"` // the placing authority's zone for the project, which a placed create also keeps to
	Kind, Parent                                 string
	ParentAuthority                              string
	Worker                                       bool `json:"worker,omitempty"`
	Depth                                        int
	Title                                        string            `json:"title,omitempty"` // set by managers and rux thread start --title; otherwise the prompt's first line
	Placement                                    authapi.Placement `json:"placement"`
	Vault                                        string            `json:"vault"`    // "local" or "leader"; default: authority.json, else local
	Engine                                       string            `json:"engine"`   // "claude-code" (default) or "harness", which takes a provider/model such as anthropic/claude-sonnet-5-5
	Provider                                     string            `json:"provider"` // optional: claude-code, codex, anthropic or openai; sets engine and model prefix
	// Accounts are the named model accounts the thread pins, {provider: account}. nil: the project's
	// (none for the lead). Only rux itself sets it: a sub-agent gets its parent's, a placed thread the
	// ones the placing authority resolved. The create API clears it: there's no per-thread choice.
	Accounts map[string]string `json:"accounts"`

	// Skills is the skills policy of the authority whose project it is, for a placed thread; set
	// only by rux, like Accounts.
	Skills *skillPolicy `json:"skills,omitempty"`

	// The new guest's size, rox up --cpus and --memory (such as 8G); unset: the defaults (see resources.go).
	CPUs   int    `json:"cpus,omitempty"`
	Memory string `json:"memory,omitempty"`
	// The project's defaults for them, from the authority whose project it is; the one that runs
	// the thread applies them once it knows the runtime (see applyDefaults).
	DefaultCPUs   int    `json:"default_cpus,omitempty"`
	DefaultMemory string `json:"default_memory,omitempty"`

	// A task's agent (start_thread's name, role and budget; task.go).
	Name   string          `json:"name,omitempty"`
	Role   string          `json:"role,omitempty"`
	Budget *authapi.Budget `json:"budget,omitempty"`
	// ReadOnly: access read (start_thread's access). Share: it runs in its task's guest, in a
	// worktree (worktree.go); only start_thread sets it, for this authority.
	ReadOnly bool        `json:"read_only,omitempty"`
	Share    *agentShare `json:"-"`
	// WorkBranch is the branch a task's agent with a guest of its own works on: rux makes it
	// (decision.go's agentWorkBranch) and the runner checks it out. Only start_thread sets it.
	WorkBranch string `json:"work_branch,omitempty"`
	// Workspace is a task agent's start_thread workspace: worktree, shared, none or own-guest.
	Workspace string `json:"workspace,omitempty"`
	// TaskBudget is the new thread's limit as a task (its agents included); unset: the project's default.
	TaskBudget *authapi.Budget `json:"task_budget,omitempty"`
}

type reqError struct {
	code int
	msg  string
}

func (e *reqError) Error() string { return e.msg }

func errorCode(err error) int {
	var re *reqError
	if errors.As(err, &re) {
		return re.code
	}
	return 500
}

func (s *server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req createReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpErr(w, 400, "bad JSON")
		return
	}
	req.Kind, req.Parent, req.ParentAuthority, req.Depth, req.WorkBranch, req.Workspace, req.Worker = "", "", "", 0, "", "", false
	req.Accounts = nil // the project's: there's no per-thread choice of account
	req.Skills = nil
	view, err := s.createPlaced(r.Context(), req)
	if err != nil {
		httpErr(w, errorCode(err), err.Error())
		return
	}
	writeJSONResp(w, 201, view)
}

func (s *server) createThread(req createReq) (*thread, error) {
	req.Repo, req.Branch, req.Prompt = strings.TrimSpace(req.Repo), strings.TrimSpace(req.Branch), strings.TrimSpace(req.Prompt)
	if req.Prompt == "" {
		return nil, &reqError{400, "prompt is required"}
	}
	if err := s.diskAllowsWork(); err != nil { // the host's disk is nearly full (hostdisk.go)
		return nil, err
	}
	// A project supplies the repo and the defaults; otherwise the repo picks
	// (or creates) the project.
	var proj project
	if req.Project != "" {
		s.mu.Lock()
		p := s.projects[req.Project]
		if p != nil {
			proj = *p
		}
		s.mu.Unlock()
		if p == nil && req.ParentAuthority == "" {
			return nil, &reqError{404, "no such project"}
		} else if p == nil {
			req.Project = "" // a sub-agent of another authority's project: this one makes the project from the repo
		}
		if req.Repo == "" {
			req.Repo = proj.Repo
		}
		if req.Repo == proj.Repo {
			req.Branch = cmpOr(req.Branch, proj.Branch)
		}
		if proj.Dir != "" {
			// --local copies the checkout as it is now, so no branch is checked out for the thread.
			req.Repo, req.Branch = proj.Repo, ""
		}
		req.Model, req.Effort = cmpOr(req.Model, proj.Model), cmpOr(req.Effort, proj.Effort)
	}
	if req.Provider != "" {
		var perr error
		if req.Engine, req.Model, perr = applyProvider(req.Provider, req.Engine, req.Model); perr != nil {
			return nil, &reqError{400, perr.Error()}
		}
	}
	engine, err := s.resolveEngine(req.Engine, req.Model)
	if err != nil {
		return nil, &reqError{400, err.Error()}
	}
	if engine == "harness" {
		_, name, _ := splitModel(req.Model)
		if _, req.Effort, err = validHarnessSettings(name, req.Effort); err != nil {
			return nil, &reqError{400, err.Error()}
		}
	} else if req.Model, req.Effort, err = validSettings(req.Model, req.Effort); err != nil {
		return nil, &reqError{400, err.Error()}
	}
	if req.Repo != "" {
		if req.Repo, err = normalizeRepo(req.Repo); err != nil {
			return nil, &reqError{400, err.Error()}
		}
	} else {
		req.Branch = ""
	}
	if strings.HasPrefix(req.Branch, "-") || strings.ContainsAny(req.Branch, " \t\n~^:?*[\\") {
		return nil, &reqError{400, "invalid branch"}
	}
	// The zone is the thread's project's (the repo's project, when that's where it goes),
	// narrowed by the one a placed request brings from the authority that placed it.
	zoneID := req.Project
	if proj.Dir == "" && (req.Project == "" || projectIDFor(req.Repo) != req.Project) {
		zoneID = projectIDFor(req.Repo)
	}
	zone, ok := intersectZones(s.projectZone(zoneID), req.Zone)
	if !ok {
		return nil, &reqError{400, fmt.Sprintf("project %s is zoned to %s here, and to %s where the thread was started; they share no guest type",
			zoneID, strings.Join(s.projectZone(zoneID), ", "), strings.Join(req.Zone, ", "))}
	}
	req.Runtime, req.Guest = strings.TrimSpace(req.Runtime), strings.TrimSpace(req.Guest)
	if req.Guest != "" && !guestNameOK.MatchString(req.Guest) {
		return nil, &reqError{400, "invalid guest name"}
	}
	if proj.Dir != "" {
		if err := s.checkDirProjectPlacement(&proj, &req); err != nil {
			return nil, err
		}
	}
	local, vault, err := s.resolvePlacement(req.Placement, req.Vault)
	if err != nil {
		return nil, &reqError{400, err.Error()}
	}
	if err := checkResources(&req, local); err != nil {
		return nil, err
	}
	if local && proj.Dir != "" {
		return nil, &reqError{400, "project " + proj.ID + " is a local directory, which threads get a copy of in a guest; it can't run unsandboxed on the host"}
	}
	// Where it runs: the zone and what this authority can run decide, or the existing guest.
	// An authority started with --backend local (testing) runs everything on the host.
	var guestEngine, guestKindKnown string
	switch {
	case s.backend == "local":
		if req.Runtime, guestEngine, err = zoneRuntimeUnchecked(req.Runtime); err != nil {
			return nil, err
		}
	case req.Guest != "" && !local:
		req.Runtime = ""
		if guestKindKnown, err = s.checkGuestZone(zone, req.Guest, zoneID); err != nil {
			return nil, err
		}
	default:
		pl, err := pickRuntime(zone, s.capKinds(), req.Runtime, local, zoneID, s.authName())
		if err != nil {
			return nil, err
		}
		local, req.Runtime, guestEngine = pl.host, pl.rt, pl.engine
		if pl.xcode {
			guestKindKnown = xcodeKind
		}
	}
	if local {
		req.Runtime, req.Guest, guestEngine = "", "", ""
	}
	if err := checkResources(&req, local); err != nil { // again, now that the zone has picked the runtime
		return nil, err
	}
	if remoteRuntime(req.Runtime) && hostTailnetName() == "" {
		return nil, &reqError{400, req.Runtime + " guests reach rux over Tailscale, which isn't running on this Mac"}
	}
	s.mu.Lock()
	if proj.Dir == "" && (req.Project == "" || projectIDFor(req.Repo) != req.Project) {
		p := s.ensureProjectLocked(req.Repo)
		req.Project, proj = p.ID, *p
	}
	s.mu.Unlock()
	projectResources(&req, &proj)
	accounts := req.Accounts
	if accounts == nil && req.Kind != "lead" {
		accounts = proj.Accounts // pinned now: editing the project later changes new threads only
	}
	applyDefaults(&req, local)
	if guestKindKnown == xcodeKind && req.Guest == "" {
		req.CPUs, req.Memory = xcodeResources(req.CPUs, req.Memory, hostResources(s))
	}
	if err := s.checkFits(req.Runtime, req.CPUs, req.Memory); err != nil {
		return nil, err
	}
	now := time.Now()
	title := req.Prompt
	if i := strings.IndexByte(title, '\n'); i >= 0 {
		title = title[:i]
	}
	if r := []rune(title); len(r) > 80 {
		title = string(r[:80]) + "…"
	}
	if t := strings.TrimSpace(req.Title); t != "" {
		title = clipText(strings.ReplaceAll(t, "\n", " "), 80)
	}
	if req.Kind == "manager" {
		title = proj.Name + " · manager"
	}
	if req.Kind == "lead" {
		title = "lead"
	}
	id := now.UTC().Format("20060102-150405") + "-" + randHex(3)
	meta := threadMeta{
		ID: id, Title: title, Project: req.Project, Kind: req.Kind, Parent: req.Parent, ParentAuthority: req.ParentAuthority, Worker: req.Worker && req.Parent != "", Depth: req.Depth,
		Repo: req.Repo, Branch: req.Branch, Prompt: firstPrompt(req), Model: req.Model, Effort: req.Effort,
		Status: "provisioning", Backend: s.backend, Created: now, Updated: now, Token: randHex(24),
		Runtime: req.Runtime, GuestEngine: guestEngine, GuestKind: guestKindKnown, Zone: req.Zone, Guest: req.Guest, SharedGuest: req.Guest != "", Vault: vault, Engine: engine, LocalDir: proj.Dir,
		CPUs: req.CPUs, Memory: req.Memory, Accounts: copyAccounts(accounts), Name: req.Name, Role: req.Role, Budget: req.Budget, TaskBudget: req.TaskBudget,
		SkillPolicy: req.Skills,
	}
	if req.Kind == "lead" {
		meta.Day = dayKey(now)
	}
	meta.ReadOnly = req.ReadOnly
	if req.Name != "" {
		meta.Placement = "own"
	}
	if req.Parent != "" && req.Name != "" && !req.ReadOnly && validWorkBranch(req.WorkBranch) {
		meta.AgentBranch = req.WorkBranch // its own guest's: the runner checks it out
	}
	if req.Parent != "" && req.Name != "" && req.Workspace != "" {
		meta.Workspace = req.Workspace
	}
	if sh := req.Share; sh != nil {
		meta.Placement, meta.Worktree, meta.WorktreeOf, meta.WorktreeBase = "shared", sh.Worktree, sh.Of, sh.Base
		meta.Branch, meta.Memory, meta.CPUs = sh.Branch, "", 0 // its worktree's branch (none when detached, or with no checkout); the guest is the task's
		meta.AgentBranch = sh.Branch
		if sh.Mode == authapi.WorkspaceShared {
			meta.Branch = sh.Base // the task's checkout, on the task's branch
		}
	}
	if local {
		meta.Backend = "local"
	}
	t, err := openThread(filepath.Join(s.threadsDir(), id), &meta)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.threads[id] = t
	s.mu.Unlock()
	s.attach(t)
	if meta.Kind == "manager" {
		s.adoptWorkers(meta.Project) // the new manager takes over the replaced one's workers
	}
	t.mu.Lock()
	t.queuePromptLocked() // the first message waits for the runner, however long the guest takes
	t.mu.Unlock()
	t.event(ruxEv("rux_status", "status", "provisioning", "connected", false))
	if meta.Backend == "local" {
		go s.provisionLocal(t)
	} else {
		go s.provisionRox(t)
	}
	return t, nil
}

// handleEventsPage is GET /api/threads/{id}/events/page?before=ID&min=N&from=ID:
// stored events before ID (default: all), at least N of them (default 200)
// and reaching back to ID from if given, starting at a user message so turns
// come whole. The app loads a thread's latest page, then earlier ones as you
// scroll up.
func (s *server) handleEventsPage(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	q := r.URL.Query()
	t.mu.Lock()
	n := t.lastIDLocked()
	before := n + 1
	if v, err := strconv.ParseInt(q.Get("before"), 10, 64); err == nil && v > 0 && v <= n+1 {
		before = v
	}
	want := int64(200)
	if v, err := strconv.ParseInt(q.Get("min"), 10, 64); err == nil && v > 0 {
		want = min(v, 5000)
	}
	start := max(before-want, 1) // first id in the page
	from, err := strconv.ParseInt(q.Get("from"), 10, 64)
	view := t.meta.View
	if err != nil && q.Get("resume") != "" {
		from, err = resumeFrom(view), nil
	}
	if v := from; err == nil && v > 0 && v < start {
		start = max(v, before-3000) // to the first unseen event, within reason
	}
	// Back up to the start of a turn (a user message), but not forever. Events no longer in
	// memory are read from the log, without holding the thread.
	limit := start - 2000
	read := t.rangeLocked(max(limit, 1), before-1)
	t.mu.Unlock()
	lines := read()
	found := false
	for i := len(lines) - 1; i >= 0 && start > 1; i-- {
		if lines[i].id > start {
			continue
		}
		var se struct {
			Ev struct{ Type string } `json:"ev"`
		}
		if json.Unmarshal(lines[i].line, &se) == nil && se.Ev.Type == "rux_user" {
			start, found = lines[i].id, true
			break
		}
	}
	if !found {
		start = max(min(start, max(limit, 1)), 1)
	}
	slim, base := q.Get("slim") != "", slimBase(r)
	page := make([]json.RawMessage, 0, before-start)
	for _, l := range lines {
		if l.id < start || l.id >= before {
			continue
		}
		line := json.RawMessage(l.line)
		if slim {
			var keep bool
			if line, keep = slimEvent(line, base); !keep {
				continue
			}
		}
		page = append(page, line)
	}
	writeJSONResp(w, 200, map[string]any{"start": start, "events": page, "view": view})
}

func (s *server) handleEvents(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		httpErr(w, 500, "streaming unsupported")
		return
	}
	after, _ := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
	if q := r.URL.Query().Get("after"); q != "" && after == 0 {
		after, _ = strconv.ParseInt(q, 10, 64)
	}
	ch := make(chan sseItem, 1024)
	t.mu.Lock()
	after = min(max(after, 0), t.lastIDLocked())
	backlog := t.rangeEachLocked(after+1, t.lastIDLocked()) // read below, without the lock
	t.subs[ch] = struct{}{}
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		if _, ok := t.subs[ch]; ok {
			delete(t.subs, ch)
			close(ch)
		}
		t.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	slim, base := r.URL.Query().Get("slim") != "", slimBase(r)
	slimmed := func(line json.RawMessage) (json.RawMessage, bool) {
		if !slim {
			return line, true
		}
		return slimEvent(line, base)
	}
	var buf bytes.Buffer
	last := after
	backlog(func(l idLine) bool {
		last = l.id
		if line, ok := slimmed(l.line); ok {
			fmt.Fprintf(&buf, "id: %d\ndata: %s\n\n", last, line)
		}
		if buf.Len() > 1<<20 { // a long backlog goes out as it's read
			if _, err := w.Write(buf.Bytes()); err != nil {
				return false
			}
			buf.Reset()
		}
		return true
	})
	buf.WriteString("event: caughtup\ndata: {}\n\n")
	w.Write(buf.Bytes())
	fl.Flush()

	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case it, ok := <-ch:
			if !ok {
				return
			}
			if it.id <= last {
				continue
			}
			last = it.id
			if line, ok := slimmed(it.line); ok {
				fmt.Fprintf(w, "id: %d\ndata: %s\n\n", it.id, line)
				fl.Flush()
			}
		case <-ping.C:
			io.WriteString(w, ": ping\n\n")
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// It reports whether the message was queued (an interrupt: sent).
func (s *server) sendToRunner(w http.ResponseWriter, r *http.Request, m wireMsg) bool {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return false
	}
	if m.T == "interrupt" { // only for a live turn, so it isn't kept
		t.mu.Lock()
		send, asleep := t.send, asleepStatus(t.meta.Status)
		if send != nil {
			select {
			case send <- m:
				t.mu.Unlock()
				writeJSONResp(w, 202, map[string]bool{"ok": true})
			default:
				t.mu.Unlock()
				httpErr(w, 503, "runner busy")
			}
			return true
		}
		t.mu.Unlock()
		if asleep {
			writeJSONResp(w, 202, map[string]bool{"ok": true})
			return false
		}
		httpErr(w, 409, errNoRunner.Error())
		return false
	}
	waking, err := s.enqueueUser(t, m, false)
	switch {
	case errors.Is(err, errNoRunner), errors.Is(err, errGuestGone):
		httpErr(w, 409, err.Error())
	case err != nil:
		httpErr(w, 500, "saving the message: "+err.Error())
	case waking:
		writeJSONResp(w, 202, map[string]bool{"ok": true, "waking": true})
	default:
		writeJSONResp(w, 202, map[string]bool{"ok": true})
	}
	return err == nil
}

func (s *server) handleMessage(w http.ResponseWriter, r *http.Request) {
	// files are the attachments (any type; attachments.go); images is their older name.
	var req struct {
		Text          string
		Files, Images []struct{ Name, Mime, Data string }
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessageBody)).Decode(&req); err != nil {
		if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
			httpErr(w, 413, "the attachments are over "+fmtBytes(maxAttachmentTotal)+" together")
			return
		}
		httpErr(w, 400, "bad JSON")
		return
	}
	in := append(req.Images, req.Files...)
	if strings.TrimSpace(req.Text) == "" && len(in) == 0 {
		httpErr(w, 400, "text is required")
		return
	}
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	if t.view().Kind == authapi.LeadPastKind {
		httpErr(w, 409, "this is an earlier day's lead session, kept read-only: talk to today's lead (POST /api/lead)")
		return
	}
	files, err := checkAttachments(in)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	s.pushes().markOpened(t.meta.ID) // the user talks to it now: its turns notify
	text := req.Text
	if v := t.view(); v.Kind == "" && v.Parent == "" {
		text = expandSkill(text) // /bake-off and rux's other built-in skills (builtin_skills.go)
	}
	m := wireMsg{T: "user", Text: text}
	for _, f := range files {
		u, err := s.storeAssetBytes(t, f.Data, f.Name)
		if err != nil {
			httpErr(w, assetErrCode(err), err.Error())
			return
		}
		f.URL = u
		m.Files = append(m.Files, f)
	}
	if s.sendToRunner(w, r, m) {
		s.noteDirectMessage(t, req.Text) // an agent of a task: its orchestrator hears of it
	}
}

func (s *server) handleInterrupt(w http.ResponseWriter, r *http.Request) {
	s.sendToRunner(w, r, wireMsg{T: "interrupt"})
}

func (s *server) handleDestroy(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.PathValue("id"))
	if t == nil {
		httpErr(w, 404, "no such thread")
		return
	}
	s.destroyThread(t)
	writeJSONResp(w, 202, map[string]bool{"ok": true})
}

// destroyThread removes a thread's guest in the background. The transcript stays; a worker
// is archived too, since with no guest it can't take a message (the archived toggle shows it).
// A manager or lead isn't: its project starts a new one.
func (s *server) destroyThread(t *thread) {
	t.mu.Lock()
	guest, backend, noGuest := t.meta.Guest, t.meta.Backend, t.noGuestMadeLocked()
	if t.cancel != nil {
		t.cancel()
	}
	t.setStatusLocked("destroying")
	t.mu.Unlock()
	destroyed := func() {
		t.mu.Lock()
		if t.meta.Kind == "" && !t.meta.Archived {
			t.meta.Archived = true
			t.saveMeta()
		}
		t.setStatusLocked("destroyed")
		t.mu.Unlock()
	}
	go func() {
		s.reviews.stopHostSims(t) // the thread's simulator devices on this Mac go with it
		if backend == "local" {
			s.stopLocal(t)
			s.removeWorktree(t) // a task's shared agent
			s.endSharedAgents(t, "the task's runner was stopped")
			destroyed()
			return
		}
		if t.view().SharedGuest {
			s.stopSharedRunner(t)
			s.removeWorktree(t)
			destroyed()
			return
		}
		// A task's guest goes, and its shared agents' runners and worktrees with it.
		s.endSharedAgents(t, "the task's guest was removed")
		if noGuest {
			destroyed() // else a manager that failed to start could never be replaced
			return
		}
		if guest == "" {
			t.event(ruxEv("rux_error", "text", "don't know this thread's guest name; remove it by hand with `rox ls` / `rox down NAME`"))
			t.setStatus("failed")
			return
		}
		var out strings.Builder
		err := s.runLogged(t, s.roxBin, []string{"down", guest}, func(l string) { out.WriteString(l + "\n") })
		if err != nil && guestGone(out.String()) {
			err = nil // already gone (a lost thread): nothing left to remove
		}
		if err != nil {
			t.event(ruxEv("rux_error", "text", "rox down: "+err.Error()))
			t.setStatus("failed")
			return
		}
		destroyed()
	}()
}

// ---- runner connections ----

func (s *server) handleRunner(w http.ResponseWriter, r *http.Request) {
	t := s.get(r.URL.Query().Get("thread"))
	if t == nil {
		http.Error(w, "forbidden", 403)
		return
	}
	t.mu.Lock()
	tok, gone := t.meta.Token, t.meta.Status == "destroyed"
	t.mu.Unlock()
	if gone || subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("token")), []byte(tok)) != 1 {
		http.Error(w, "forbidden", 403)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(runnerFrameLimit) // events are capped (eventcap.go)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var hello wireMsg
	if err := readJSON(ctx, c, &hello); err != nil || hello.T != "hello" {
		return
	}
	send := make(chan wireMsg, 64) // control messages only (settings, interrupt, upgrade); never filled under t.mu
	acks := hello.Info["acks"] == "1"
	t.mu.Lock()
	if t.cancel != nil {
		t.cancel() // replace any older connection
	}
	t.send, t.cancel = send, cancel
	t.kick = make(chan struct{}, 1)
	kick := t.kick
	t.meta.Connected = true
	t.store.runner = runnerHealth{} // this runner reports its own (delivery.go)
	if t.meta.ReadOnly && t.meta.GitOpened.IsZero() {
		t.meta.GitOpened = time.Now() // the read-only credential window (handleGitCredential)
	}
	have := t.rseq
	t.appendLocked("rux", 0, ruxEv("rux_runner_connected", "hostname", hello.Info["hostname"], "dir", hello.Info["dir"], "session_id", hello.Info["session_id"]))
	switch t.meta.Status {
	case "provisioning", "starting", "failed", "waking", "asleep":
		if !t.meta.SetupFailed {
			t.setStatusLocked("idle")
		}
	}
	t.queuePromptLocked() // normally queued when the thread was created
	t.saveMeta()
	t.mu.Unlock()

	defer func() {
		t.mu.Lock()
		if t.send == send {
			t.send, t.cancel = nil, nil
			t.meta.Connected = false
			t.store.away = time.Now() // the watchdog asks about its guest if it stays away (watchdog.go)
			t.appendLocked("rux", 0, ruxEv("rux_runner_disconnected"))
		}
		t.mu.Unlock()
	}()

	if err := writeJSON(ctx, c, wireMsg{T: "sync", Have: have}); err != nil {
		return
	}
	s.maybeUpgrade(t, hello.Info["version"])
	go func() {
		ping := time.NewTicker(30 * time.Second)
		defer ping.Stop()
		// Unacked messages go again every resendAfter on a live connection (delivery.go).
		resend := time.NewTicker(max(resendAfter/3, 10*time.Millisecond))
		defer resend.Stop()
		sent := map[string]time.Time{} // outbox ids written on this connection, and when
		write := func(m wireMsg) bool {
			if err := writeJSON(ctx, c, m); err != nil {
				cancel()
				return false
			}
			return true
		}
		flush := func() bool {
			t.mu.Lock()
			if t.skillSyncing { // the next turn waits for the guest's skills; the sync kicks when done
				t.mu.Unlock()
				return true
			}
			var todo []outItem
			for _, it := range t.outbox {
				if at, ok := sent[it.ID]; !ok || time.Since(at) >= resendAfter {
					todo = append(todo, it)
				}
			}
			t.mu.Unlock()
			for _, it := range todo {
				if !write(it.Msg) {
					return false
				}
				sent[it.ID] = time.Now()
				t.mu.Lock()
				if !acks { // an older runner can't ack, so being written is all we know
					t.ackLocked(it.ID)
					t.queuedAckedLocked(it.ID)
				} else {
					t.noteSentLocked(it.ID)
				}
				t.mu.Unlock()
			}
			return true
		}
		t.mu.Lock()
		pid := t.meta.Project
		t.mu.Unlock()
		ps := s.projectSettingsOf(pid) // before the thread's lock (projectSettings)
		t.mu.Lock()
		settings := s.settingsMsg(&t.meta, ps) // the thread's settings win over whatever the runner last had
		t.mu.Unlock()
		if !write(settings) || !flush() {
			return
		}
		for {
			select {
			case m := <-send:
				if !write(m) {
					return
				}
			case <-kick:
				if !flush() {
					return
				}
			case <-resend.C:
				if !flush() {
					return
				}
			case <-ping.C:
				pctx, pc := context.WithTimeout(ctx, 15*time.Second)
				err := c.Ping(pctx)
				pc()
				if err != nil {
					cancel()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		var m wireMsg
		if err := readJSON(ctx, c, &m); err != nil {
			return
		}
		switch m.T {
		case "ack":
			t.mu.Lock()
			t.ackLocked(m.ID)
			t.queuedAckedLocked(m.ID)
			t.mu.Unlock()
			continue
		case "nack": // the runner couldn't store it; it goes again (delivery.go)
			t.mu.Lock()
			t.noteNackLocked(m.ID, m.Text)
			t.mu.Unlock()
			continue
		case "health": // the guest's disk (runner_health.go)
			t.mu.Lock()
			t.noteRunnerHealthLocked(m.Info)
			t.mu.Unlock()
			continue
		}
		if m.T != "event" {
			continue
		}
		t.mu.Lock()
		var parent, parentAuth, wake string
		if m.Seq > t.rseq {
			t.rseq = m.Seq
			src, ev := t.vetRunnerEventLocked(m.Ev) // only what a runner may say (runnerevents.go)
			t.appendLocked(src, m.Seq, ev)
			if src == "rux" { // a rux_user matched to what rux queued
				var u struct{ Mid string }
				json.Unmarshal(ev, &u)
				t.queuedMatchedLocked(u.Mid)
			}
			t.statusFromEventLocked(ev)
			parent, parentAuth, wake = t.meta.Parent, t.meta.ParentAuthority, t.wakeTextLocked(ev)
		}
		t.mu.Unlock()
		if parent != "" && wake != "" {
			s.wakeParent(parent, parentAuth, wake)
		}
	}
}

func (t *thread) clearSetupFailedLocked() {
	if t.meta.SetupFailed {
		t.meta.SetupFailed = false
		t.saveMeta()
	}
}

func (t *thread) statusFromEventLocked(ev json.RawMessage) {
	var e struct{ Type string }
	if json.Unmarshal(ev, &e) != nil {
		return
	}
	if t.meta.Status == "destroying" || t.meta.Status == "destroyed" {
		return
	}
	switch e.Type {
	case "rux_preparing":
		t.clearSetupFailedLocked()
		t.setStatusLocked("starting")
	case "rux_checkout":
		var c struct{ Branch, Dir string }
		if json.Unmarshal(ev, &c) == nil && (c.Branch != "" && t.meta.Branch != c.Branch || c.Dir != "" && t.meta.WorkDir != c.Dir) {
			t.meta.Branch = cmpOr(c.Branch, t.meta.Branch)
			t.meta.WorkDir = cmpOr(c.Dir, t.meta.WorkDir) // a task's checkout, which its shared agents' worktrees belong to
			t.saveMeta()
		}
		if t.meta.ReadOnly && !t.meta.CheckedOut {
			t.meta.CheckedOut = true
			t.saveMeta()
		}
	case "rux_ready":
		t.clearSetupFailedLocked()
		if t.meta.Status == "starting" {
			t.setStatusLocked("idle")
		}
	case "rux_setup_failed":
		t.meta.SetupFailed = true
		t.setStatusLocked("failed")
		t.saveMeta()
	case "rux_native":
		var n struct{ State string }
		if json.Unmarshal(ev, &n) == nil {
			switch n.State {
			case "handed_off":
				t.setStatusLocked("native")
			case "released":
				if t.meta.Status == "native" {
					t.setStatusLocked("idle")
				}
			}
		}
	case "rux_user":
		if t.meta.Status != "native" { // a turn taken natively, imported on handback
			t.setStatusLocked("running")
		}
	case "rux_exit":
		if t.meta.Status != "native" {
			t.setStatusLocked("idle")
		}
	case "result":
		t.meta.Replied = time.Now()
		t.saveMeta()
		t.setStatusLocked("idle")
	case "assistant":
		if txt := assistantText(ev); txt != "" {
			t.lastText, t.lastSnip = txt, lastSnippet(txt)
		}
	}
}

// ---- provisioning ----

var guestNameRe = regexp.MustCompile(`\brv-[a-z0-9][a-z0-9-]*[0-9a-f]{8,}\b`)
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

func projectName(repo string) string {
	base := strings.TrimSuffix(filepath.Base(strings.TrimRight(repo, "/")), ".git")
	if i := strings.LastIndexByte(base, ':'); i >= 0 {
		base = base[i+1:]
	}
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	if s := strings.Trim(b.String(), "-"); s != "" {
		return s
	}
	return "project"
}

// runnerCommand is the shell that downloads and starts a thread's runner in a guest of runtime.
func (s *server) runnerCommand(t *threadMeta, runtime string) string {
	extra := ""
	switch {
	case t.Worktree != "" && t.Placement == "shared":
		// A task's agent in the task's guest: a worktree it makes, the task's checkout, or an empty folder.
		for _, a := range sharedArgs(t) {
			extra += " " + shQuote(a)
		}
	case t.LocalDir != "":
		// rox up --local already put a copy of the checkout here; the runner finds its .git
		// and doesn't clone.
		extra += ` --dir "` + guestCheckoutDir(t.LocalDir) + `"`
	case t.Checkout != "":
		// rox checked the branch out and ran its .rox.sh there (rox up --clone-here).
		extra += ` --dir "` + t.Checkout + `"`
	default:
		if t.Repo != "" {
			extra += " --repo " + shQuote(t.Repo)
		}
		if t.Branch != "" {
			extra += " --branch " + shQuote(t.Branch)
		}
	}
	if t.AgentBranch != "" && t.Worktree == "" {
		extra += " --work-branch " + shQuote(t.AgentBranch) // a task's agent in a guest of its own
	}
	if t.Engine == "harness" {
		extra += " --engine harness"
	}
	if model := s.threadModel(t); model != "" {
		extra += " --model " + shQuote(model)
	}
	if t.Effort != "" {
		extra += " --effort " + shQuote(t.Effort)
	}
	if t.Kind != "" {
		extra += " --role " + shQuote(t.Kind)
	}
	if s.proxy != nil {
		extra += ` --model-proxy "http://$srv"`
	}
	if t.ReadOnly && t.Worktree == "" {
		extra += " --read-only"
	}
	if t.SharedGuest && t.Checkout == "" && (t.Worktree == "" || t.Placement != "shared") {
		// Other work lives in this guest, so the thread gets a folder of its own.
		extra += ` --dir "$HOME/work/rux-` + t.ID + `"`
	}
	// Download beside the binary and rename over it: other threads' runners in the same
	// guest may be running it, and Linux refuses to overwrite a running executable.
	// (A macos:xcode guest's simctl check is runnerPreflight's, before the runner starts.)
	// The download is checked against the SHA-256s this command carries (runnerFetch).
	return fmt.Sprintf(`set -e; %[1]smkdir -p "$HOME/.local/bin"; bin="$HOME/.local/bin/rux-runner"; `+
		`%[5]schmod +x "$bin.$$"; mv -f "$bin.$$" "$bin"; `+
		`exec "$bin" runner --server "ws://$srv/runner" --thread %[2]s --token-file "%[3]s"%[4]s`,
		s.runnerServerVar(runtime), t.ID, runnerTokenFile(t), extra, runnerFetch(s.runnerSums(runtime)))
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (s *server) provisionRox(t *thread) {
	t.mu.Lock()
	m := t.meta
	t.mu.Unlock()
	if m.SharedGuest {
		s.provisionShared(t, m)
		return
	}
	// The runner clones the repo itself, with the GitHub token rix hands out, so rox
	// starts an empty guest. --no-git-agent keeps rox from forwarding the host's SSH
	// keys into it. --agents installs the thread's agent (Claude Code or Codex), which rix signs in through
	// rox's hooks before the runner starts.
	//
	// A local-directory project is the exception: rox up --local, run in the checkout, copies
	// it (unpushed commits and uncommitted files too) into the guest, and the runner works there.
	//
	// A repo whose branch has .rox.json or .rox.sh is set up the way rox up sets that repo up:
	// rox fetches the branch here and copies it into the guest (--clone-here, so the guest
	// still gets no Git access while it's set up), applies .rox.json and runs .rox.sh, and the
	// runner works in rox's checkout (roxfiles.go).
	runtime := cmpOr(m.Runtime, "container")
	project, dir := []string{"--no-project"}, s.dataDir
	var files roxFiles
	switch {
	case m.LocalDir != "":
		project, dir = []string{"--local"}, m.LocalDir
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			t.mu.Lock()
			t.appendLocked("rux", 0, ruxEv("rux_error", "text", "the project's directory "+dir+" is gone, so there's nothing to copy into a guest"))
			t.setStatusLocked("failed")
			t.mu.Unlock()
			return
		}
		files = readLocalRoxFiles(dir)
	case m.Repo != "":
		files = s.threadRoxFiles(t, m)
	}
	checkout := ""
	if m.LocalDir == "" && files.found() {
		name := projectName(m.Repo)
		project = []string{"--project", name, "--repo", m.Repo, "--clone-here", "--hook-output"}
		if m.Branch != "" {
			project = append(project, "--branch", m.Branch)
		}
		checkout = "$HOME/" + roxProjectID(name)
	}
	t.mu.Lock()
	t.meta.Checkout = checkout
	t.saveMeta()
	t.mu.Unlock()
	m.Checkout = checkout
	args := append(append([]string{"up", runtime}, project...), "--no-git-agent", "--agents", s.agentOf(m.Model))
	if s.proxy != nil {
		// The guest's models go through the authority's proxy, so no real sign-in goes in.
		args = append(args, "--credentials=false")
	} else {
		// Without the proxy, rix signs the guest's agent in itself: with the thread's accounts.
		args = append(args, roxAccountArgs(m.Accounts)...)
	}
	// The project's skills (skills.go): only those go in, from the vault's machine.
	args = append(args, s.roxSkillArgs(t, &m, files)...)
	if !remoteRuntime(runtime) {
		// Local guests reach the runner listener on the host's own network; remote ones
		// (Fly, Railway) need the tailnet.
		args = append(args, "--no-tailscale")
	}
	// What the thread sets wins over .rox.json, and .rox.json wins over rux's default memory.
	defaultMemory := s.memory
	if _, ok := files.setting(runtime, "memory"); ok {
		defaultMemory = ""
	}
	args = append(args, roxResourceArgs(runtime, m.CPUs, m.Memory, defaultMemory)...)
	if runtime == "container" && m.GuestEngine != "" {
		args = append(args, "--engine", m.GuestEngine) // the project's zone names the engine
	}
	if m.GuestKind == xcodeKind {
		image, err := s.xcodeImage(t)
		if err != nil {
			t.mu.Lock()
			t.appendLocked("rux", 0, ruxEv("rux_error", "text", roxUpFailed+"this thread needs a macOS guest with Xcode, and "+err.Error()))
			t.setStatusLocked("failed")
			t.mu.Unlock()
			return
		}
		m.GuestImage = image
		args = append(args, "--image", image)
	}
	// The runner isn't the command after --: rox runs that in a Rex session, when the guest
	// has Rex, and a session ties the runner to Rex. rux starts it itself once the guest is up.
	hookFail := false
	err := s.runLoggedIn(t, dir, s.roxBin, args, func(line string) {
		if hookFailed(line) {
			hookFail = true
		}
		if name := guestNameRe.FindString(line); name != "" {
			t.mu.Lock()
			if t.meta.Guest == "" {
				t.meta.Guest = name
				t.saveMeta()
			}
			t.mu.Unlock()
		}
	})
	t.mu.Lock()
	// The guest is the name rox up printed. It's not guessed from a list of guests, which
	// could pick one that another thread was starting at the same moment.
	guest, connected := t.meta.Guest, t.meta.Connected
	t.appendLocked("rux", 0, ruxEv("rux_guest", "name", guest))
	if err != nil {
		why := err.Error()
		if hookFail {
			why = hookFailure(m)
		}
		t.appendLocked("rux", 0, ruxEv("rux_error", "text", roxUpFailed+why))
		parent, parentAuth := t.meta.Parent, t.meta.ParentAuthority
		if !connected {
			t.setStatusLocked("failed")
		}
		t.mu.Unlock()
		if parent != "" && !connected {
			s.wakeParent(parent, parentAuth, fmt.Sprintf("%sworker %s (%q) failed to start: rox up failed: %v", wakePrefix, m.ID, m.Title, err))
		}
		return
	}
	t.skillsSyncedLocked()
	t.mu.Unlock()
	if guest == "" {
		s.failStart(t, m, "rox up finished but didn't say which guest it started, so there's nowhere to start the runner; check rox ls")
		return
	}
	t.event(ruxEv("rux_setup", "text", "starting the runner in "+guest))
	if out, err := s.runnerExec(guest, &m, s.runnerScript(&m, runtime, runnerLog(&m))).CombinedOutput(); err != nil {
		why := outputLine(string(out), err)
		if strings.Contains(string(out), xcodeCheckFailed) {
			// runnerPreflight's check, which runs in the foreground before the runner starts.
			why = fmt.Sprintf("%s from template %s (%v). Rebuild it with rox template macos --xcode --name %s, or check xcrun simctl help in it",
				xcodeCheckFailed, m.GuestImage, err, m.GuestImage)
		}
		s.failStart(t, m, fmt.Sprintf("couldn't start the runner in %s: %s", guest, why))
		return
	}
	t.mu.Lock()
	if !t.meta.Connected {
		t.setStatusLocked("starting")
	}
	t.mu.Unlock()
	go s.learnGuestKind(t) // for zone flags, when rox picked the engine
	s.watchConnect(t)
}

// failStart fails a thread whose guest came up but whose runner couldn't start, and tells the
// parent that started it, if any.
func (s *server) failStart(t *thread, m threadMeta, why string) {
	t.mu.Lock()
	t.appendLocked("rux", 0, ruxEv("rux_error", "text", why))
	connected := t.meta.Connected
	if !connected {
		t.setStatusLocked("failed")
	}
	t.mu.Unlock()
	if m.Parent != "" && !connected {
		s.wakeParent(m.Parent, m.ParentAuthority, fmt.Sprintf("%sworker %s (%q) failed to start: %s", wakePrefix, m.ID, m.Title, why))
	}
}

// runnerLog is the runner's log in the guest: one per thread when threads share the guest.
func runnerLog(m *threadMeta) string {
	if m.SharedGuest {
		return "$HOME/.rux/runner-" + m.ID + ".log"
	}
	return "$HOME/.rux/runner.log"
}

// runnerScript starts the thread's runner in the background in its guest, with the agents'
// environment, logging to log. It runs through rox exec, which needs nothing but SSH (no Rex),
// and returns as soon as the runner is started. runnerPreflight's checks run first, in the
// foreground, so their failure is rox exec's status and output.
func (s *server) runnerScript(m *threadMeta, runtime, log string) string {
	return runnerPreflight(m) + loadAgentEnv + writeRunnerToken(m) + `nohup bash -lc ` + shQuote(s.runnerCommand(m, runtime)) +
		` >>"` + log + `" 2>&1 </dev/null &`
}

// runnerTokenFile is where the runner reads its thread token in the guest. The token never
// goes in a command line, which every process in the guest can read.
func runnerTokenFile(m *threadMeta) string { return "$HOME/.rux/token-" + m.ID }

// writeRunnerToken is the shell that saves the thread token, read from the script's stdin
// (runnerExec passes it), to runnerTokenFile with mode 0600.
func writeRunnerToken(m *threadMeta) string {
	f := runnerTokenFile(m)
	return `mkdir -p "$HOME/.rux"; (umask 077; IFS= read -r t || [ -n "$t" ]; printf '%s' "$t" >"` + f + `.$$"; mv -f "` + f + `.$$" "` + f + `"); `
}

// runnerExec runs a runnerScript (or a script that includes writeRunnerToken) in guest
// through rox exec, with the thread token on its stdin.
func (s *server) runnerExec(guest string, m *threadMeta, script string) *exec.Cmd {
	cmd := exec.Command(s.roxBin, "exec", guest, "--stdin", "--", "sh", "-c", script)
	cmd.Stdin = strings.NewReader(m.Token + "\n")
	return cmd
}

// runnerPreflight checks the guest can do the thread's work before its runner starts: a guest
// for the iOS Simulator fails here when simctl doesn't run.
func runnerPreflight(m *threadMeta) string {
	if m.GuestKind == xcodeKind && !m.SharedGuest {
		return `if ! xcrun simctl help >/dev/null 2>&1; then echo "` + xcodeCheckFailed + `: xcrun simctl help failed" >&2; exit 1; fi; `
	}
	return ""
}

func (s *server) watchConnect(t *thread) {
	time.Sleep(time.Duration(connectWait.Load()))
	m := t.view()
	if m.Connected || m.Status != "starting" {
		return
	}
	// Both run rox, so not under t.mu.
	why := s.runnerDiagnosis(m.Guest, runnerLog(&m))
	hint := s.guestNetHint(guestRuntime(&m), m.Guest)
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.meta.Connected && t.meta.Status == "starting" {
		t.appendLocked("rux", 0, ruxEv("rux_error", "text",
			fmt.Sprintf("the guest's runner hasn't connected after 2 minutes; %s%s. Check it can reach this host on that port (rox shell %s)", why, hint, t.meta.Guest)))
	}
}

// connectWait is how long a started runner has to connect before rux says so, in
// nanoseconds; atomic because a test changes it while other tests' threads still start.
var connectWait atomic.Int64

func init() { connectWait.Store(int64(2 * time.Minute)) }

// runnerDiagnosis says what the guest shows of a runner that hasn't connected: whether its
// log exists, whether the runner was ever downloaded, and the log's last line. It's empty
// when the guest can't be asked.
func (s *server) runnerDiagnosis(guest, log string) string {
	if guest == "" || s.roxBin == "" {
		return ""
	}
	probe := `log="` + log + `"; if [ -x "$HOME/.local/bin/rux-runner" ]; then echo bin=yes; else echo bin=no; fi; ` +
		`if [ -f "$log" ]; then echo log=yes; tail -n 20 "$log"; else echo log=no; fi`
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, s.roxBin, "exec", guest, "--", "sh", "-c", probe).Output()
	if err != nil {
		return ""
	}
	return diagnoseRunner(string(out), log)
}

// diagnoseRunner reads runnerDiagnosis's probe output.
func diagnoseRunner(out, log string) string {
	lines := strings.Split(strings.TrimSpace(ansiRe.ReplaceAllString(out, "")), "\n")
	if len(lines) < 2 {
		return ""
	}
	bin, haveLog, rest := lines[0] == "bin=yes", lines[1] == "log=yes", lines[2:]
	shown := strings.Replace(log, "$HOME", "~", 1)
	last := ""
	for i := len(rest) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(rest[i]); l != "" {
			last = l
			break
		}
	}
	switch {
	case !haveLog:
		return "the runner never started in the guest (there's no " + shown + "); "
	case !bin && last != "":
		return "the guest never downloaded the runner from this host (" + shown + " ends: " + last + "); "
	case !bin:
		return "the guest never downloaded the runner from this host; "
	case last != "":
		return "the runner's log " + shown + " ends: " + last + "; "
	}
	return ""
}

// runLogged runs a command, streaming its output into the thread as rux_setup events.
func (s *server) runLogged(t *thread, bin string, args []string, onLine func(string)) error {
	return s.runLoggedIn(t, s.dataDir, bin, args, onLine)
}

// runLoggedIn is runLogged with the command's working directory set.
func (s *server) runLoggedIn(t *thread, dir, bin string, args []string, onLine func(string)) error {
	shown := strings.Join(args, " ")
	t.mu.Lock()
	if tok := t.meta.Token; tok != "" {
		shown = strings.ReplaceAll(shown, tok, "…")
	}
	t.mu.Unlock()
	t.event(ruxEv("rux_setup", "text", "$ "+filepath.Base(bin)+" "+shown))
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		sc.Split(scanLinesCR)
		for sc.Scan() {
			line := strings.TrimRight(ansiRe.ReplaceAllString(sc.Text(), ""), " \t")
			if line == "" {
				continue
			}
			if onLine != nil {
				onLine(line)
			}
			t.event(ruxEv("rux_setup", "text", line))
		}
		io.Copy(io.Discard, pr)
	}()
	err := cmd.Wait()
	pw.Close()
	<-done
	return err
}

// scanLinesCR splits on \n or \r so progress output becomes separate lines.
func scanLinesCR(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// ---- local backend (no sandbox; for exercising the app without Rox) ----

var localProcs sync.Map // thread ID -> *exec.Cmd

func (s *server) provisionLocal(t *thread) {
	t.mu.Lock()
	m := t.meta
	t.mu.Unlock()
	work := localWorkRoot(t, &m)
	_, port, _ := net.SplitHostPort(s.advertise)
	where := []string{"--dir", work, "--repo", m.Repo, "--branch", m.Branch}
	if m.Worktree != "" && m.Placement == "shared" {
		where = sharedArgs(&m) // a task's agent in the task's guest: by its workspace
	} else if m.ReadOnly {
		where = append(where, "--read-only")
	} else if m.AgentBranch != "" {
		where = append(where, "--work-branch", m.AgentBranch)
	}
	cmd := exec.Command(s.selfBin, append(append([]string{"runner", "--server", "ws://127.0.0.1:" + port + "/runner",
		"--thread", m.ID, "--state", filepath.Join(t.dir, "runner")}, where...),
		"--model", s.threadModel(&m), "--effort", m.Effort, "--role", m.Kind, "--engine", m.Engine)...)
	cmd.Env = append(os.Environ(), "RUX_THREAD_TOKEN="+m.Token) // not in its arguments, which every local process can read
	if s.proxy != nil {
		cmd.Args = append(cmd.Args, "--model-proxy", "http://127.0.0.1:"+port)
	}
	logf, _ := os.Create(filepath.Join(t.dir, "runner.log"))
	cmd.Stdout, cmd.Stderr = logf, logf
	t.event(ruxEv("rux_setup", "text", "starting local runner (unsandboxed) in "+work))
	if err := cmd.Start(); err != nil {
		t.event(ruxEv("rux_error", "text", "starting runner: "+err.Error()))
		t.setStatus("failed")
		return
	}
	localProcs.Store(m.ID, cmd)
	t.mu.Lock()
	if !t.meta.Connected {
		t.setStatusLocked("starting")
	}
	t.mu.Unlock()
	go cmd.Wait()
}

func (s *server) stopLocal(t *thread) {
	if v, ok := localProcs.LoadAndDelete(t.meta.ID); ok {
		v.(*exec.Cmd).Process.Kill()
	}
}

// routes builds the web app's routes and the guest listener's.
func (s *server) routes() (app, guest *http.ServeMux) {
	app = http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	app.Handle("GET /", withCSP(s.withAppName(http.FileServerFS(static))))
	s.friendApp = s.guestApp(withCSP(s.withAppName(http.FileServerFS(static))))
	app.HandleFunc("GET /api/me", s.handleMe)
	app.HandleFunc("GET /api/members", s.handleMembers)
	app.HandleFunc("POST /api/members", s.handleMemberAdd)
	app.HandleFunc("DELETE /api/members/{login}", s.handleMemberRemove)
	app.HandleFunc("PUT /api/threads/{id}/share", s.handleShare)
	app.HandleFunc("POST /api/threads/{id}/feedback/{fid}/send", s.handleFeedbackSend)
	app.HandleFunc("GET /manifest.json", s.handleManifest)
	app.HandleFunc("GET /next/manifest.json", s.handleNextManifest)
	app.HandleFunc("GET /sw.js", s.handleServiceWorker)
	app.HandleFunc("GET /icons/{file}", s.handleIcon)
	app.HandleFunc("GET /apple-touch-icon.png", s.handleIcon)
	app.HandleFunc("GET /apple-touch-icon-precomposed.png", s.handleIcon)
	app.HandleFunc("GET /api/push/key", s.handlePushKey)
	app.HandleFunc("POST /api/push/subscribe", s.handlePushSubscribe)
	app.HandleFunc("DELETE /api/push/subscribe", s.handlePushUnsubscribe)
	app.HandleFunc("GET /api/push/devices", s.handlePushDevices)
	app.HandleFunc("PATCH /api/push/devices/{id}", s.handlePushDevicePatch)
	app.HandleFunc("DELETE /api/push/devices/{id}", s.handlePushDeviceDelete)
	app.HandleFunc("POST /api/push/test", s.handlePushTest)
	app.HandleFunc("POST /api/push/viewing", s.handlePushViewing)
	app.HandleFunc("GET /api/push/contact", s.handlePushContact)
	app.HandleFunc("PUT /api/push/contact", s.handlePushContactUpdate)
	app.HandleFunc("GET /api/threads", s.handleList)
	app.HandleFunc("POST /api/threads", s.handleCreate)
	app.HandleFunc("GET /api/threads/{id}", s.handleGet)
	app.HandleFunc("GET /api/threads/{id}/events", s.handleEvents)
	app.HandleFunc("GET /api/threads/{id}/events/page", s.handleEventsPage)
	app.HandleFunc("POST /api/threads/{id}/messages", s.handleMessage)
	app.HandleFunc("POST /api/threads/{id}/interrupt", s.handleInterrupt)
	app.HandleFunc("GET /api/threads/{id}/agents", s.handleAgents)
	app.HandleFunc("GET /api/threads/{id}/usage", s.handleUsage)
	app.HandleFunc("POST /api/threads/{id}/budget", s.handleBudget)
	app.HandleFunc("GET /api/threads/{id}/agents/stream", s.handleTaskStream)
	app.HandleFunc("POST /api/threads/{id}/agents/interrupt", s.handleAgentsInterrupt)
	app.HandleFunc("GET /api/threads/{id}/agents/{name}/diff", s.handleAgentDiff)
	app.HandleFunc("GET /api/threads/{id}/timeline", s.handleTimeline)
	app.HandleFunc("GET /api/threads/{id}/results", s.handleResults)
	app.HandleFunc("POST /api/threads/{id}/decision", s.handleDecision)
	app.HandleFunc("POST /api/threads/{id}/native", s.handleNative)
	app.HandleFunc("POST /api/threads/{id}/native/release", s.handleNativeRelease)
	app.HandleFunc("POST /api/threads/{id}/sleep", s.handleSleep)
	app.HandleFunc("POST /api/threads/{id}/wake", s.handleWake)
	app.HandleFunc("POST /api/threads/{id}/restart", s.handleRestartGuest)
	app.HandleFunc("POST /api/threads/{id}/destroy", s.handleDestroy)
	app.HandleFunc("POST /api/guests/{name}/sleep", s.guestAction("sleep"))
	app.HandleFunc("POST /api/guests/{name}/wake", s.guestAction("wake"))
	app.HandleFunc("POST /api/guests/{name}/down", s.guestAction("down"))
	app.HandleFunc("POST /api/threads/{id}/archive", s.handleThreadArchive)
	app.HandleFunc("DELETE /api/threads/{id}", s.handleThreadDelete)
	app.HandleFunc("POST /api/projects/{id}/cleanup", s.handleProjectCleanup)
	app.HandleFunc("POST /api/projects/{id}/archive", s.handleProjectArchive)
	app.HandleFunc("DELETE /api/projects/{id}", s.handleProjectDelete)
	app.HandleFunc("GET /api/repos", s.handleRepos)
	app.HandleFunc("GET /api/github/pr", s.handlePR)
	app.HandleFunc("GET /api/fs/dirs", s.handleFsDirs)
	app.HandleFunc("POST /api/local/sessions", s.handleLocalSessionCreate)
	app.HandleFunc("DELETE /api/local/sessions", s.handleLocalSessionDelete)
	app.HandleFunc("POST /api/local/mcp", s.handleLocalMCP)
	app.HandleFunc("GET /api/projects", s.handleProjects)
	app.HandleFunc("POST /api/projects", s.handleProjectCreate)
	app.HandleFunc("GET /api/projects/{id}", s.handleProjectGet)
	app.HandleFunc("PATCH /api/projects/{id}", s.handleProjectUpdate)
	app.HandleFunc("POST /api/projects/{id}/manager", s.handleManagerMessage)
	app.HandleFunc("POST /api/lead", s.handleLeadMessage)
	app.HandleFunc("GET /api/monitor", s.handleMonitor)
	app.HandleFunc("GET /api/links", s.handleLinks)
	app.HandleFunc("POST /api/threads/{id}/ui/{ui}/answer", s.handleUIAnswer)
	app.HandleFunc("GET /api/threads/{id}/reviews", s.handleThreadReviews)
	app.HandleFunc("DELETE /api/threads/{id}/reviews/{rid}", s.handleReviewStop)
	app.HandleFunc("POST /api/threads/{id}/reviews/{rid}/links", s.handleReviewLinkCreate)
	app.HandleFunc("DELETE /api/threads/{id}/reviews/{rid}/links/{lid}", s.handleReviewLinkRevoke)
	app.HandleFunc("PATCH /api/threads/{id}/review-notes/{nid}", s.handleReviewNoteStatus)
	app.HandleFunc("POST /api/threads/{id}/review-notes/send", s.handleReviewSend)
	app.HandleFunc("GET /api/threads/{id}/review-notes/{nid}/shot", s.handleReviewShot)
	app.HandleFunc("GET /api/models", s.handleModels)
	app.HandleFunc("GET /api/accounts", s.handleAccounts)
	app.HandleFunc("GET /api/skills", s.handleSkills)
	app.HandleFunc("POST /api/skills/rescan", s.handleSkillsRescan)
	app.HandleFunc("PUT /api/skills/default", s.handleSkillsDefault)
	app.HandleFunc("GET /api/tools", s.handleToolsList)
	app.HandleFunc("POST /api/threads/{id}/settings", s.handleSettings)
	app.HandleFunc("GET /api/threads/{id}/assets/{file}", s.handleAssetGet)
	app.HandleFunc("GET /api/overview", s.handleOverview)
	app.HandleFunc("GET /api/overview/stream", s.handleOverviewStream)
	app.HandleFunc("GET /api/threads/{id}/subagents/{sub}/events", s.subAgent(s.handleEvents))
	app.HandleFunc("GET /api/threads/{id}/subagents/{sub}/events/page", s.subAgent(s.handleEventsPage))
	app.HandleFunc("GET /api/threads/{id}/events/{ev}/img/{n}", s.handleEventImage)
	app.HandleFunc("GET /api/threads/{id}/subagents/{sub}/events/{ev}/img/{n}", s.subAgent(s.handleEventImage))
	app.HandleFunc("PUT /api/threads/{id}/view", s.handleView)
	app.HandleFunc("PUT /api/threads/{id}/subagents/{sub}/view", s.subAgent(s.handleView))
	app.HandleFunc("GET /api/persona", s.handlePersona)
	app.HandleFunc("PUT /api/persona/name", s.handlePersonaName)
	app.HandleFunc("POST /api/persona/mascot", s.handleMascotGenerate)
	app.HandleFunc("PUT /api/persona/mascot", s.handleMascotSave)
	app.HandleFunc("DELETE /api/persona/mascot", s.handleMascotReset)
	app.HandleFunc("GET /api/theme", s.handleTheme)
	app.HandleFunc("PUT /api/theme", s.handleThemeUpdate)
	app.HandleFunc("DELETE /api/theme", s.handleThemeReset)
	app.HandleFunc("GET /api/prefs", s.handlePrefs)
	app.HandleFunc("PUT /api/prefs", s.handlePrefsUpdate)
	app.HandleFunc("GET /api/days", s.handleDays)
	app.HandleFunc("GET /api/days/{date}", s.handleDay)
	app.HandleFunc("POST /api/days/{date}/recap", s.handleDayRecap)
	app.HandleFunc("GET /api/pack", s.handlePack)
	app.HandleFunc("GET /api/capabilities", s.handleCapabilities)
	app.HandleFunc("GET /api/next/agents", s.handleNextAgents)
	app.HandleFunc("POST /api/next/compose", s.handleNextCompose)
	app.HandleFunc("GET /api/next/compose/{id}", s.handleNextComposeJob)
	app.HandleFunc("GET /api/next/metrics", s.handleNextMetrics)
	s.routesNextIDE(app)       // files, terminal, access registry (next_ide.go)
	s.routesNextWorkspace(app) // the workspace setup and its history (next_workspace.go)
	s.routesNextDesign(app)    // the design conversation with the composer (next_design.go)
	app.HandleFunc("POST /api/capabilities", s.handleCapabilitiesRefresh)
	app.HandleFunc("GET /api/update", s.handleUpdate)
	app.HandleFunc("POST /api/update", s.handleUpdate)
	app.HandleFunc("GET /api/pack/stream", s.handlePackStream)

	guest = http.NewServeMux()
	guest.HandleFunc("GET /runner", s.handleRunner)
	guest.HandleFunc("GET /git-credential", s.handleGitCredential)
	guest.HandleFunc("POST /assets", s.handleAssetUpload)
	guest.HandleFunc("/mcp", s.handleMCP)
	guest.HandleFunc("POST /ui", s.handleUIPost)
	guest.HandleFunc("/workspace", s.handleWorkspaceGuest) // rux workspace: the lead reads and changes the web workspace (next_workspace.go)
	guest.HandleFunc("POST /review", s.handleReviewStart)
	guest.HandleFunc("GET /review", s.handleReviewList)
	guest.HandleFunc("DELETE /review/{rid}", s.handleReviewStop)
	guest.HandleFunc("POST /review/{rid}/again", s.handleReviewAgain)
	guest.HandleFunc("/settings/{path...}", s.handleGuestSettings)
	if s.proxy != nil {
		guest.HandleFunc("/proxy/{provider}/{path...}", s.handleProxy)
	}
	guest.HandleFunc("GET /tools", s.handleGuestTools)
	guest.HandleFunc("POST /tools/run", s.handleGuestToolRun)
	guest.HandleFunc("GET /tools/runs/{run}", s.handleGuestToolStatus)
	guest.HandleFunc("POST /tools/runs/{run}/host-sim", s.handleHostSim) // loopback only: ios-sim runs on this machine
	guest.HandleFunc("GET /dl/rux-runner", func(w http.ResponseWriter, r *http.Request) {
		path, err := s.runnerFor(guestOS(r.URL.Query().Get("os")), guestArch(r.URL.Query().Get("arch")))
		if err != nil {
			log.Printf("serving the runner: %v", err)
			http.Error(w, err.Error(), 503)
			return
		}
		http.ServeFile(w, r, path)
	})
	return app, guest
}
