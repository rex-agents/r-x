package rux

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The ios-sim run's tools are faked by this test binary itself: TestMain calls fakeHostTool,
// which acts as xcodebuild, xcrun simctl, plutil, xcode-select or rux (sandbox) when it's run
// under that name from the PATH iosSimRig makes. The fakes log each call to $IOSSIM_FAKE/calls,
// keep the simulator's devices in $IOSSIM_FAKE/devices.json, and fail when a file named for the
// failure is in $IOSSIM_FAKE (no-xcode, build-fails).

var fakeHostTools = []string{"xcodebuild", "xcrun", "plutil", "xcode-select", "rux"}

type fakeCall struct {
	Tool    string   `json:"tool"`
	Args    []string `json:"args"`
	Token   bool     `json:"token"`   // RUX_RUN_TOKEN was in its environment
	CFFixed string   `json:"cffixed"` // CFFIXED_USER_HOME
}

func fakeHostTool() bool {
	name, dir := filepath.Base(os.Args[0]), os.Getenv("IOSSIM_FAKE")
	if dir == "" || !slices.Contains(fakeHostTools, name) {
		return false
	}
	args := os.Args[1:]
	b, _ := json.Marshal(fakeCall{Tool: name, Args: args, Token: os.Getenv("RUX_RUN_TOKEN") != "", CFFixed: os.Getenv("CFFIXED_USER_HOME")})
	f, _ := os.OpenFile(filepath.Join(dir, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	f.Write(append(b, '\n'))
	f.Close()
	has := func(file string) bool { _, err := os.Stat(filepath.Join(dir, file)); return err == nil }
	arg := func(flag string) string {
		for i, a := range args {
			if a == flag && i+1 < len(args) {
				return args[i+1]
			}
		}
		return ""
	}
	code := 0
	switch name {
	case "xcode-select":
		if has("no-xcode") {
			fmt.Fprintln(os.Stderr, "xcode-select: error: unable to get active developer directory")
			code = 2
		} else {
			fmt.Println("/Applications/Xcode.app/Contents/Developer")
		}
	case "rux": // rux sandbox DIR [--net] -- CMD...: run CMD, unsandboxed here
		sep := slices.Index(args, "--")
		if len(args) < 4 || args[0] != "sandbox" || sep < 2 || sep > 3 || sep == 3 && args[2] != "--net" || sep+1 >= len(args) {
			code = 64
			break
		}
		c := exec.Command(args[sep+1], args[sep+2:]...)
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		if err := c.Run(); err != nil {
			code = 1
		}
	case "xcodebuild":
		switch {
		case slices.Contains(args, "-resolvePackageDependencies"):
			fmt.Println("Resolved source packages:")
		case slices.Contains(args, "-list"):
			fmt.Println(`{"project":{"name":"Shop","schemes":["Shop","ShopTests"],"targets":["Shop"]}}`)
		case slices.Contains(args, "build"):
			if has("build-fails") {
				fmt.Println("SwiftCompile normal arm64 Shop/ContentView.swift")
				fmt.Println("Shop/ContentView.swift:3:1: error: cannot find 'Foo' in scope")
				fmt.Println("** BUILD FAILED **")
				code = 65
				break
			}
			app := filepath.Join(arg("-derivedDataPath"), "Build", "Products", "Debug-iphonesimulator", arg("-scheme")+".app")
			os.MkdirAll(app, 0o755)
			os.WriteFile(filepath.Join(app, "Info.plist"), []byte(`{"CFBundleIdentifier":"com.example.shop","CFBundleName":"Shop"}`), 0o644)
			fmt.Println("** BUILD SUCCEEDED **")
		}
	case "plutil": // plutil -convert json -o - FILE: the fake's Info.plist is JSON already
		data, err := os.ReadFile(args[len(args)-1])
		if err != nil {
			code = 1
		}
		os.Stdout.Write(data)
	case "xcrun":
		code = fakeSimctl(dir, args)
	}
	os.Exit(code)
	return true
}

type fakeSimDevice struct {
	UDID   string `json:"udid"`
	Name   string `json:"name"`
	State  string `json:"state"`
	TypeID string `json:"deviceTypeIdentifier"`
}

const fakeRuntimes = `{"runtimes":[
 {"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-18-6","name":"iOS 18.6","version":"18.6","platform":"iOS","isAvailable":true,
  "supportedDeviceTypes":[{"identifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-16","name":"iPhone 16","productFamily":"iPhone"}]},
 {"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-26-1","name":"iOS 26.1","version":"26.1","platform":"iOS","isAvailable":true,
  "supportedDeviceTypes":[{"identifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-16","name":"iPhone 16","productFamily":"iPhone"},
   {"identifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-17-Pro","name":"iPhone 17 Pro","productFamily":"iPhone"},
   {"identifier":"com.apple.CoreSimulator.SimDeviceType.iPad-Air-11-inch-M3","name":"iPad Air 11-inch (M3)","productFamily":"iPad"}]},
 {"identifier":"com.apple.CoreSimulator.SimRuntime.watchOS-26-1","name":"watchOS 26.1","version":"26.1","platform":"watchOS","isAvailable":true,"supportedDeviceTypes":[]}
]}`

func fakeSimctl(dir string, args []string) int {
	if len(args) < 2 || args[0] != "simctl" {
		return 64
	}
	path := filepath.Join(dir, "devices.json")
	devs := map[string][]fakeSimDevice{}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &devs)
	}
	save := func() {
		b, _ := json.Marshal(devs)
		os.WriteFile(path, b, 0o600)
	}
	find := func(udid string) *fakeSimDevice {
		for rt := range devs {
			for i := range devs[rt] {
				if devs[rt][i].UDID == udid {
					return &devs[rt][i]
				}
			}
		}
		return nil
	}
	a := args[1:]
	switch a[0] {
	case "list":
		if a[1] == "runtimes" {
			fmt.Println(fakeRuntimes)
		} else {
			b, _ := json.Marshal(map[string]any{"devices": devs})
			fmt.Println(string(b))
		}
	case "create":
		n := 0
		for _, ds := range devs {
			n += len(ds)
		}
		udid := fmt.Sprintf("FAKE-UDID-%d", n+1)
		for find(udid) != nil {
			n++
			udid = fmt.Sprintf("FAKE-UDID-%d", n+1)
		}
		devs[a[3]] = append(devs[a[3]], fakeSimDevice{UDID: udid, Name: a[1], State: "Shutdown", TypeID: a[2]})
		save()
		fmt.Println(udid)
	case "delete":
		for rt := range devs {
			devs[rt] = slices.DeleteFunc(devs[rt], func(d fakeSimDevice) bool { return d.UDID == a[1] })
		}
		save()
	case "boot":
		d := find(a[1])
		if d == nil {
			fmt.Fprintln(os.Stderr, "Invalid device: "+a[1])
			return 148
		}
		if d.State == "Booted" {
			fmt.Fprintln(os.Stderr, "An error was encountered processing the command (domain=com.apple.CoreSimulator.SimError, code=405):\nUnable to boot device in current state: Booted")
			return 149
		}
		d.State = "Booted"
		save()
	case "shutdown", "bootstatus", "install", "launch":
	}
	return 0
}

