package rux

// rux __ios-sim: the ios-sim built-in action's run (actions_builtin.go), on the host Mac. It
// builds the guest's iOS app for the simulator inside rux sandbox, runs it in a simulator device
// of the thread's own, and calls back to the authority to show that device as a host-sim review
// (review_hostsim.go). docs/rux/actions.md#ios-sim has the whole story.
//
// What's sandboxed: everything that runs the checkout's code at build time (build scripts,
// plugins, macros), like the testflight action. What isn't: the built app, once it runs in the
// Mac's simulator, which is why the action is off until the user enables it, with a warning.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rox"
	"github.com/rex-agents/r-x/internal/sim"
)

// iosSim is one run. Its fields are what tests replace.
type iosSim struct {
	env  func(string) string
	out  io.Writer
	ctx  context.Context
	src  string // the checkout, on the Mac
	name string // the thread's device: rux-THREAD
	// installSimd builds and starts rox-simd on this Mac (rox.InstallSimdLocal).
	installSimd func() (string, error)
	simdWait    time.Duration
}

func runIOSSim(args []string) {
	r := &iosSim{env: os.Getenv, out: os.Stdout, ctx: context.Background(), simdWait: time.Minute,
		installSimd: func() (string, error) { return rox.InstallSimdLocal(Version) }}
	if err := r.run(); err != nil {
		r.result(err.Error())
		os.Exit(1)
	}
}

// result writes the summary the agent gets, and shows it in the output.
func (r *iosSim) result(s string) {
	fmt.Fprintln(r.out, s)
	if p := r.env("RUX_RESULT"); p != "" {
		os.WriteFile(p, []byte(s+"\n"), 0o600)
	}
}

func (r *iosSim) logf(format string, a ...any) { fmt.Fprintf(r.out, format+"\n", a...) }

var safeThreadRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func (r *iosSim) run() error {
	thread := r.env("RUX_THREAD")
	if !safeThreadRE.MatchString(thread) {
		return fmt.Errorf("bad RUX_THREAD %q: rux __ios-sim runs as the ios-sim action", thread)
	}
	r.name = "rux-" + thread
	if b, _ := strconv.ParseBool(r.env("RUX_ARG_STOP")); b {
		return r.stop()
	}
	src := r.env("RUX_ARG_SOURCE")
	if src == "" {
		return errors.New("pass --source . (the checkout to build), or --stop to end the simulator review")
	}
	abs, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	r.src = abs
	if err := r.checkXcode(); err != nil {
		return err
	}
	if err := r.ensureSimd(); err != nil {
		return err
	}
	proj, err := r.project()
	if err != nil {
		return err
	}
	scheme, err := r.scheme(proj)
	if err != nil {
		return err
	}
	app, err := r.build(proj, scheme)
	if err != nil {
		return err
	}
	info, err := r.appInfo(app)
	if err != nil {
		return err
	}
	dev, err := r.device()
	if err != nil {
		return err
	}
	if err := r.bootInstallLaunch(dev, app, info.id); err != nil {
		return err
	}
	v, err := r.callback(map[string]string{"action": "start", "device": dev.UDID, "device_name": dev.Model})
	if err != nil {
		return fmt.Errorf("%s is running in the Mac's simulator, but the review didn't start: %v", info.name, err)
	}
	link := v.URL
	if link == "" {
		link = "no link yet (" + cmpOr(v.URLError, "the review host isn't on the tailnet") + "); the developer can open the review in the app"
	}
	r.result(fmt.Sprintf("%s (%s) is running in the Mac's iOS Simulator on %s (%s), device %s.\n"+
		"Review: %s\nPeople can use it in their browser and leave notes; end your turn, and the notes the developer picks come to you as a message.\n"+
		"After changes, run rux action ios-sim --source . again (same device and review), then rux review again. "+
		"rux action ios-sim --stop ends the review and deletes the device.",
		info.name, info.id, dev.Model, dev.runtime, r.name, link))
	return nil
}

