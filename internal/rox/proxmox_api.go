package rox

// A small client for the Proxmox VE REST API (https://pve.proxmox.com/pve-docs/api-viewer/),
// shared by the proxmox backends: LXC containers, Linux VMs and Windows VMs. It signs in
// with an API token, so rox can run on any machine that reaches the node's port 8006.
//
// The token is only ever sent in the Authorization header. It never appears in errors,
// logs or the guest record, which keeps the path of the file holding it instead.

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// proxmoxTokenPattern is an API token as Proxmox prints it: USER@REALM!TOKENID=SECRET.
var proxmoxTokenPattern = regexp.MustCompile(`^[^\s@!=]+@[^\s@!=]+![A-Za-z][A-Za-z0-9._-]*=[0-9a-fA-F-]{8,}$`)

// ProxmoxConn is how to reach and sign in to one Proxmox VE node.
type ProxmoxConn struct {
	// URL is the API's base, such as https://pve.example.net:8006. /api2/json is added.
	URL string
	// Node is the node guests run on, as Proxmox names it (pvesh get /nodes).
	Node string
	// Token is USER@REALM!TOKENID=SECRET.
	Token string
	// Fingerprint pins the node's TLS certificate by its SHA-256, as Proxmox shows it under
	// Certificates. Empty means the system's CAs verify it, unless Insecure is set.
	Fingerprint string
	Insecure    bool
}

// ProxmoxError is an error the API answered with.
type ProxmoxError struct {
	Method, Path string
	Status       int
	// Message is Proxmox's reason, which it sends in the HTTP status line.
	Message string
	// Params are per-parameter problems, for a 400.
	Params map[string]string
}

func (e *ProxmoxError) Error() string {
	msg := fmt.Sprintf("Proxmox %s %s failed (%d)", e.Method, e.Path, e.Status)
	if e.Message != "" {
		msg += ": " + e.Message
	}
	if len(e.Params) > 0 {
		var keys []string
		for k := range e.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			parts = append(parts, k+": "+strings.TrimSpace(e.Params[k]))
		}
		msg += " (" + strings.Join(parts, "; ") + ")"
	}
	return msg
}

// proxmoxMissing reports whether err says the guest doesn't exist. Proxmox answers a missing
// VMID with a 500 whose reason names the config file, and newer releases with a 404.
func proxmoxMissing(err error) bool {
	var pe *ProxmoxError
	if !errors.As(err, &pe) {
		return false
	}
	m := strings.ToLower(pe.Message)
	return pe.Status == 404 || strings.Contains(m, "does not exist") || strings.Contains(m, "no such vm") ||
		strings.Contains(m, "not found")
}

// proxmoxClient talks to one node's API.
type proxmoxClient struct {
	base  string // https://host:8006/api2/json
	node  string
	token string
	http  *http.Client
	// poll is how often waitTask asks after a task.
	poll time.Duration
}

// proxmoxPoll is waitTask's interval; tests shorten it.
var proxmoxPoll = 2 * time.Second

// newProxmoxClient checks c and returns a client for it.
func newProxmoxClient(c ProxmoxConn) (*proxmoxClient, error) {
	u, err := url.Parse(strings.TrimRight(c.URL, "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("Expected an https:// URL for the Proxmox node, such as https://pve.example.net:8006, not %q", c.URL)
	}
	if u.Port() == "" {
		u.Host += ":8006"
	}
	u.Path = strings.TrimSuffix(u.Path, "/api2/json") + "/api2/json"
	if !lowerName.MatchString(strings.ToLower(c.Node)) {
		return nil, errors.New("Set the Proxmox node's name, as pvesh get /nodes lists it")
	}
	if !proxmoxTokenPattern.MatchString(c.Token) {
		// Never echo the token: it holds the secret.
		return nil, errors.New("Expected a Proxmox API token such as rox@pve!rox=0b5c…, as USER@REALM!TOKENID=SECRET")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	switch {
	case c.Fingerprint != "":
		want, err := parseFingerprint(c.Fingerprint)
		if err != nil {
			return nil, err
		}
		// A pinned certificate is checked by its hash alone: Proxmox's own is self-signed.
		tlsConfig.InsecureSkipVerify = true
		tlsConfig.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("the Proxmox node sent no TLS certificate")
			}
			got := sha256.Sum256(raw[0])
			if !bytes.Equal(got[:], want) {
				return fmt.Errorf("the Proxmox node's TLS certificate has fingerprint %s, not the pinned one", formatFingerprint(got[:]))
			}
			return nil
		}
	case c.Insecure:
		tlsConfig.InsecureSkipVerify = true
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig
	return &proxmoxClient{base: u.String(), node: c.Node, token: c.Token, poll: proxmoxPoll,
		http: &http.Client{Transport: transport, Timeout: 90 * time.Second}}, nil
}

func parseFingerprint(s string) ([]byte, error) {
	clean := strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(strings.TrimPrefix(strings.ToLower(s), "sha256:")))
	b, err := hex.DecodeString(clean)
	if err != nil || len(b) != sha256.Size {
		return nil, fmt.Errorf("Expected a SHA-256 certificate fingerprint such as AB:CD:…, 32 bytes in hex, not %q", s)
	}
	return b, nil
}

