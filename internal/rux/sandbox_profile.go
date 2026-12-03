package rux

import (
	"fmt"
	"path/filepath"
	"strings"
)

// sandboxAbs is p absolute, with its symlinks resolved when it exists: the sandbox matches real paths.
func sandboxAbs(p string) string {
	p, err := filepath.Abs(p)
	if err == nil {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
	}
	return p
}

// sandboxSecrets are the paths in the home folder that sandboxed commands may never read or
// write, whatever DIR and the --read paths are: rux's own data, SSH and cloud credentials, the
// GitHub CLI's token and the keychains.
var sandboxSecrets = []string{".rux", ".ssh", "Library/Keychains", ".config/gh", ".aws", ".netrc",
	".git-credentials", ".gnupg", ".docker", ".kube"}

// sandboxSpec is what a rux sandbox profile allows.
type sandboxSpec struct {
	dir, home string   // absolute, symlinks resolved
	reads     []string // extra readable paths (--read), absolute
	net       bool     // --net: outgoing TCP and UDP, for fetching packages
	agentSock string   // $SSH_AUTH_SOCK, denied
}

// sandboxProfile is the sandbox-exec profile for spec. DIR may not be the home folder or contain
// any of sandboxSecrets, since DIR stays writable.
func sandboxProfile(spec sandboxSpec) (string, error) {
	dir, home := spec.dir, spec.home
	q := func(s string) string { return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"` }
	var secrets []string
	for _, s := range sandboxSecrets {
		p := filepath.Join(home, s)
		if dir == p || strings.HasPrefix(p, dir+"/") {
			return "", fmt.Errorf("DIR (%s) contains %s, which the sandbox keeps out: pick a folder inside it", dir, p)
		}
		secrets = append(secrets, p)
	}
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n")

	// Network: none, except the system services' Unix sockets below and, with --net, outgoing
	// TCP and UDP. Other Unix sockets (ssh-agent, docker, rux's own, other apps') are refused.
	b.WriteString("(deny network*)\n")
	// syslog and asl_input take the build tools' log messages; mDNSResponder answers DNS lookups
	// (the system resolver uses it even for a failed lookup, so it stays without --net).
	b.WriteString("(allow network-outbound (literal \"/private/var/run/syslog\") (literal \"/private/var/run/asl_input\") (literal \"/private/var/run/mDNSResponder\"))\n")
	// Sockets the sandboxed processes make among themselves, inside DIR (TMPDIR is there too).
	fmt.Fprintf(&b, "(allow network-bind network-inbound network-outbound (subpath %s))\n", q(dir))
	if spec.net {
		b.WriteString("(allow network-outbound (remote ip))\n")
	}

	// No asking other programs to do things outside the sandbox: Apple Events
	// (osascript), Launch Services (open), and other system services.
	b.WriteString("(deny appleevent-send)\n(deny mach-lookup)\n")
	// Logging, user and group lookups, notifications, and certificate checks (trustd, ocspd,
	// SecurityServer), which code signing and HTTPS need. The keychain files themselves are
	// denied below.
	b.WriteString("(allow mach-lookup (global-name \"com.apple.system.logger\") (global-name \"com.apple.system.notification_center\") (global-name \"com.apple.system.opendirectoryd.libinfo\") (global-name \"com.apple.system.opendirectoryd.membership\") (global-name \"com.apple.trustd\") (global-name \"com.apple.trustd.agent\") (global-name \"com.apple.SecurityServer\") (global-name \"com.apple.ocspd\") (global-name \"com.apple.diagnosticd\"))\n")
	if spec.net {
		// Network configuration (proxies, DNS settings, reachability), which CFNetwork and git ask for.
		b.WriteString("(allow mach-lookup (global-name \"com.apple.SystemConfiguration.configd\") (global-name \"com.apple.SystemConfiguration.DNSConfiguration\") (global-name \"com.apple.dnssd.service\") (global-name \"com.apple.networkd\") (global-name \"com.apple.nehelper\"))\n")
	}

	b.WriteString("(deny file-write*)\n")
	fmt.Fprintf(&b, "(allow file-write* (subpath %s) (subpath \"/private/var/folders\") (literal \"/dev/null\") (literal \"/dev/tty\") (literal \"/dev/dtracehelper\") (regex #\"^/dev/fd/\"))\n", q(dir))
	fmt.Fprintf(&b, "(deny file-read* (subpath %s))\n", q(home))
	fmt.Fprintf(&b, "(allow file-read* (literal %s) (subpath %s)", q(home), q(dir))
	for _, r := range spec.reads {
		fmt.Fprintf(&b, " (subpath %s)", q(r))
	}
	b.WriteString(")\n")

	// The secrets stay out even when a --read path covers them. Later rules win, so these come
	// after the allows above.
	b.WriteString("(deny file-read* file-write*")
	for _, p := range secrets {
		fmt.Fprintf(&b, " (subpath %s)", q(p))
	}
	if spec.agentSock != "" {
		fmt.Fprintf(&b, " (literal %s)", q(spec.agentSock))
	}
	b.WriteString(")\n")
	if spec.agentSock != "" {
		fmt.Fprintf(&b, "(deny network-outbound (literal %s))\n", q(spec.agentSock))
	}
	// DIR itself stays usable: it's often under ~/.rux (action runs), and contains no secrets.
	fmt.Fprintf(&b, "(allow file-read* file-write* (subpath %s))\n", q(dir))
	// The folders above DIR can be stat'ed but not listed: tools that resolve their working
	// directory (swiftc, xcodebuild) look up each one.
	for p := filepath.Dir(dir); strings.HasPrefix(p, home+"/"); p = filepath.Dir(p) {
		fmt.Fprintf(&b, "(allow file-read-metadata (literal %s))\n", q(p))
	}
	return b.String(), nil
}
