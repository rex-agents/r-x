package rux

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// An authority is named after the host it runs on. Nothing is stored: the name is read from the
// machine when it's used, so renaming the machine renames the authority with nothing else to do.
// (In a pack it keeps the name it joined under, since the other members know it by that; see
// authName.)

// hostNameSource reads the machine's name as the OS has it; tests swap it.
var hostNameSource = osHostName

// hostNameTTL is how long a read name is reused: authName is asked on most requests, and on macOS
// a read runs scutil.
var hostNameTTL = 5 * time.Second

var hostNameCache struct {
	sync.Mutex
	name string
	at   time.Time
}

// hostName is this machine's name made readable (humanHostName), read again after hostNameTTL.
func hostName() string {
	hostNameCache.Lock()
	defer hostNameCache.Unlock()
	if hostNameCache.name == "" || time.Since(hostNameCache.at) >= hostNameTTL {
		hostNameCache.name, hostNameCache.at = humanHostName(hostNameSource()), time.Now()
	}
	return hostNameCache.name
}

// osHostName is the machine's name. On macOS that's the local host name (System Settings ›
// General › Sharing), which is what the user chose; the kernel's host name there can be one DHCP
// or reverse DNS handed out.
func osHostName() string {
	if runtime.GOOS == "darwin" {
		if b, err := exec.Command("scutil", "--get", "LocalHostName").Output(); err == nil && strings.TrimSpace(string(b)) != "" {
			return string(b)
		}
	}
	h, _ := os.Hostname()
	return h
}

// humanHostName makes a host name read as a name: no domain ("mac-mini.local" and
// "box.tail1234.ts.net" are "mac-mini" and "box"), no surrounding space or trailing dot. An IP
// address stays whole, and no name at all is "local".
func humanHostName(h string) string {
	h = strings.TrimSuffix(strings.TrimSpace(h), ".")
	if net.ParseIP(h) == nil {
		h, _, _ = strings.Cut(h, ".")
	}
	if h == "" {
		return "local"
	}
	return h
}

// authName is this authority's name: the host's name, or, in a pack, the name it joined the pack
// under (the other members address it by that, so it stays until it leaves and joins again).
func (s *server) authName() string {
	if s.node != nil && s.node.InPack() {
		if n := s.node.Name(); n != "" {
			return n
		}
	}
	if s.name != "" { // tests: several authorities on one host need names of their own
		return s.name
	}
	return hostName()
}

// authorityLine tells a thread whose authority it works for.
func authorityLine(name string) string {
	return "You work for " + name + ", this user's rux authority (authorities are named after the machine they run on). If asked who runs you, say so."
}

// handlePersona is GET /api/persona: the authority's name, for clients that show it.
func (s *server) handlePersona(w http.ResponseWriter, r *http.Request) {
	writeJSONResp(w, 200, authapi.Persona{Name: s.authName()})
}