func formatFingerprint(b []byte) string {
	parts := make([]string, len(b))
	for i, x := range b {
		parts[i] = fmt.Sprintf("%02X", x)
	}
	return strings.Join(parts, ":")
}

// proxmoxParams are a request's parameters. Values are strings, ints or bools (sent as 0 or 1).
type proxmoxParams map[string]any

func (p proxmoxParams) values() url.Values {
	v := url.Values{}
	for k, x := range p {
		switch x := x.(type) {
		case bool:
			v.Set(k, map[bool]string{true: "1", false: "0"}[x])
		case nil:
		default:
			v.Set(k, fmt.Sprint(x))
		}
	}
	return v
}

// call sends one request and decodes its data into out, which may be nil. GET and DELETE send
// params in the query, POST and PUT as a form.
func (c *proxmoxClient) call(method, path string, params proxmoxParams, out any) error {
	return c.do(method, path, params.values(), out)
}

// do is call with the parameters as a form, for parameters that repeat, such as arrays.
func (c *proxmoxClient) do(method, path string, form url.Values, out any) error {
	target := c.base + path
	var body io.Reader
	encoded := form.Encode()
	if method == http.MethodGet || method == http.MethodDelete {
		if encoded != "" {
			target += "?" + encoded
		}
	} else {
		body = strings.NewReader(encoded)
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// url.Error repeats the URL, which carries no secret: the token is only in a header.
		return fmt.Errorf("Could not reach the Proxmox API: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	var envelope struct {
		Data    json.RawMessage   `json:"data"`
		Errors  map[string]string `json:"errors"`
		Message string            `json:"message"`
	}
	_ = json.Unmarshal(data, &envelope)
	if resp.StatusCode/100 != 2 {
		reason := strings.TrimSpace(strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode)))
		if envelope.Message != "" {
			reason = strings.TrimSpace(envelope.Message)
		}
		if resp.StatusCode == http.StatusUnauthorized {
			reason = "the API token was refused; check it and that it hasn't expired"
		}
		return &ProxmoxError{Method: method, Path: path, Status: resp.StatusCode, Message: reason, Params: envelope.Errors}
	}
	if out == nil || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return nil
	}
	if err := json.Unmarshal(envelope.Data, out); err != nil {
		return fmt.Errorf("Proxmox %s %s returned unexpected data: %w", method, path, err)
	}
	return nil
}

func (c *proxmoxClient) get(path string, params proxmoxParams, out any) error {
	return c.call(http.MethodGet, path, params, out)
}

func (c *proxmoxClient) put(path string, params proxmoxParams) error {
	return c.call(http.MethodPut, path, params, nil)
}

// task sends a request that starts a task, such as a create, start or delete, and waits for it.
// It returns the task's UPID. Some calls (a config change or a resize, depending on the
// release) finish at once and return no task, which counts as done.
func (c *proxmoxClient) task(method, path string, params proxmoxParams, timeout time.Duration) (string, error) {
	var data any
	if err := c.call(method, path, params, &data); err != nil {
		return "", err
	}
	upid, _ := data.(string)
	if !strings.HasPrefix(upid, "UPID:") {
		return "", nil
	}
	return upid, c.waitTask(upid, timeout)
}

