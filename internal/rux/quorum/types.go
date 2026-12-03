// Package quorum joins rux authorities into a pack: membership, host reports, leader
// election and the replicated config (hashicorp/raft), placement with term fencing, and a
// vault the pack shares through its vault host. See docs/rux/quorum.md.
//
// The authority constructs a Node with callbacks, mounts Node.Handler on its quorum
// listener (default port 7710) and adapts Node.Pack and Node.Vault to its own interfaces.
package quorum

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// DefaultPort is the quorum listener's default port.
const DefaultPort = 7710

// Errors the authority and UI tell apart.
var (
	ErrNotInPack        = errors.New("this authority isn't in a pack. Run rux quorum create or rux quorum join")
	ErrNoLeader         = errors.New("the pack has no leader right now")
	ErrNotLeader        = errors.New("this authority isn't the pack leader")
	ErrStaleTerm        = errors.New("placement is from an older leader term")
	ErrNoCapacity       = errors.New("no authority in the pack has a free guest slot")
	ErrNoneOnline       = errors.New("no authority in the pack is online")
	ErrIncapable        = errors.New("no authority in the pack can run the guest types this thread may use")
	ErrUnknownAuthority = errors.New("no such authority in the pack")
	ErrTooSmall         = errors.New("no authority in the pack has the CPUs and memory asked for")
	ErrVaultUnreachable = errors.New("vault unreachable")
	ErrVaultDenied      = errors.New("the vault host's policy doesn't allow this secret")
	ErrSecretMissing    = errors.New("the vault host doesn't have this secret")
	ErrBadCode          = errors.New("that join code is wrong or has expired")
	ErrNotPlaced        = errors.New("the pack leader didn't make this placement")
)

// HostInfo describes a machine, as its authority reports it.
type HostInfo struct {
	OS         string   `json:"os"`
	CPUs       int      `json:"cpus"`
	Mem        uint64   `json:"mem"`
	MemUsed    uint64   `json:"mem_used,omitempty"`
	Disk       uint64   `json:"disk,omitempty"`
	DiskFree   uint64   `json:"disk_free,omitempty"`
	Load       float64  `json:"load"`
	GuestsMax  int      `json:"guests_max"`
	GuestsUsed int      `json:"guests_used"`
	Caps       []string `json:"caps,omitempty"` // kinds of guest it can run; nil: not reported
	// Update is the member's version and update status (authapi.UpdateStatus), opaque here.
	Update json.RawMessage `json:"update,omitempty"`
}

// Report is what a member pushes to the leader every 2s and on change. Threads and Subagents
// are opaque to the quorum: the authority's own wire types (internal/rux/authapi).
type Report struct {
	Authority string            `json:"authority"`
	Host      HostInfo          `json:"host"`
	Threads   []json.RawMessage `json:"threads"`
	Subagents []json.RawMessage `json:"subagents"`
	Term      uint64            `json:"term"`
	Started   string            `json:"started,omitempty"` // RFC 3339 time the authority started
	Guests    []json.RawMessage `json:"guests,omitempty"`  // authapi.GuestInfo, opaque here
	Clients   []json.RawMessage `json:"clients,omitempty"` // authapi.ClientInfo of the UIs connected to this authority
	Nodes     []json.RawMessage `json:"nodes,omitempty"`   // authapi.NodeInfo of the Proxmox nodes it reaches, opaque here
}

// AuthorityInfo is one authority in the pack view (GET /api/pack "authorities").
type AuthorityInfo struct {
	Name      string            `json:"name"`
	URL       string            `json:"url"`
	Status    string            `json:"status"` // online, stale or unreachable
	Host      HostInfo          `json:"host"`
	Local     bool              `json:"local"`
	Started   string            `json:"started,omitempty"`
	Threads   []json.RawMessage `json:"threads,omitempty"`
	Subagents []json.RawMessage `json:"subagents,omitempty"`
	Guests    []json.RawMessage `json:"guests,omitempty"`
	Nodes     []json.RawMessage `json:"nodes,omitempty"`
}

// PackSnapshot is the pack view (GET /api/pack).
type PackSnapshot struct {
	Seq         uint64          `json:"seq"`
	Leader      string          `json:"leader"`
	Term        uint64          `json:"term"`
	VaultHost   string          `json:"vault_host"`
	VaultOK     bool            `json:"vault_ok"`
	Degraded    bool            `json:"degraded,omitempty"`
	Authorities []AuthorityInfo `json:"authorities"`
	// Clients are the UIs connected to any online authority (authapi.ClientInfo, opaque here).
	Clients []json.RawMessage `json:"clients,omitempty"`
}

// PackDelta is one change on the pack stream. Type is "pack" (Pack is a full snapshot, sent
// on leader, term, vault or membership changes), "authority" (Authority changed) or
// "authority.remove" (Name left). A gap in Seq means the receiver should take a snapshot.
type PackDelta struct {
	Seq       uint64         `json:"seq"`
	Type      string         `json:"type"`
	Name      string         `json:"name,omitempty"`
	Authority *AuthorityInfo `json:"authority,omitempty"`
	Pack      *PackSnapshot  `json:"pack,omitempty"`
}

// PackSource is the pack view the authority serves: a snapshot plus a delta channel.
type PackSource interface {
	Snapshot() PackSnapshot
	Subscribe() (<-chan PackDelta, func())
}