func (r *iosSim) stop() error {
	var out struct {
		Stopped []string `json:"stopped"`
	}
	if err := r.call(map[string]string{"action": "stop"}, &out); err != nil {
		return fmt.Errorf("couldn't stop the simulator review: %v", err)
	}
	r.forgetDevice()
	if len(out.Stopped) == 0 {
		r.result("This thread had no simulator review on the Mac.")
		return nil
	}
	r.result(fmt.Sprintf("Stopped the simulator review and deleted the device %s.", r.name))
	return nil
}

// ---- the host's tools ----

// simctl runs xcrun simctl, returning stdout (and stderr in the error).
func (r *iosSim) simctl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(r.ctx, 5*time.Minute)
	defer cancel()
	c := r.command(ctx, "xcrun", append([]string{"simctl"}, args...)...)
	var o, e bytes.Buffer
	c.Stdout, c.Stderr = &o, &e
	if err := c.Run(); err != nil {
		return o.String(), fmt.Errorf("simctl %s: %v: %s", args[0], err, strings.TrimSpace(lastLine(e.String())))
	}
	return o.String(), nil
}

// command makes a command for a tool, in the run's environment without its callback token: only
// this process calls back to the authority.
func (r *iosSim) command(ctx context.Context, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "RUX_RUN_TOKEN=") {
			c.Env = append(c.Env, kv)
		}
	}
	return c
}

// sandboxed runs a command on the checkout under rux sandbox, with Xcode's caches in the
// checkout, as the testflight action does.
func (r *iosSim) sandboxed(args ...string) (string, error) { return r.sandboxedWith(nil, args...) }

// sandboxedWith runs args in rux sandbox with extra rux sandbox flags (such as --net).
func (r *iosSim) sandboxedWith(flags []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(r.ctx, 25*time.Minute)
	defer cancel()
	c := r.command(ctx, cmpOr(r.env("RUX_BIN"), "rux"), append(append(append([]string{"sandbox", r.src}, flags...), "--"), args...)...)
	c.Dir = r.src
	c.Env = append(c.Env, "CFFIXED_USER_HOME="+filepath.Join(r.src, ".rux-build", "home"))
	var b bytes.Buffer
	c.Stdout, c.Stderr = &b, &b
	err := c.Run()
	return b.String(), err
}

func (r *iosSim) checkXcode() error {
	out, err := r.command(r.ctx, "xcode-select", "-p").Output()
	if _, lerr := exec.LookPath("xcodebuild"); err != nil || lerr != nil {
		return errors.New("Xcode isn't installed on the Mac. Install it from the App Store, open it once to add the iOS simulator, then run sudo xcode-select -s /Applications/Xcode.app")
	}
	if strings.Contains(string(out), "CommandLineTools") {
		return errors.New("the Mac's xcode-select points at the Command Line Tools, which have no iOS simulator. Run: sudo xcode-select -s /Applications/Xcode.app")
	}
	return nil
}