// upidNode is the node a task runs on, the UPID's second field.
func upidNode(upid string) string {
	fields := strings.Split(upid, ":")
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

func taskPath(upid string) string {
	return "/nodes/" + url.PathEscape(upidNode(upid)) + "/tasks/" + url.PathEscape(upid)
}

// waitTask waits until the task stops, and fails unless it ended OK. Proxmox reports a task's
// warnings as "WARNINGS: n", which still means it worked.
func (c *proxmoxClient) waitTask(upid string, timeout time.Duration) error {
	if upidNode(upid) == "" {
		return fmt.Errorf("Proxmox returned a malformed task id %q", upid)
	}
	deadline := time.Now().Add(timeout)
	for {
		var st struct {
			Status     string `json:"status"`
			ExitStatus string `json:"exitstatus"`
		}
		err := c.get(taskPath(upid)+"/status", nil, &st)
		if err != nil {
			var pe *ProxmoxError
			// A task's status can briefly 500 while it's being written; a refusal won't get better.
			if errors.As(err, &pe) && pe.Status != 500 || time.Now().After(deadline) {
				return err
			}
		} else if st.Status == "stopped" {
			if st.ExitStatus == "OK" || strings.HasPrefix(st.ExitStatus, "WARNINGS") {
				return nil
			}
			reason := st.ExitStatus
			if lines, _ := c.taskLog(upid); len(lines) > 0 {
				tail := lines
				if len(tail) > 6 {
					tail = tail[len(tail)-6:]
				}
				reason += "\n" + strings.Join(tail, "\n")
			}
			return fmt.Errorf("The Proxmox task %s failed: %s", taskType(upid), reason)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Timed out waiting for the Proxmox task %s (%s)", taskType(upid), upid)
		}
		time.Sleep(c.poll)
	}
}

func taskType(upid string) string {
	fields := strings.Split(upid, ":")
	if len(fields) > 6 {
		return fields[5] + " " + fields[6]
	}
	return upid
}

// taskLog is the task's output, line by line.
func (c *proxmoxClient) taskLog(upid string) ([]string, error) {
	var entries []struct {
		N int    `json:"n"`
		T string `json:"t"`
	}
	if err := c.get(taskPath(upid)+"/log", proxmoxParams{"start": 0, "limit": 5000}, &entries); err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].N < entries[j].N })
	lines := make([]string, len(entries))
	for i, e := range entries {
		lines[i] = e.T
	}
	return lines, nil
}

