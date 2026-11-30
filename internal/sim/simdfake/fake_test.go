package simdfake

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rex-agents/r-x/internal/sim"
)

// The fake speaks the wire format pinned in the spec's "Wire details" (rox-simd, 2026-11-30).
func TestWireDetails(t *testing.T) {
	dir, _ := os.MkdirTemp("", "sdw")
	defer os.RemoveAll(dir)
	srv, err := Start(New(), filepath.Join(dir, "s"), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	conn, err := net.Dial("unix", srv.Sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rd := bufio.NewReader(conn)
	call := func(req string) map[string]any {
		t.Helper()
		conn.Write([]byte(req + "\n"))
		line, err := rd.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		json.Unmarshal(line, &m)
		return m
	}
	d := call(`{"id":1,"op":"devices"}`)["devices"].([]any)[0].(map[string]any)
	if d["w"] != 1206.0 || d["h"] != 2622.0 || d["scale"] != 3.0 || d["state"] != "Booted" || d["size"] != nil {
		t.Fatalf("device: %v", d)
	}
	if m := call(`{"id":2,"op":"launch","udid":"FAKE-IPHONE-17-PRO","name":"settings"}`); m["frontmost"] != true || m["bundle"] != "com.apple.Preferences" {
		t.Fatalf("launch: %v", m)
	}
	snap := call(`{"id":3,"op":"snapshot","udid":"FAKE-IPHONE-17-PRO"}`)
	els := snap["elements"].([]any)
	first := els[0].(map[string]any)
	if snap["orientation"] != "portrait" || first["depth"] != 0.0 || first["role"] == "group" || first["frame"].(map[string]any)["w"] == nil {
		t.Fatalf("snapshot: %v", snap)
	}
	if m := call(`{"id":4,"op":"key","udid":"FAKE-IPHONE-17-PRO","name":"a","modifiers":["cmd"]}`); m["ok"] != true {
		t.Fatalf("key by character: %v", m)
	}
	if m := call(`{"id":5,"op":"apps","udid":"FAKE-IPHONE-17-PRO"}`); m["apps"].([]any)[0].(map[string]any)["type"] != "system" {
		t.Fatalf("apps: %v", m)
	}
	if m := call(`{"id":6,"op":"screenshot","udid":"FAKE-IPHONE-17-PRO","format":"png"}`); m["path"] == nil {
		t.Fatalf("screenshot: %v", m)
	}
	if m := call(`{"id":7,"op":"boot","udid":"nope"}`); m["ok"] != false || m["error"].(map[string]any)["code"] != "not_found" || m["id"] != 7.0 {
		t.Fatalf("error: %v", m)
	}

	// WebSocket: hello has both sizes; a failing op with an id is a type "error" with the id.
	hs := httptest.NewServer(srv.Fake.Handler())
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/devices/FAKE-IPHONE-17-PRO/stream?max_width=603", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	ws.SetReadLimit(16 << 20)
	_, data, _ := ws.Read(ctx)
	var hello sim.Hello
	json.Unmarshal(data, &hello)
	if hello.Type != "hello" || hello.W != 1206 || hello.FrameW != 603 || hello.FrameH != 1311 {
		t.Fatalf("hello: %s", data)
	}
	ws.Write(ctx, websocket.MessageText, []byte(`{"op":"button","button":"nope","id":"x1"}`))
	for {
		typ, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if typ == websocket.MessageText {
			var m map[string]any
			json.Unmarshal(data, &m)
			if m["type"] != "error" || m["id"] != "x1" || m["code"] != "bad_request" {
				t.Fatalf("ws error: %s", data)
			}
			break
		}
	}
}