// PlaceRequest asks the leader where new work runs.
type PlaceRequest struct {
	Requester string   `json:"requester"`
	Pinned    string   `json:"pinned,omitempty"` // "placement": {"authority": NAME}
	Kinds     []string `json:"kinds,omitempty"`  // only authorities that can run one of these guest kinds (HostInfo.Caps)
	Zoned     bool     `json:"zoned,omitempty"`  // the project is zoned: authorities that haven't reported capabilities are skipped
	CPUs      int      `json:"cpus,omitempty"`   // the guest's CPUs: only hosts with at least this many
	Mem       uint64   `json:"mem,omitempty"`    // the guest's memory in bytes: only hosts with at least this much
}

// Placement is a decision, to be executed by Authority. Executors reject a Term older than
// the newest they have seen (fencing).
type Placement struct {
	ID        string          `json:"id,omitempty"`
	Authority string          `json:"authority"`
	URL       string          `json:"url,omitempty"`
	Term      uint64          `json:"term"`
	Requester string          `json:"requester,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	// Remote is set on a placement another authority brought over /quorum/execute, once it has
	// been checked with the leader. Its payload is the other authority's, so the executor
	// keeps it to what that authority may ask for.
	Remote bool `json:"-"`
}

// Member is one authority in the replicated config.
type Member struct {
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	TokenHash string    `json:"token_hash"` // sha256 of the member's bearer token, hex
	Joined    time.Time `json:"joined"`
}

// MemberPolicy lists the secrets a member may ask the vault host for. "*" allows all.
type MemberPolicy struct {
	Allow []string `json:"allow"`
}

// Policy is the vault policy: {"members": {"NAME": {"allow": ["ANTHROPIC_API_KEY", "github"]}}}.
type Policy struct {
	Members map[string]MemberPolicy `json:"members"`
}

// Allows reports whether member may read secret. A named account's secret, NAME@ACCOUNT, is
// allowed by that exact name or, for the model providers' credentials, by PROVIDER@ACCOUNT:
// anthropic@work allows ANTHROPIC_API_KEY@work, CLAUDE_CODE_OAUTH_TOKEN@work and claude@work;
// openai@work allows OPENAI_API_KEY@work and codex@work. Names without @ are the default
// account's, as they always were.
func (p Policy) Allows(member, secret string) bool {
	alias := ""
	if base, account, named := strings.Cut(secret, "@"); named {
		if provider := AccountProviders[base]; provider != "" {
			alias = provider + "@" + account
		}
	}
	for _, a := range p.Members[member].Allow {
		if a == "*" || a == secret || (alias != "" && a == alias) {
			return true
		}
	}
	return false
}

// AccountProviders maps the model credentials' names to the provider a PROVIDER@ACCOUNT policy
// entry names.
var AccountProviders = map[string]string{"ANTHROPIC_API_KEY": "anthropic", "CLAUDE_CODE_OAUTH_TOKEN": "anthropic",
	"claude": "anthropic", "OPENAI_API_KEY": "openai", "codex": "openai"}

// ClusterConfig is the small replicated state.
type ClusterConfig struct {
	Members      map[string]Member `json:"members"`
	Succession   []string          `json:"succession"`
	VaultHost    string            `json:"vault_host"`
	VaultHostURL string            `json:"vault_host_url,omitempty"`
	// PrevVaultHost is the vault host before the last move, and its address then.
	PrevVaultHost    string `json:"prev_vault_host,omitempty"`
	PrevVaultHostURL string `json:"prev_vault_host_url,omitempty"`
	// Policy is a copy of the vault host's policy, for every member to read and for a new vault
	// host to start from when the old one is gone. The vault host answers from its own.
	Policy          Policy                     `json:"policy"`
	ProjectDefaults map[string]json.RawMessage `json:"project_defaults,omitempty"`
}

// Status is what rux quorum status shows.
type Status struct {
	InPack       bool     `json:"in_pack"`
	Name         string   `json:"name"`
	Leader       string   `json:"leader"`
	Term         uint64   `json:"term"`
	IsLeader     bool     `json:"is_leader"`
	Members      []Member `json:"members"`
	Voters       []string `json:"voters"`
	VaultHost    string   `json:"vault_host"`
	VaultOK      bool     `json:"vault_ok"`
	AutoFailover bool     `json:"auto_failover"` // three or more members
	SSHAgent     string   `json:"ssh_agent"`
	Degraded     string   `json:"degraded,omitempty"`
	// Slots is each authority as the pack view has it (the leader's): whether it's online, and
	// the guest slots it reports, which is what placement goes by.
	Slots []AuthoritySlots `json:"slots,omitempty"`
}

// AuthoritySlots is one authority's line in Status.Slots.
type AuthoritySlots struct {
	Name   string   `json:"name"`
	Status string   `json:"status"` // online, stale or unreachable
	Used   int      `json:"used"`
	Max    int      `json:"max"`
	Caps   []string `json:"caps,omitempty"` // nil: not reported
}

// DefaultAllow is the policy a member gets when it joins: the model providers' credentials
// (Anthropic, Claude Code, OpenAI and Codex) and GitHub. Any other secret is denied until the
// vault host's operator allows it with rux quorum policy.
var DefaultAllow = []string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "OPENAI_API_KEY", "claude", "codex", "github"}