// version is the node's Proxmox VE release, which also checks the URL and token work.
func (c *proxmoxClient) version() (string, error) {
	var v struct {
		Version string `json:"version"`
		Release string `json:"release"`
	}
	if err := c.get("/version", nil, &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

// nextID is a free VMID. Two launches can be handed the same one, so a create that finds it
// taken asks again (see createWithID).
func (c *proxmoxClient) nextID() (int, error) {
	var raw json.RawMessage
	if err := c.get("/cluster/nextid", nil, &raw); err != nil {
		return 0, err
	}
	// Proxmox returns the id as a string; accept a number too.
	var s string
	if json.Unmarshal(raw, &s) != nil {
		s = string(raw)
	}
	id, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || id < 100 {
		return 0, fmt.Errorf("Proxmox returned an unexpected next VMID %s", raw)
	}
	return id, nil
}

// createWithID runs create with a fresh VMID, asking for another when the one it got was taken
// in the meantime. onID is called with each VMID before it's used, so a record can keep it.
func (c *proxmoxClient) createWithID(onID func(int), create func(vmid int) error) (int, error) {
	var last error
	for range 4 {
		id, err := c.nextID()
		if err != nil {
			return 0, err
		}
		onID(id)
		last = create(id)
		if last == nil {
			return id, nil
		}
		if !strings.Contains(strings.ToLower(last.Error()), "already exist") {
			return 0, last
		}
	}
	return 0, last
}

// Guest paths. kind is "lxc" or "qemu".
func (c *proxmoxClient) nodePath() string { return "/nodes/" + url.PathEscape(c.node) }

func (c *proxmoxClient) guestPath(kind string, vmid int) string {
	return fmt.Sprintf("%s/%s/%d", c.nodePath(), kind, vmid)
}

// guestStatus is a guest's status/current: running or stopped (or paused, for a VM).
func (c *proxmoxClient) guestStatus(kind string, vmid int) (string, error) {
	var st struct {
		Status string `json:"status"`
	}
	if err := c.get(c.guestPath(kind, vmid)+"/status/current", nil, &st); err != nil {
		return "", err
	}
	return st.Status, nil
}

// guestConfig is a guest's current config.
func (c *proxmoxClient) guestConfig(kind string, vmid int) (map[string]any, error) {
	var cfg map[string]any
	if err := c.get(c.guestPath(kind, vmid)+"/config", nil, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// startGuest, shutdownGuest, stopGuest and deleteGuest work alike for LXC and QEMU.
func (c *proxmoxClient) startGuest(kind string, vmid int, timeout time.Duration) error {
	_, err := c.task(http.MethodPost, c.guestPath(kind, vmid)+"/status/start", nil, timeout)
	return err
}

// shutdownGuest asks the guest to shut down, and stops it outright if it hasn't after grace.
func (c *proxmoxClient) shutdownGuest(kind string, vmid int, grace time.Duration) error {
	_, err := c.task(http.MethodPost, c.guestPath(kind, vmid)+"/status/shutdown",
		proxmoxParams{"timeout": int(grace.Seconds()), "forceStop": true}, grace+2*time.Minute)
	return err
}

func (c *proxmoxClient) stopGuest(kind string, vmid int) error {
	_, err := c.task(http.MethodPost, c.guestPath(kind, vmid)+"/status/stop", nil, 3*time.Minute)
	return err
}

// deleteGuest removes a stopped guest with its disks, and from backup jobs, HA and replication.
func (c *proxmoxClient) deleteGuest(kind string, vmid int) error {
	_, err := c.task(http.MethodDelete, c.guestPath(kind, vmid),
		proxmoxParams{"purge": true, "destroy-unreferenced-disks": true}, 10*time.Minute)
	return err
}

// proxmoxAgentResult unwraps a guest agent answer, which Proxmox nests under "result".
type proxmoxAgentResult[T any] struct {
	Result T `json:"result"`
}

// agentPing checks the VM's QEMU guest agent answers.
func (c *proxmoxClient) agentPing(vmid int) error {
	return c.call(http.MethodPost, c.guestPath("qemu", vmid)+"/agent/ping", nil, nil)
}

// proxmoxInterface is one network interface the guest agent reports.
type proxmoxInterface struct {
	Name      string `json:"name"`
	Hardware  string `json:"hardware-address"`
	Addresses []struct {
		Type    string `json:"ip-address-type"`
		Address string `json:"ip-address"`
		Prefix  int    `json:"prefix"`
	} `json:"ip-addresses"`
}

// agentInterfaces is the VM's network interfaces, from its guest agent.
func (c *proxmoxClient) agentInterfaces(vmid int) ([]proxmoxInterface, error) {
	var out proxmoxAgentResult[[]proxmoxInterface]
	if err := c.get(c.guestPath("qemu", vmid)+"/agent/network-get-interfaces", nil, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// agentReadFile reads a small file in the VM through its guest agent. Proxmox returns at most
// 16 MiB and says when it cut the file short.
func (c *proxmoxClient) agentReadFile(vmid int, file string) (string, error) {
	var out struct {
		Content   string `json:"content"`
		Truncated bool   `json:"truncated"`
	}
	if err := c.get(c.guestPath("qemu", vmid)+"/agent/file-read", proxmoxParams{"file": file}, &out); err != nil {
		return "", err
	}
	if out.Truncated {
		return "", fmt.Errorf("%s in VM %d is too large to read through the guest agent", file, vmid)
	}
	return out.Content, nil
}

// agentExec starts a command in the VM through its guest agent and waits for it, returning its
// exit code and output. Windows VMs use it before they have an SSH server.
func (c *proxmoxClient) agentExec(vmid int, argv []string, input string, timeout time.Duration) (int, string, string, error) {
	// command is an array parameter; Proxmox takes it as repeated form fields.
	form := url.Values{}
	for _, a := range argv {
		form.Add("command", a)
	}
	if input != "" {
		form.Set("input-data", input)
	}
	var started struct {
		PID int `json:"pid"`
	}
	if err := c.do(http.MethodPost, c.guestPath("qemu", vmid)+"/agent/exec", form, &started); err != nil {
		return 0, "", "", err
	}
	deadline := time.Now().Add(timeout)
	for {
		var st struct {
			Exited   bool   `json:"exited"`
			ExitCode int    `json:"exitcode"`
			OutData  string `json:"out-data"`
			ErrData  string `json:"err-data"`
		}
		if err := c.get(c.guestPath("qemu", vmid)+"/agent/exec-status", proxmoxParams{"pid": started.PID}, &st); err != nil {
			return 0, "", "", err
		}
		if st.Exited {
			return st.ExitCode, st.OutData, st.ErrData, nil
		}
		if time.Now().After(deadline) {
			return 0, "", "", fmt.Errorf("Timed out waiting for %s in VM %d", argv[0], vmid)
		}
		time.Sleep(c.poll)
	}
}

// urlencodeAll percent-encodes everything but unreserved characters, as Proxmox expects of
// values it documents as urlencoded, such as a VM's cloud-init sshkeys.
func urlencodeAll(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.' || ch == '~' {
			b.WriteByte(ch)
		} else {
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}

// proxmoxTokenFromFile reads a token file, which only its owner may read.
func proxmoxTokenFromFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("Could not read the Proxmox API token file %s: %w", path, err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s holds a Proxmox API token, so only you may read it. Run chmod 600 %s", path, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}