// ensureSimd makes sure this Mac's rox-simd answers, building and starting it the first time.
func (r *iosSim) ensureSimd() error {
	addr := cmpOr(r.env("RUX_SIMD_ADDR"), "127.0.0.1:7790")
	// get asks the helper for its devices, with this account's launch token or without one.
	get := func(withToken bool) int {
		req, _ := http.NewRequestWithContext(r.ctx, http.MethodGet, "http://"+addr+"/devices", nil)
		if withToken {
			tok, err := sim.ReadToken()
			if err != nil {
				return 0
			}
			sim.Authorize(req.Header, tok)
		}
		resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
		if err != nil {
			return 0
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	up := func() bool { return get(true) == 200 }
	// A helper that answers without the token predates launch tokens: rebuild it.
	if up() && get(false) == http.StatusUnauthorized {
		return nil
	}
	r.logf("== starting rox-simd, the simulator helper (it's built with Xcode the first time)")
	report, err := r.installSimd()
	if strings.TrimSpace(report) != "" {
		r.logf("%s", tailLines(strings.TrimSpace(report), 20))
	}
	if err != nil {
		return fmt.Errorf("rox-simd, the simulator helper, isn't running on the Mac and couldn't be installed: %v", err)
	}
	for deadline := time.Now().Add(r.simdWait); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if up() {
			return nil
		}
	}
	return fmt.Errorf("rox-simd was installed but doesn't answer on %s. It runs in the desktop session of the user rux runs as: sign in to the Mac's desktop, then check it with launchctl print gui/$(id -u)/%s and its log in ~/Library/Logs/rox-simd.log", addr, rox.SimdLabel)
}

// ---- the build ----

// project is the .xcodeproj or .xcworkspace to build, relative to the checkout: the argument,
// the project's setting, or the only one near the top of the checkout.
func (r *iosSim) project() (string, error) {
	p := cmpOr(r.env("RUX_ARG_PROJECT"), r.env("RUX_SETTING_PROJECT"))
	if p == "" {
		var found []string
		for _, pat := range []string{"*.xcworkspace", "*/*.xcworkspace", "*.xcodeproj", "*/*.xcodeproj"} {
			ms, _ := filepath.Glob(filepath.Join(r.src, pat))
			for _, m := range ms {
				if !strings.Contains(filepath.Dir(m), ".xcodeproj") && !strings.HasPrefix(filepath.Base(filepath.Dir(m)), ".") {
					rel, _ := filepath.Rel(r.src, m)
					found = append(found, rel)
				}
			}
			if len(found) > 0 {
				break
			}
		}
		switch len(found) {
		case 0:
			return "", errors.New("found no .xcodeproj or .xcworkspace in the checkout: pass --project PATH")
		case 1:
			p = found[0]
		default:
			return "", fmt.Errorf("found more than one project (%s): pass --project PATH, or set this action's project setting", strings.Join(found, ", "))
		}
	}
	clean := filepath.Clean(p)
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("the project must be a path inside the repo: %s", p)
	}
	if !strings.HasSuffix(clean, ".xcodeproj") && !strings.HasSuffix(clean, ".xcworkspace") {
		return "", fmt.Errorf("the project must be a .xcodeproj or .xcworkspace: %s", p)
	}
	if _, err := os.Stat(filepath.Join(r.src, clean)); err != nil {
		return "", fmt.Errorf("%s isn't in the checkout", clean)
	}
	return clean, nil
}

func projFlag(proj string) []string {
	if strings.HasSuffix(proj, ".xcworkspace") {
		return []string{"-workspace", proj}
	}
	return []string{"-project", proj}
}

// scheme is the argument, the setting, or the project's first scheme (read sandboxed).
func (r *iosSim) scheme(proj string) (string, error) {
	if s := cmpOr(r.env("RUX_ARG_SCHEME"), r.env("RUX_SETTING_SCHEME")); s != "" {
		return s, nil
	}
	out, err := r.sandboxed(append([]string{"xcodebuild", "-list", "-json"}, projFlag(proj)...)...)
	if err != nil {
		return "", fmt.Errorf("listing the project's schemes failed (pass --scheme): %s", tailLines(strings.TrimSpace(out), 10))
	}
	var l struct {
		Project, Workspace struct{ Schemes []string }
	}
	if i := strings.Index(out, "{"); i >= 0 {
		json.Unmarshal([]byte(out[i:]), &l)
	}
	schemes := append(l.Project.Schemes, l.Workspace.Schemes...)
	if len(schemes) == 0 {
		return "", errors.New("the project has no shared schemes: pass --scheme NAME")
	}
	return schemes[0], nil
}

// buildLineRE picks the build output worth showing.
var buildLineRE = regexp.MustCompile(`error|\*\* BUILD|^(Compiling|Linking|Ld|SwiftCompile|CompileSwift) `)