// iosSimRig is a Mac with fake Xcode tools, a fake rox-simd, the authority's callback, and a
// checkout with one Xcode project.
type iosSimRig struct {
	t        *testing.T
	fake     string // $IOSSIM_FAKE
	src      string
	simd     *httptest.Server
	callback *httptest.Server
	mu       sync.Mutex
	posts    []map[string]string
	install  func() (string, error)
	simdWait time.Duration
}

func newIOSSimRig(t *testing.T) *iosSimRig {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The run resolves the checkout's symlinks (the sandbox needs the real path), and on macOS the
	// temp dir is under /var, a symlink to /private/var: resolve it here too, so paths compare equal.
	src, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rig := &iosSimRig{t: t, fake: t.TempDir(), src: src, simdWait: time.Second}
	bin := t.TempDir()
	for _, tool := range fakeHostTools {
		if err := os.Symlink(exe, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(filepath.Join(rig.src, "Shop.xcodeproj"), 0o755)
	// The helper wants this account's launch token, as rox-simd does.
	tokenFile := filepath.Join(rig.fake, "simd-token")
	os.WriteFile(tokenFile, []byte(testSimdToken+"\n"), 0o600)
	t.Setenv("ROX_SIMD_TOKEN_FILE", tokenFile)
	rig.simd = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testSimdToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"devices":[]}`)
	}))
	t.Cleanup(rig.simd.Close)
	rig.callback = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tools/runs/run1/host-sim" || r.Header.Get("Authorization") != "Bearer run-secret" {
			http.Error(w, "forbidden", 403)
			return
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		rig.mu.Lock()
		rig.posts = append(rig.posts, body)
		rig.mu.Unlock()
		if body["action"] == "stop" {
			writeJSONResp(w, 200, map[string]any{"stopped": []string{"rv-1"}})
			return
		}
		writeJSONResp(w, 201, reviewView{ID: "rv-1", Placement: placementHostSim, URL: "https://mac.tail1.ts.net:8443/__review/t/rv-1"})
	}))
	t.Cleanup(rig.callback.Close)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("IOSSIM_FAKE", rig.fake)
	for k, v := range map[string]string{
		"RUX_BIN": filepath.Join(bin, "rux"), "RUX_THREAD": "t1", "RUX_RUN": "run1", "RUX_RUN_TOKEN": "run-secret",
		"RUX_AUTHORITY": rig.callback.URL, "RUX_SIMD_ADDR": strings.TrimPrefix(rig.simd.URL, "http://"),
		"RUX_STATE": filepath.Join(rig.fake, "state"), "RUX_RESULT": filepath.Join(rig.fake, "result.txt"),
		"RUX_ARG_SOURCE": rig.src, "RUX_ARG_STOP": "", "RUX_ARG_DEVICE": "", "RUX_ARG_PROJECT": "", "RUX_ARG_SCHEME": "",
		"RUX_SETTING_PROJECT": "", "RUX_SETTING_SCHEME": "",
	} {
		t.Setenv(k, v)
	}
	rig.install = func() (string, error) {
		t.Error("rox-simd was installed though it was running")
		return "", nil
	}
	return rig
}

// run runs __ios-sim as the action would, and returns its output and result.
func (rig *iosSimRig) run() (string, string, error) {
	rig.t.Helper()
	os.Remove(filepath.Join(rig.fake, "calls"))
	var out bytes.Buffer
	r := &iosSim{env: os.Getenv, out: &out, ctx: context.Background(), installSimd: rig.install, simdWait: rig.simdWait}
	err := r.run()
	if err != nil {
		r.result(err.Error())
	}
	res, _ := os.ReadFile(os.Getenv("RUX_RESULT"))
	return out.String(), string(res), err
}

func (rig *iosSimRig) calls(tool string) []fakeCall {
	data, _ := os.ReadFile(filepath.Join(rig.fake, "calls"))
	var out []fakeCall
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var c fakeCall
		if json.Unmarshal([]byte(l), &c) == nil && (tool == "" || c.Tool == tool) {
			out = append(out, c)
		}
	}
	return out
}

func (rig *iosSimRig) simctl(sub string) [][]string {
	var out [][]string
	for _, c := range rig.calls("xcrun") {
		if len(c.Args) > 1 && c.Args[1] == sub {
			out = append(out, c.Args[2:])
		}
	}
	return out
}

func (rig *iosSimRig) touch(name string) { os.WriteFile(filepath.Join(rig.fake, name), nil, 0o600) }

func TestIOSSimBuildsSandboxedAndRuns(t *testing.T) {
	rig := newIOSSimRig(t)
	out, res, err := rig.run()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// The scheme came from xcodebuild -list, read in the sandbox; the packages were fetched in it
	// with --net, and the build ran in it without.
	var sandboxed, build, resolve []string
	for _, c := range rig.calls("rux") {
		if c.Args[0] != "sandbox" || c.Args[1] != rig.src || c.CFFixed != filepath.Join(rig.src, ".rux-build", "home") {
			t.Fatalf("sandbox call: %+v", c)
		}
		cmd := c.Args[slices.Index(c.Args, "--")+1:]
		net := slices.Contains(c.Args[:slices.Index(c.Args, "--")], "--net")
		sandboxed = append(sandboxed, fmt.Sprintf("%s %s net=%v", cmd[0], cmd[1], net))
		switch cmd[1] {
		case "build":
			build = cmd
		case "-resolvePackageDependencies":
			resolve = cmd
		}
	}
	if !slices.Equal(sandboxed, []string{"xcodebuild -list net=false", "xcodebuild -resolvePackageDependencies net=true", "xcodebuild build net=false"}) {
		t.Fatalf("sandboxed: %v", sandboxed)
	}
	for _, want := range [][]string{{"-project", "Shop.xcodeproj"}, {"-scheme", "Shop"}, {"-sdk", "iphonesimulator"}, {"CODE_SIGNING_ALLOWED=NO"},
		{"-IDEPackageSupportDisableManifestSandbox=YES"}, {"OTHER_SWIFT_FLAGS=$(inherited) -disable-sandbox"}, {"-disableAutomaticPackageResolution"}} {
		if !containsSeq(build, want) {
			t.Fatalf("build args lack %v: %v", want, build)
		}
	}
	for _, want := range [][]string{{"-clonedSourcePackagesDirPath", filepath.Join(rig.src, ".rux-build", "packages")},
		{"-packageCachePath", filepath.Join(rig.src, ".rux-build", "package-cache")}, {"-IDEPackageSupportDisableManifestSandbox=YES"}} {
		if !containsSeq(resolve, want) {
			t.Fatalf("resolve args lack %v: %v", want, resolve)
		}
	}
	// Nothing but this process has the run's token, and nothing ran xcodebuild outside the sandbox.
	for _, c := range rig.calls("") {
		if c.Token {
			t.Fatalf("%s got the run's token: %+v", c.Tool, c)
		}
		if c.Tool == "xcodebuild" && c.CFFixed == "" {
			t.Fatalf("xcodebuild ran outside the sandbox: %v", c.Args)
		}
	}
	// The thread's own device: the newest iPhone on the newest iOS.
	if c := rig.simctl("create"); len(c) != 1 || !slices.Equal(c[0], []string{"rux-t1", "com.apple.CoreSimulator.SimDeviceType.iPhone-17-Pro", "com.apple.CoreSimulator.SimRuntime.iOS-26-1"}) {
		t.Fatalf("create: %v", c)
	}
	if c := rig.simctl("install"); len(c) != 1 || c[0][0] != "FAKE-UDID-1" || !strings.HasSuffix(c[0][1], "Debug-iphonesimulator/Shop.app") {
		t.Fatalf("install: %v", c)
	}
	if c := rig.simctl("launch"); len(c) != 1 || !slices.Equal(c[0], []string{"--terminate-running-process", "FAKE-UDID-1", "com.example.shop"}) {
		t.Fatalf("launch: %v", c)
	}
	if len(rig.posts) != 1 || rig.posts[0]["action"] != "start" || rig.posts[0]["device"] != "FAKE-UDID-1" || rig.posts[0]["device_name"] != "iPhone 17 Pro" {
		t.Fatalf("callback: %v", rig.posts)
	}
	for _, want := range []string{"Shop (com.example.shop)", "iPhone 17 Pro (iOS 26.1)", "rux-t1", "https://mac.tail1.ts.net:8443/__review/t/rv-1", "--stop"} {
		if !strings.Contains(res, want) {
			t.Fatalf("result lacks %q:\n%s", want, res)
		}
	}

	// Again: the same device, already booted, and the same review.
	if out, _, err := rig.run(); err != nil {
		t.Fatalf("again: %v\n%s", err, out)
	}
	if c := rig.simctl("create"); len(c) != 0 {
		t.Fatalf("made another device: %v", c)
	}
	if c := rig.simctl("install"); len(c) != 1 || c[0][0] != "FAKE-UDID-1" {
		t.Fatalf("install again: %v", c)
	}
	// Another model replaces it.
	t.Setenv("RUX_ARG_DEVICE", "iphone 16")
	if out, _, err := rig.run(); err != nil {
		t.Fatalf("iPhone 16: %v\n%s", err, out)
	}
	if d, c := rig.simctl("delete"), rig.simctl("create"); len(d) != 1 || d[0][0] != "FAKE-UDID-1" || len(c) != 1 || c[0][1] != "com.apple.CoreSimulator.SimDeviceType.iPhone-16" {
		t.Fatalf("replace: delete %v create %v", d, c)
	}
	// Another thread gets its own.
	t.Setenv("RUX_ARG_DEVICE", "")
	t.Setenv("RUX_THREAD", "t2")
	rig.callback.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, 201, reviewView{ID: "rv-2", URL: "https://x/rv-2"})
	})
	if out, _, err := rig.run(); err != nil {
		t.Fatalf("t2: %v\n%s", err, out)
	}
	if c := rig.simctl("create"); len(c) != 1 || c[0][0] != "rux-t2" {
		t.Fatalf("t2 create: %v", c)
	}
	var st map[string]simDev
	b, _ := os.ReadFile(filepath.Join(rig.fake, "state", "devices.json"))
	json.Unmarshal(b, &st)
	if st["rux-t1"].Model != "iPhone 16" || st["rux-t2"].Model != "iPhone 17 Pro" || st["rux-t1"].UDID == st["rux-t2"].UDID {
		t.Fatalf("state: %+v", st)
	}
}

func containsSeq(list, seq []string) bool {
	for i := 0; i+len(seq) <= len(list); i++ {
		if slices.Equal(list[i:i+len(seq)], seq) {
			return true
		}
	}
	return false
}

func TestIOSSimStop(t *testing.T) {
	rig := newIOSSimRig(t)
	if _, _, err := rig.run(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUX_ARG_STOP", "true")
	t.Setenv("RUX_ARG_SOURCE", "")
	_, res, err := rig.run()
	if err != nil || !strings.Contains(res, "deleted the device rux-t1") || rig.posts[len(rig.posts)-1]["action"] != "stop" {
		t.Fatalf("stop: %v %q %v", err, res, rig.posts)
	}
	if len(rig.calls("xcodebuild")) != 0 {
		t.Fatal("stop built")
	}
}

func TestIOSSimFailures(t *testing.T) {
	t.Run("no xcode", func(t *testing.T) {
		rig := newIOSSimRig(t)
		rig.touch("no-xcode")
		_, res, err := rig.run()
		if err == nil || !strings.Contains(res, "Xcode isn't installed on the Mac") {
			t.Fatalf("%v %q", err, res)
		}
	})
	t.Run("build fails", func(t *testing.T) {
		rig := newIOSSimRig(t)
		rig.touch("build-fails")
		out, res, err := rig.run()
		if err == nil || !strings.Contains(res, "the build of Shop failed") || !strings.Contains(out, "ContentView.swift:3:1: error: cannot find 'Foo'") {
			t.Fatalf("%v %q\n%s", err, res, out)
		}
		if len(rig.simctl("create")) != 0 || len(rig.posts) != 0 {
			t.Fatal("went on after the build failed")
		}
	})
	t.Run("rox-simd won't start", func(t *testing.T) {
		rig := newIOSSimRig(t)
		rig.simd.Close()
		installed := 0
		rig.install = func() (string, error) { installed++; return "rox-simd starts when sam signs in to the desktop", nil }
		out, res, err := rig.run()
		if err == nil || installed != 1 || !strings.Contains(res, "doesn't answer") || !strings.Contains(res, "sign in to the Mac's desktop") || !strings.Contains(out, "signs in to the desktop") {
			t.Fatalf("%v %q\n%s", err, res, out)
		}
	})
	t.Run("rox-simd without launch tokens is rebuilt", func(t *testing.T) {
		rig := newIOSSimRig(t)
		rig.simd.Close()
		older := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"devices":[]}`) // answers with or without the token
		}))
		t.Cleanup(older.Close)
		t.Setenv("RUX_SIMD_ADDR", strings.TrimPrefix(older.URL, "http://"))
		installed := 0
		rig.install = func() (string, error) { installed++; return "", nil }
		rig.run()
		if installed != 1 {
			t.Fatalf("installed %d times, want 1", installed)
		}
	})
	t.Run("rox-simd won't build", func(t *testing.T) {
		rig := newIOSSimRig(t)
		rig.simd.Close()
		rig.install = func() (string, error) { return "", errors.New("there's no desktop session for this user") }
		_, res, err := rig.run()
		if err == nil || !strings.Contains(res, "couldn't be installed: there's no desktop session") {
			t.Fatalf("%v %q", err, res)
		}
	})
	t.Run("two projects", func(t *testing.T) {
		rig := newIOSSimRig(t)
		os.MkdirAll(filepath.Join(rig.src, "Other.xcodeproj"), 0o755)
		_, res, err := rig.run()
		if err == nil || !strings.Contains(res, "more than one project") {
			t.Fatalf("%v %q", err, res)
		}
		t.Setenv("RUX_ARG_PROJECT", "../x.xcodeproj")
		if _, res, _ := rig.run(); !strings.Contains(res, "inside the repo") {
			t.Fatalf("%q", res)
		}
	})
}

// The built-in action shows in the actions list with its warning, and a folder can't take its name.
func TestIOSSimBuiltinListed(t *testing.T) {
	h := newToolHost(t.TempDir())
	os.MkdirAll(filepath.Join(h.dir, iosSimTool), 0o755)
	var got []*toolSpec
	for _, s := range h.load() {
		if s.Name == iosSimTool {
			got = append(got, s)
		}
	}
	if len(got) != 2 {
		t.Fatalf("got %d ios-sim entries", len(got))
	}
	var builtin, folder *toolSpec
	for _, s := range got {
		if s.Builtin {
			builtin = s
		} else {
			folder = s
		}
	}
	if builtin == nil || builtin.Warning == "" || builtin.Approval != "ask" || builtin.Error != "" || folder == nil || folder.Error == "" {
		t.Fatalf("builtin %+v folder %+v", builtin, folder)
	}
	if !h.get(iosSimTool).Builtin {
		t.Fatal("get found the folder")
	}
}

const testSimdToken = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
