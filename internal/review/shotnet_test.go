package review

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The screenshot browser's proxy reaches the Renderer's listener and nothing else local.
func TestShotProxyReachesOnlyItsListener(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "the page") }))
	defer page.Close()
	authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "the authority") }))
	defer authority.Close()
	pu, _ := url.Parse(page.URL)
	addr, err := newShotProxy(pu.Host).start()
	if err != nil {
		t.Fatal(err)
	}
	proxyURL, _ := url.Parse("http://" + addr)
	c := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	get := func(u string) (int, string) {
		resp, err := c.Get(u)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get(page.URL + "/x"); code != 200 || body != "the page" {
		t.Fatalf("the page: %d %q", code, body)
	}
	au, _ := url.Parse(authority.URL)
	_, port, _ := net.SplitHostPort(au.Host)
	for _, u := range []string{authority.URL, "http://localhost:" + port, "http://[::1]:" + port, "http://0.0.0.0:" + port, "http://10.0.0.1/", "http://100.100.100.100/", "http://169.254.169.254/latest/meta-data"} {
		if code, body := get(u); code != http.StatusBadGateway || strings.Contains(body, "authority") {
			t.Errorf("%s: %d %q", u, code, body)
		}
	}
	// A tunnel (https, websockets) the same.
	connect := func(target string) string {
		cn, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer cn.Close()
		fmt.Fprintf(cn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
		line, _ := bufio.NewReader(cn).ReadString('\n')
		return strings.TrimSpace(line)
	}
	if line := connect(au.Host); !strings.Contains(line, "502") {
		t.Errorf("CONNECT to the authority: %q", line)
	}
	if line := connect(pu.Host); !strings.Contains(line, "200") {
		t.Errorf("CONNECT to the page: %q", line)
	}
}

func TestPublicIP(t *testing.T) {
	for s, want := range map[string]bool{
		"93.184.216.34": true, "2606:2800:220:1:248:1893:25c8:1946": true, "1.1.1.1": true,
		"127.0.0.1": false, "127.9.9.9": false, "::1": false, "10.1.2.3": false, "172.16.0.1": false,
		"192.168.64.1": false, "100.64.0.1": false, "100.127.255.254": false, "169.254.169.254": false,
		"0.0.0.0": false, "0.1.2.3": false, "::": false, "fd7a:115c:a1e0::1": false, "fe80::1": false,
		"224.0.0.1": false, "255.255.255.255": false, "::ffff:127.0.0.1": false,
	} {
		if got := publicIP(net.ParseIP(s)); got != want {
			t.Errorf("%s: %v, want %v", s, got, want)
		}
	}
}

func TestChromiumProxyArgs(t *testing.T) {
	got := strings.Join(chromiumProxyArgs("127.0.0.1:4242"), " ")
	for _, want := range []string{"--proxy-server=http://127.0.0.1:4242", "--proxy-bypass-list=<-loopback>", "--disable-quic"} {
		if !strings.Contains(got, want) {
			t.Errorf("args %q lack %q", got, want)
		}
	}
}