// build fetches the Swift packages in rux sandbox with --net (manifests and plugins run then;
// they get the network but no credentials and nothing else in the home folder), then builds the
// scheme for the simulator in rux sandbox, unsigned, and returns the .app.
func (r *iosSim) build(proj, scheme string) (string, error) {
	rb := filepath.Join(r.src, ".rux-build")
	os.MkdirAll(filepath.Join(rb, "home"), 0o755)
	pkgs := []string{"-clonedSourcePackagesDirPath", filepath.Join(rb, "packages"), "-packageCachePath", filepath.Join(rb, "package-cache")}
	r.logf("== fetching packages (sandboxed, with network)")
	// SwiftPM's own manifest sandbox can't nest in rux's, which is the stricter one.
	resolve := append(append([]string{"xcodebuild", "-resolvePackageDependencies"}, projFlag(proj)...), "-scheme", scheme)
	resolve = append(append(resolve, pkgs...), "-IDEPackageSupportDisableManifestSandbox=YES", "-IDEPackageSupportDisablePluginExecutionSandbox=YES")
	if out, err := r.sandboxedWith([]string{"--net"}, resolve...); err != nil {
		r.logf("%s", tailLines(strings.TrimSpace(out), 20))
		return "", errors.New("fetching the Swift packages failed; see the output above")
	}

	r.logf("== building %s for the simulator (sandboxed, unsigned)", scheme)
	derived := filepath.Join(rb, "derived")
	build := append(append([]string{"xcodebuild", "build"}, projFlag(proj)...),
		"-scheme", scheme, "-sdk", "iphonesimulator", "-configuration", "Debug", "-destination", "generic/platform=iOS Simulator",
		"-derivedDataPath", derived)
	build = append(build, pkgs...)
	build = append(build, "-disableAutomaticPackageResolution",
		"-IDEPackageSupportDisableManifestSandbox=YES", "-IDEPackageSupportDisablePluginExecutionSandbox=YES",
		"-skipPackagePluginValidation", "-skipMacroValidation",
		"CODE_SIGNING_ALLOWED=NO", "OTHER_SWIFT_FLAGS=$(inherited) -disable-sandbox")
	out, err := r.sandboxed(build...)
	var shown []string
	for _, l := range strings.Split(out, "\n") {
		if buildLineRE.MatchString(l) && !strings.Contains(l, "SimService") {
			shown = append(shown, strings.ReplaceAll(l, r.src+"/", ""))
		}
	}
	if len(shown) > 0 {
		r.logf("%s", tailLines(strings.Join(shown, "\n"), 60))
	}
	if err != nil {
		if len(shown) == 0 {
			r.logf("%s", tailLines(strings.TrimSpace(out), 30))
		}
		return "", fmt.Errorf("the build of %s failed; see the errors above", scheme)
	}
	apps, _ := filepath.Glob(filepath.Join(derived, "Build", "Products", "Debug-iphonesimulator", "*.app"))
	if len(apps) == 0 {
		return "", fmt.Errorf("the build of %s made no .app (is it an iOS app scheme?)", scheme)
	}
	sort.Strings(apps)
	for _, a := range apps {
		if strings.TrimSuffix(filepath.Base(a), ".app") == scheme {
			return a, nil
		}
	}
	return apps[0], nil
}

type appInfo struct{ id, name string }

// appInfo reads the built app's bundle id and name from its Info.plist.
func (r *iosSim) appInfo(app string) (appInfo, error) {
	out, err := r.command(r.ctx, "plutil", "-convert", "json", "-o", "-", filepath.Join(app, "Info.plist")).Output()
	if err != nil {
		return appInfo{}, fmt.Errorf("couldn't read %s's Info.plist: %v", filepath.Base(app), err)
	}
	var p map[string]any
	if err := json.Unmarshal(out, &p); err != nil {
		return appInfo{}, fmt.Errorf("couldn't read %s's Info.plist: %v", filepath.Base(app), err)
	}
	str := func(k string) string { s, _ := p[k].(string); return s }
	id := str("CFBundleIdentifier")
	if id == "" {
		return appInfo{}, fmt.Errorf("%s's Info.plist has no CFBundleIdentifier", filepath.Base(app))
	}
	return appInfo{id: id, name: cmpOr(str("CFBundleDisplayName"), cmpOr(str("CFBundleName"), strings.TrimSuffix(filepath.Base(app), ".app")))}, nil
}

