package rux

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// A thread can ask for a bigger (or smaller) guest: cpus and memory go to rox up as --cpus
// and --memory. Unset, rox's own defaults apply (and rux's --memory for containers), so a
// thread without them starts the same guest as before. A project can set defaults for both.

// memorySize matches what rox up --memory accepts (internal/rox/lifecycle.go memoryPattern).
var memorySize = regexp.MustCompile(`(?i)^[0-9]+[KMGT]$`)

// validResources checks a thread's or project's cpus and memory and normalizes memory
// (trimmed, upper-case unit). 0 cpus and "" memory mean unset.
func validResources(cpus int, memory string) (int, string, error) {
	if cpus < 0 {
		return 0, "", fmt.Errorf("cpus must be a positive whole number")
	}
	memory = strings.ToUpper(strings.TrimSpace(memory))
	if memory != "" && (!memorySize.MatchString(memory) || memoryBytes(memory) == 0) {
		return 0, "", fmt.Errorf("memory must be a size such as 8G or 512M")
	}
	return cpus, memory, nil
}

// memoryBytes is a size such as 8G in bytes; 0 if it isn't one.
func memoryBytes(size string) uint64 {
	if !memorySize.MatchString(size) {
		return 0
	}
	n, err := strconv.ParseUint(size[:len(size)-1], 10, 64)
	if err != nil {
		return 0
	}
	shift := map[byte]uint{'K': 10, 'M': 20, 'G': 30, 'T': 40}[strings.ToUpper(size)[len(size)-1]]
	if n > (^uint64(0))>>shift {
		return 0
	}
	return n << shift
}

// resourcesText describes a thread's guest size for list_threads and read_thread; "" when
// it uses the defaults.
func resourcesText(cpus int, memory string) string {
	var parts []string
	if cpus > 0 {
		parts = append(parts, fmt.Sprintf("%d CPUs", cpus))
	}
	if memory != "" {
		parts = append(parts, memory+" memory")
	}
	return strings.Join(parts, ", ")
}

// checkResources validates a new thread's cpus and memory, its own and the project defaults it
// carries. The ones it sets itself must apply to the guest it gets: local is whether it runs on
// the host. Call it again once the runtime is known (a zone can pick it).
func checkResources(req *createReq, local bool) error {
	var err error
	if req.CPUs, req.Memory, err = validResources(req.CPUs, req.Memory); err != nil {
		return &reqError{400, err.Error()}
	}
	if req.DefaultCPUs, req.DefaultMemory, err = validResources(req.DefaultCPUs, req.DefaultMemory); err != nil {
		return &reqError{400, "the project's default " + err.Error()}
	}
	if req.CPUs != 0 || req.Memory != "" {
		switch {
		case req.Guest != "" && !local:
			return &reqError{400, "cpus and memory size a new guest; they don't apply to an existing guest"}
		case local:
			return &reqError{400, "cpus and memory size a guest; they don't apply to a thread run unsandboxed on the host"}
		case req.Runtime == "railway":
			return &reqError{400, "railway guests take no cpus or memory: Railway sizes sandboxes by plan"}
		}
	}
	return nil
}

// projectResources records a project's default cpus and memory on the request, unless it
// already carries defaults (from the authority that placed it, whose project they are). They
// travel apart from the request's own, since only the authority that runs it knows its runtime.
func projectResources(req *createReq, proj *project) {
	if proj == nil || req.DefaultCPUs != 0 || req.DefaultMemory != "" {
		return
	}
	req.DefaultCPUs, req.DefaultMemory = proj.CPUs, proj.Memory
}

// applyDefaults fills in the project's defaults where the request leaves its size unset, for a
// new guest that can take them (not an existing guest, the host, or Railway). runtime is known.
func applyDefaults(req *createReq, local bool) {
	if req.Guest == "" && !local && req.Runtime != "railway" {
		req.CPUs = cmp.Or(req.CPUs, req.DefaultCPUs)
		req.Memory = cmp.Or(req.Memory, req.DefaultMemory)
	}
	req.DefaultCPUs, req.DefaultMemory = 0, ""
}

// sizedKinds reports whether any of the guest kinds a request could be placed on is sized on its
// authority's host (a container or a VM), so the pack should place it by host size. Fly,
// Railway and Proxmox guests run elsewhere, and the host takes no size. No kinds: the runtime decides.
func sizedKinds(kinds []string, runtime string, local bool) bool {
	if local {
		return false
	}
	if len(kinds) == 0 {
		return !remoteRuntime(runtime)
	}
	for _, k := range kinds {
		if !remoteRuntime(k) && k != "host" {
			return true
		}
	}
	return false
}

// takesSize reports whether any of the kinds can take a size at all (everything but Railway and
// the host); no kinds: anything can.
func takesSize(kinds []string) bool {
	if len(kinds) == 0 {
		return true
	}
	for _, k := range kinds {
		if k != "railway" && k != "host" {
			return true
		}
	}
	return false
}

// checkFits fails a request this host can't give: more CPUs or memory than it has. Fly guests
// and Proxmox guests run elsewhere, so they aren't checked.
func (s *server) checkFits(runtime string, cpus int, memory string) error {
	if remoteRuntime(runtime) || (cpus == 0 && memory == "") {
		return nil
	}
	h := hostResources(s)
	if cpus > 0 && h.CPUs > 0 && cpus > h.CPUs {
		return &reqError{400, fmt.Sprintf("this authority (%s) has %d CPUs, fewer than the %d asked for", s.authName(), h.CPUs, cpus)}
	}
	if b := memoryBytes(memory); b > 0 && h.Mem > 0 && b > h.Mem {
		return &reqError{400, fmt.Sprintf("this authority (%s) has %s of memory, less than the %s asked for", s.authName(), gib(h.Mem), memory)}
	}
	return nil
}

// hostResources is the host a fit is checked against (it takes s.mu); tests replace it.
var hostResources = func(s *server) authapi.HostInfo { return s.localHost() }

func gib(b uint64) string {
	return strconv.FormatFloat(float64(b)/(1<<30), 'f', 1, 64) + "G"
}

// roxResourceArgs are rox up's flags for a thread's guest. A container gets the authority's
// --memory unless the thread sets its own; other runtimes get rox's defaults.
func roxResourceArgs(runtime string, cpus int, memory, serverMemory string) []string {
	var out []string
	if cpus > 0 {
		out = append(out, "--cpus", strconv.Itoa(cpus))
	}
	if memory == "" && runtime == "container" {
		memory = serverMemory
	}
	if memory != "" {
		out = append(out, "--memory", memory)
	}
	return out
}
