package review

// The screenshot browser's network. The page it renders is the agent's app, so its scripts may
// try to reach anything the authority's machine can: the authority's own web app on loopback,
// other local services, the tailnet, the LAN. Chromium is started with shotProxy as its only
// proxy, loopback included (--proxy-bypass-list=<-loopback>), and shotProxy lets a request
// through only to the Renderer's own listener or to a public address. It resolves names itself
// and connects to the address it checked, so a name can't resolve differently in between.

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"time"
)

// shotProxy is an HTTP proxy (plain requests and CONNECT) that only reaches allow and public
// addresses.
type shotProxy struct {
	allow string // host:port of the Renderer's listener, the one local address the page may use
	dial  func(ctx context.Context, network, addr string) (net.Conn, error)
	rp    *httputil.ReverseProxy
}

func newShotProxy(allow string) *shotProxy {
	p := &shotProxy{allow: allow}
	d := &net.Dialer{Timeout: 10 * time.Second}
	p.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == p.allow {
			return d.DialContext(ctx, network, addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New("no address for " + host)
		}
		for _, ip := range ips {
			if !publicIP(ip.IP) {
				return nil, errors.New("screenshots don't reach " + host)
			}
		}
		var last error
		for _, ip := range ips {
			c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if err == nil {
				return c, nil
			}
			last = err
		}
		return nil, last
	}
	p.rp = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = pr.In.URL // a proxy request's URL is absolute
			pr.Out.Header.Del("Proxy-Authorization")
			pr.Out.Header.Del("Proxy-Connection")
		},
		Transport: &http.Transport{DialContext: p.dial, Proxy: nil, ForceAttemptHTTP2: false,
			MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second, ResponseHeaderTimeout: 30 * time.Second},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "unreachable", http.StatusBadGateway)
		},
	}
	return p
}

func (p *shotProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.connect(w, r)
		return
	}
	if r.URL.Host == "" || (r.URL.Scheme != "http" && r.URL.Scheme != "https") {
		http.Error(w, "not a proxy request", http.StatusBadRequest)
		return
	}
	p.rp.ServeHTTP(w, r)
}

func (p *shotProxy) connect(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	up, err := p.dial(ctx, "tcp", r.Host)
	cancel()
	if err != nil {
		http.Error(w, "unreachable", http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		up.Close()
		http.Error(w, "no tunnel", http.StatusInternalServerError)
		return
	}
	c, buf, err := hj.Hijack()
	if err != nil {
		up.Close()
		return
	}
	if _, err := c.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		c.Close()
		up.Close()
		return
	}
	go func() {
		if n := buf.Reader.Buffered(); n > 0 {
			b, _ := buf.Reader.Peek(n)
			up.Write(b)
		}
		io.Copy(up, c)
		up.Close()
	}()
	go func() {
		io.Copy(c, up)
		c.Close()
	}()
}

// start serves the proxy on a loopback port and returns its address.
func (p *shotProxy) start() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	srv := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second,
		ErrorLog: log.New(io.Discard, "", 0)}
	go srv.Serve(ln)
	return ln.Addr().String(), nil
}

// cgnat is 100.64.0.0/10, where Tailscale addresses are.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// publicIP reports whether ip is a public unicast address: not loopback, private, link-local,
// the tailnet's shared range, multicast or unspecified.
func publicIP(ip net.IP) bool {
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
		if ip4[0] == 0 || cgnat.Contains(ip4) || ip4.Equal(net.IPv4bcast) {
			return false
		}
	}
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified())
}

// chromiumProxyArgs are the flags that send all of the screenshot browser's traffic, loopback's
// too, through the proxy at addr.
func chromiumProxyArgs(addr string) []string {
	return []string{"--proxy-server=http://" + addr, "--proxy-bypass-list=<-loopback>",
		// No other way out: no QUIC or WebRTC UDP (they aren't proxied), no DNS prefetching.
		"--disable-quic", "--dns-prefetch-disable", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp"}
}