// ---- the thread's simulator device ----

type simDev struct {
	UDID    string `json:"udid"`
	Model   string `json:"model"` // the device type's name, e.g. iPhone 17 Pro
	runtime string
}

func (r *iosSim) statePath() string {
	return filepath.Join(cmpOr(r.env("RUX_STATE"), os.TempDir()), "devices.json")
}

func (r *iosSim) loadState() map[string]simDev {
	m := map[string]simDev{}
	if b, err := os.ReadFile(r.statePath()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func (r *iosSim) saveState(m map[string]simDev) {
	b, _ := json.MarshalIndent(m, "", "  ")
	os.MkdirAll(filepath.Dir(r.statePath()), 0o700)
	os.WriteFile(r.statePath(), b, 0o600)
}

func (r *iosSim) forgetDevice() {
	m := r.loadState()
	delete(m, r.name)
	r.saveState(m)
}

type simctlDevice struct {
	UDID        string `json:"udid"`
	Name        string `json:"name"`
	State       string `json:"state"`
	IsAvailable bool   `json:"isAvailable"`
	TypeID      string `json:"deviceTypeIdentifier"`
}

type simctlRuntime struct {
	Identifier  string `json:"identifier"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Platform    string `json:"platform"`
	IsAvailable bool   `json:"isAvailable"`
	Types       []struct {
		Identifier    string `json:"identifier"`
		Name          string `json:"name"`
		ProductFamily string `json:"productFamily"`
	} `json:"supportedDeviceTypes"`
}

// device finds the thread's device, rux-THREAD, or makes it: the --device model (default the
// newest iPhone) on the newest iOS runtime. A different --device replaces it.
func (r *iosSim) device() (simDev, error) {
	want := strings.TrimSpace(r.env("RUX_ARG_DEVICE"))
	out, err := r.simctl("list", "devices", "-j")
	if err != nil {
		return simDev{}, err
	}
	var list struct {
		Devices map[string][]simctlDevice `json:"devices"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return simDev{}, fmt.Errorf("reading simctl's devices: %v", err)
	}
	state := r.loadState()
	rec := state[r.name]
	var have *simctlDevice
	var haveRuntime string
	for rt, ds := range list.Devices {
		for i := range ds {
			if d := &ds[i]; d.UDID == rec.UDID || (rec.UDID == "" && d.Name == r.name) {
				have, haveRuntime = d, rt
			}
		}
	}
	rts, err := r.runtimes()
	if err != nil {
		return simDev{}, err
	}
	if have != nil && (want == "" || strings.EqualFold(want, rec.Model)) {
		dev := simDev{UDID: have.UDID, Model: rec.Model, runtime: runtimeName(rts, haveRuntime)}
		if dev.Model == "" { // found by name, made before the state was kept
			dev.Model = typeName(rts, have.TypeID)
		}
		r.logf("== using the simulator %s (%s, %s)", r.name, dev.Model, dev.runtime)
		state[r.name] = dev
		r.saveState(state)
		return dev, nil
	}
	if have != nil {
		r.logf("== replacing the simulator %s (%s) with a %s", r.name, rec.Model, want)
		r.simctl("shutdown", have.UDID)
		if _, err := r.simctl("delete", have.UDID); err != nil {
			return simDev{}, err
		}
	}
	// The newest iOS runtime, and the model on it.
	var rt *simctlRuntime
	for i := range rts {
		if rts[i].IsAvailable && (rts[i].Platform == "iOS" || strings.Contains(rts[i].Identifier, "iOS")) &&
			(rt == nil || versionLess(rt.Version, rts[i].Version)) {
			rt = &rts[i]
		}
	}
	if rt == nil {
		return simDev{}, errors.New("this Xcode has no iOS simulator runtime: open Xcode → Settings → Components and get one (or xcodebuild -downloadPlatform iOS)")
	}
	typeID, model := "", ""
	var iphones []string
	for _, t := range rt.Types {
		if t.ProductFamily == "iPhone" {
			iphones = append(iphones, t.Name)
		}
		switch {
		case want != "" && strings.EqualFold(t.Name, want):
			typeID, model = t.Identifier, t.Name
		case want == "" && t.ProductFamily == "iPhone":
			typeID, model = t.Identifier, t.Name // the last iPhone listed is the newest
		}
	}
	if typeID == "" {
		if want != "" {
			return simDev{}, fmt.Errorf("%s has no simulator model %q; it has %s", rt.Name, want, strings.Join(iphones, ", "))
		}
		return simDev{}, fmt.Errorf("%s has no iPhone simulator models", rt.Name)
	}
	r.logf("== making the simulator %s (%s, %s)", r.name, model, rt.Name)
	udid, err := r.simctl("create", r.name, typeID, rt.Identifier)
	if err != nil {
		return simDev{}, err
	}
	udid = strings.TrimSpace(udid)
	if !udidRe.MatchString(udid) {
		return simDev{}, fmt.Errorf("simctl create printed %q", udid)
	}
	dev := simDev{UDID: udid, Model: model, runtime: rt.Name}
	state[r.name] = dev
	r.saveState(state)
	return dev, nil
}

func (r *iosSim) runtimes() ([]simctlRuntime, error) {
	out, err := r.simctl("list", "runtimes", "-j")
	if err != nil {
		return nil, err
	}
	var l struct {
		Runtimes []simctlRuntime `json:"runtimes"`
	}
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		return nil, fmt.Errorf("reading simctl's runtimes: %v", err)
	}
	return l.Runtimes, nil
}

