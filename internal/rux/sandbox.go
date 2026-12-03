package rux

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// rux sandbox DIR [--read PATH]... [--net] -- CMD...  (macOS)
//
// Runs CMD in DIR under a macOS sandbox profile: no network, writes only in
// DIR (and the system's temp folders), and nothing readable in your home
// folder except DIR and the --read paths. Credentials in the home folder
// (sandboxSecrets) and the ssh-agent socket stay out even then, and Unix
// sockets other than a few system services' are refused. --net allows
// outgoing TCP and UDP, for fetching packages. For actions that build code
// from a guest, whose build scripts the agent could have changed.
func runSandbox(args []string) {
	usage := usageLine("sandbox")
	var dir string
	var reads []string
	netOK := false
	i := 0
	for ; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			i++
			goto cmd
		case a == "--read" && i+1 < len(args):
			i++
			reads = append(reads, args[i])
		case a == "--net":
			netOK = true
		case dir == "" && !strings.HasPrefix(a, "-"):
			dir = a
		default:
			usageExit(usage)
		}
	}
cmd:
	if dir == "" || i >= len(args) {
		usageExit(usage)
	}
	dir = sandboxAbs(dir)
	home := sandboxAbs(os.Getenv("HOME"))
	tmp := filepath.Join(dir, ".sandbox-tmp")
	os.MkdirAll(tmp, 0o700)
	for i, r := range reads {
		reads[i] = sandboxAbs(r)
	}
	agentSock := ""
	if s := os.Getenv("SSH_AUTH_SOCK"); s != "" {
		agentSock = sandboxAbs(s)
	}
	profile, err := sandboxProfile(sandboxSpec{dir: dir, home: home, reads: reads, net: netOK, agentSock: agentSock})
	if err != nil {
		fail("rux sandbox: %v", err)
	}

	sb, err := exec.LookPath("sandbox-exec")
	if err != nil {
		fail("rux sandbox: sandbox-exec not found (macOS only)")
	}
	env := []string{"TMPDIR=" + tmp, "HOME=" + dir}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k != "TMPDIR" && k != "HOME" {
			env = append(env, kv)
		}
	}
	if err := os.Chdir(dir); err != nil {
		fail("rux sandbox: %v", err)
	}
	argv := append([]string{"sandbox-exec", "-p", profile}, args[i:]...)
	if err := syscall.Exec(sb, argv, env); err != nil {
		fail("rux sandbox: %v", err)
	}
}