func runtimeName(rts []simctlRuntime, id string) string {
	for _, rt := range rts {
		if rt.Identifier == id {
			return rt.Name
		}
	}
	return strings.TrimPrefix(id, "com.apple.CoreSimulator.SimRuntime.")
}

func typeName(rts []simctlRuntime, id string) string {
	for _, rt := range rts {
		for _, t := range rt.Types {
			if t.Identifier == id {
				return t.Name
			}
		}
	}
	return strings.TrimPrefix(id, "com.apple.CoreSimulator.SimDeviceType.")
}

// versionLess compares dotted versions numerically: 18.6 < 26.0 < 26.1.
func versionLess(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(as), len(bs)); i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

func (r *iosSim) bootInstallLaunch(dev simDev, app, bundle string) error {
	r.logf("== booting %s", r.name)
	if _, err := r.simctl("boot", dev.UDID); err != nil && !strings.Contains(err.Error(), "current state: Booted") {
		return err
	}
	if _, err := r.simctl("bootstatus", dev.UDID, "-b"); err != nil {
		return err
	}
	r.logf("== installing and launching %s", bundle)
	if _, err := r.simctl("install", dev.UDID, app); err != nil {
		return err
	}
	if _, err := r.simctl("launch", "--terminate-running-process", dev.UDID, bundle); err != nil {
		return err
	}
	return nil
}

// ---- the callback ----

// call posts to the authority's host-sim route for this run, on loopback with its token.
func (r *iosSim) call(body map[string]string, out any) error {
	base, run, tok := r.env("RUX_AUTHORITY"), r.env("RUX_RUN"), r.env("RUX_RUN_TOKEN")
	if base == "" || run == "" || tok == "" {
		return errors.New("no RUX_AUTHORITY, RUX_RUN or RUX_RUN_TOKEN: rux __ios-sim runs as the ios-sim action")
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(r.ctx, "POST", strings.TrimSuffix(base, "/")+"/tools/runs/"+run+"/host-sim", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return json.Unmarshal(data, out)
}

func (r *iosSim) callback(body map[string]string) (reviewView, error) {
	var v reviewView
	err := r.call(body, &v)
	return v, err
}
