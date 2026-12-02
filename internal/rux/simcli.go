package rux

// rux sim: iOS simulators for agents in macOS Xcode guests (runtime macos:xcode), through the
// rox-simd helper's Unix socket (internal/sim, docs/rux/sim.md). It runs in the guest. Refs (@e1)
// and snapshot diffs are kept here, in ~/.rux/sim/, not in the helper.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/sim"
)

const simLong = `Drive the iOS simulators in this macOS Xcode guest (runtime macos:xcode) through rox-simd.
Read the screen as text with snapshot, then act on what it lists by ref:

  rux sim snapshot           the frontmost app's elements, numbered @e1, @e2…, and what
                             changed since the last snapshot
  rux sim tap @e3            tap an element's centre (or: rux sim tap X Y)
  rux sim text "hello"       type into the focused field; rux sim key enter

Refs stay the same while an element stays on screen, and are never reused for something
else, so an old ref fails instead of tapping the wrong thing. Coordinates are screen pixels
of the current orientation, as in screenshots.

Commands:
  devices [--json]                    simulators, their state and screen size
  boot [DEVICE] [--timeout S]         boot and wait until it's usable (default 180 s)
  shutdown [DEVICE]
  install PATH.app                    install an app build
  launch BUNDLE|NAME                  bring an app to the front
  terminate BUNDLE
  openurl URL                         open a URL (a deep link, or a page in Safari)
  apps [--json]                       installed apps, yours first
  screenshot [-o FILE] [--jpeg] [-c CAPTION] [--no-share]
                                      the screen, shared in the thread (like rux share)
  snapshot [-i] [--diff] [--json]     the screen as text (-i: interactive elements only;
                                      --diff: only what changed)
  tap X Y | @REF [--long [S]]         tap, or press and hold (default 1 s)
  swipe X1 Y1 X2 Y2 [--seconds S]     a straight swipe (default 0.3 s)
  swipe up|down|left|right [@REF]     scroll the screen or an element: the finger moves that way
  key NAME | cmd+shift+z              enter escape backspace tab space up down left right home
                                      end pageup pagedown f1-f12, a-z, 0-9; modifiers cmd shift
                                      ctrl alt
  text STRING                         type it (US keyboard; untypable characters type nothing)
  button home|lock|side|siri|volumeup|volumedown
  doctor                              is rox-simd running, and what does this Xcode support

  -d, --device DEVICE   a simulator's name or udid (default: the booted one; also $RUX_SIM_DEVICE)
  -s, --snapshot        after tap, swipe, key, text, button, launch or openurl: snapshot, and print
                        what changed

To let people try the app on the simulator and leave notes, run rux review --sim.`

// simFail is an error that is already worded for the agent.
type simFail struct{ msg string }

func (e simFail) Error() string { return e.msg }

func simErrf(format string, a ...any) error { return simFail{fmt.Sprintf(format, a...)} }

// simExplain turns a helper or connection error into one an agent can act on.
func simExplain(err error, device string) error {
	if err == nil {
		return nil
	}
	var sf simFail
	if errors.As(err, &sf) {
		return err
	}
	if errors.Is(err, sim.ErrNoHelper) {
		return simErrf("%v.\nrux sim needs the rox-simd helper, which runs in macOS guests with Xcode (runtime macos:xcode) as the logged-in user. Run `rux sim doctor` to see what's missing.", err)
	}
	var e *sim.Error
	if !errors.As(err, &e) {
		return simErrf("talking to rox-simd: %v", err)
	}
	boot := "rux sim boot"
	if device != "" {
		boot += " " + shellQuote(device)
	}
	msg := strings.TrimSpace(e.Message)
	switch e.Code {
	case sim.CodeNotFound:
		return simErrf("not found: %s", cmpOr(msg, "no such simulator or app. `rux sim devices` lists simulators, `rux sim apps` their apps."))
	case sim.CodeNotBooted:
		if !strings.Contains(msg, "boot") {
			msg += fmt.Sprintf(" Boot it first: `%s`.", boot)
		}
		return simErrf("the simulator isn't booted: %s", msg)
	case sim.CodeBooting:
		return simErrf("the simulator is still booting (%s). `%s` waits until it's ready.", cmpOr(msg, "not ready yet"), boot)
	case sim.CodeUnsupported:
		return simErrf("this Xcode doesn't support that in rox-simd: %s. `rux sim doctor` shows what works.", cmpOr(msg, "unsupported"))
	case sim.CodeBadRequest:
		return simErrf("rox-simd refused the request: %s", cmpOr(msg, "bad request"))
	case sim.CodeTimeout:
		return simErrf("timed out: %s", cmpOr(msg, "rox-simd didn't finish in time"))
	case sim.CodeInternal:
		return simErrf("rox-simd failed: %s", cmpOr(msg, "internal error"))
	}
	return simErrf("rox-simd: %s (%s)", cmpOr(msg, "error"), e.Code)
}

// hostSimHint explains, when this thread's app runs in the Mac's simulator through the ios-sim
// action, that rux sim can't drive that one from the guest, and where it is. "" when it doesn't.
func hostSimHint() string {
	if _, _, err := uiEndpoint(); err != nil {
		return ""
	}
	var views []reviewView
	if reviewRequest("GET", "", nil, &views) != nil {
		return ""
	}
	for _, v := range views {
		if v.Placement == placementHostSim && !v.Stopped {
			link := cmpOr(v.URL, "the review in the rux app")
			return fmt.Sprintf("This thread's app runs in the Mac's iOS Simulator instead (the ios-sim action, device %s): "+
				"rux sim can't drive it from this guest, but people use it at %s. After changes, run rux action ios-sim --source . again to rebuild and relaunch it.",
				cmpOr(v.DevName, v.Device), link)
		}
	}
	return ""
}

// shellQuote quotes s for a command line when it needs it.
func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t'\"\\$`!*?;&|<>()[]{}#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// simStateDir keeps each device's last snapshot (refs).
func simStateDir() string {
	if d := os.Getenv("RUX_SIM_STATE"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".rux", "sim")
}

func simStatePath(udid string) string {
	return filepath.Join(simStateDir(), strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '.' {
			return '_'
		}
		return r
	}, udid)+".json")
}

func loadSimState(udid string) *sim.State {
	b, err := os.ReadFile(simStatePath(udid))
	if err != nil {
		return nil
	}
	var st sim.State
	if json.Unmarshal(b, &st) != nil {
		return nil
	}
	return &st
}

func saveSimState(st sim.State) error {
	if err := os.MkdirAll(simStateDir(), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(st)
	tmp := simStatePath(st.Device) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, simStatePath(st.Device))
}

func runSim(args []string) {
	if err := simMain(os.Stdout, args); err != nil {
		var u simUsage
		if errors.As(err, &u) {
			usageExit(string(u))
		}
		fmt.Fprintln(os.Stderr, "rux sim:", err)
		os.Exit(1)
	}
}

type simUsage string

func (u simUsage) Error() string { return string(u) }

// simCmd is one rux sim invocation.
type simCmd struct {
	out      io.Writer
	c        *sim.Client
	ctx      context.Context
	device   string // as given
	snapshot bool
	dev      *sim.Device
}

// simMain runs rux sim with args, writing to out.
func simMain(out io.Writer, args []string) error {
	usage := simUsage(usageLine("sim") + "\n\n" + simLong)
	sc := &simCmd{out: out, ctx: context.Background(), device: os.Getenv("RUX_SIM_DEVICE")}
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-d" || a == "--device":
			if i+1 >= len(args) {
				return usage
			}
			i++
			sc.device = args[i]
		case strings.HasPrefix(a, "--device="):
			sc.device = strings.TrimPrefix(a, "--device=")
		case a == "-s" || a == "--snapshot":
			sc.snapshot = true
		case a == "-h" || a == "--help" || a == "help":
			fmt.Fprintln(out, string(usage))
			return nil
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) == 0 {
		return usage
	}
	cmd, rest := rest[0], rest[1:]
	if cmd == "doctor" {
		return sc.doctor()
	}
	c, err := sim.Dial("")
	if err != nil {
		if hint := hostSimHint(); hint != "" && errors.Is(err, sim.ErrNoHelper) {
			return simErrf("%v here. %s", err, hint)
		}
		return simExplain(err, sc.device)
	}
	defer c.Close()
	sc.c = c
	err = sc.run(cmd, rest)
	return simExplain(err, sc.device)
}

// flagValue pulls "--name V" out of args.
func simFlagValue(args []string, names ...string) ([]string, string, bool) {
	for i, a := range args {
		for _, n := range names {
			if a == n && i+1 < len(args) {
				return append(append([]string{}, args[:i]...), args[i+2:]...), args[i+1], true
			}
			if v, ok := strings.CutPrefix(a, n+"="); ok {
				return append(append([]string{}, args[:i]...), args[i+1:]...), v, true
			}
		}
	}
	return args, "", false
}

func simHasFlag(args []string, names ...string) ([]string, bool) {
	for i, a := range args {
		for _, n := range names {
			if a == n {
				return append(append([]string{}, args[:i]...), args[i+1:]...), true
			}
		}
	}
	return args, false
}

func (sc *simCmd) run(cmd string, args []string) error {
	usage := simUsage(usageLine("sim") + "\n\n" + simLong)
	args, asJSON := simHasFlag(args, "--json")
	switch cmd {
	case "devices", "ls", "list":
		devs, err := sc.c.Devices(sc.ctx)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSONOut(sc.out, devs)
		}
		if len(devs) == 0 {
			fmt.Fprintln(sc.out, "no iOS simulators. Make one with xcrun simctl create, or ask for an image that has them.")
			return nil
		}
		for _, d := range devs {
			fmt.Fprintf(sc.out, "%-28s %-10s %-9s %4dx%-4d @%gx  %s\n", d.Name, d.Runtime, d.State, d.Size.W, d.Size.H, d.Scale, d.UDID)
		}
		return nil
	case "boot":
		args, timeout, _ := simFlagValue(args, "--timeout")
		if len(args) > 1 {
			return usage
		}
		if len(args) == 1 {
			sc.device = args[0]
		}
		dev, err := sc.pick(false)
		if err != nil {
			return err
		}
		secs := 180
		if timeout != "" {
			if secs, err = strconv.Atoi(timeout); err != nil || secs <= 0 {
				return simErrf("--timeout needs seconds")
			}
		}
		sc.c.Timeout = time.Duration(secs+15) * time.Second
		if dev.Booted() {
			fmt.Fprintf(sc.out, "%s is booted; checking it's ready…\n", dev.Name)
		} else {
			fmt.Fprintf(sc.out, "booting %s (%s); this usually takes 30 s or so, up to %d s…\n", dev.Name, dev.Runtime, secs)
		}
		if f, ok := sc.out.(*os.File); ok {
			f.Sync()
		}
		var out struct {
			Settled   *bool `json:"settled"`
			ElapsedMS int   `json:"elapsed_ms"`
		}
		stop := simProgress(sc.out, 10*time.Second)
		err = sc.c.Do(sc.ctx, "boot", map[string]any{"udid": dev.UDID, "timeout": secs}, &out)
		stop()
		if err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "%s is ready (%s, %s) after %.1f s\n", dev.Name, dev.Runtime, dev.UDID, float64(out.ElapsedMS)/1000)
		if out.Settled != nil && !*out.Settled {
			fmt.Fprintln(sc.out, "note: its screen hadn't settled yet; the first snapshot may be empty")
		}
		return nil
	case "shutdown":
		if len(args) > 1 {
			return usage
		}
		if len(args) == 1 {
			sc.device = args[0]
		}
		dev, err := sc.pick(false)
		if err != nil {
			return err
		}
		if err := sc.c.Do(sc.ctx, "shutdown", map[string]any{"udid": dev.UDID}, nil); err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "shut down %s\n", dev.Name)
		return nil
	case "install":
		if len(args) != 1 {
			return usage
		}
		p, _ := filepath.Abs(args[0])
		if _, err := os.Stat(p); err != nil {
			return simErrf("%v", err)
		}
		var out struct {
			Bundle string `json:"bundle"`
		}
		if err := sc.on("install", map[string]any{"path": p}, &out); err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "installed %s%s on %s\n", filepath.Base(p), map[bool]string{true: " (" + out.Bundle + ")", false: ""}[out.Bundle != ""], sc.dev.Name)
		return nil
	case "launch":
		if len(args) != 1 {
			return usage
		}
		f := map[string]any{"name": args[0]}
		if strings.Count(args[0], ".") >= 2 && !strings.Contains(args[0], " ") {
			f = map[string]any{"bundle": args[0]}
		}
		var out struct {
			Frontmost *bool  `json:"frontmost"`
			Note      string `json:"note"`
		}
		if err := sc.on("launch", f, &out); err != nil {
			return err
		}
		if out.Frontmost != nil && !*out.Frontmost {
			fmt.Fprintf(sc.out, "launched %s, but it isn't frontmost%s\n", args[0], map[bool]string{true: ": " + out.Note, false: ""}[out.Note != ""])
		} else {
			fmt.Fprintf(sc.out, "launched %s\n", args[0])
		}
		return sc.after()
	case "terminate":
		if len(args) != 1 {
			return usage
		}
		if err := sc.on("terminate", map[string]any{"bundle": args[0]}, nil); err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "terminated %s\n", args[0])
		return nil
	case "openurl", "open":
		if len(args) != 1 {
			return usage
		}
		if err := sc.on("openurl", map[string]any{"url": args[0]}, nil); err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "opened %s\n", args[0])
		return sc.after()
	case "apps":
		var out struct {
			Apps []sim.App `json:"apps"`
		}
		if err := sc.on("apps", nil, &out); err != nil {
			return err
		}
		if asJSON {
			return writeJSONOut(sc.out, out.Apps)
		}
		for _, a := range out.Apps {
			fmt.Fprintf(sc.out, "%-40s %-24s %s\n", a.Bundle, a.Name, a.Type)
		}
		return nil
	case "screenshot", "shot":
		return sc.screenshot(args)
	case "snapshot", "snap":
		args, interactive := simHasFlag(args, "-i", "--interactive")
		args, diffOnly := simHasFlag(args, "--diff")
		if len(args) > 0 {
			return usage
		}
		return sc.snap(interactive, diffOnly, asJSON)
	case "tap":
		return sc.tap(args)
	case "swipe":
		return sc.swipe(args)
	case "key":
		if len(args) != 1 {
			return usage
		}
		f, err := simKey(args[0])
		if err != nil {
			return err
		}
		if err := sc.on("key", f, nil); err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "pressed %s\n", args[0])
		return sc.after()
	case "text", "type":
		if len(args) != 1 {
			return usage
		}
		if err := sc.on("text", map[string]any{"text": args[0]}, nil); err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "typed %d character(s)\n", len([]rune(args[0])))
		return sc.after()
	case "button":
		if len(args) != 1 {
			return usage
		}
		switch args[0] {
		case "home", "lock", "side", "siri", "volumeup", "volumedown":
		default:
			return simErrf("button must be home, lock, side, siri, volumeup or volumedown")
		}
		if err := sc.on("button", map[string]any{"button": args[0]}, nil); err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "pressed the %s button\n", args[0])
		return sc.after()
	}
	return usage
}

func writeJSONOut(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// pick is the device the command means: -d's, or the only booted one. booted requires it to be
// booted (most commands); boot and shutdown take any.
func (sc *simCmd) pick(booted bool) (*sim.Device, error) {
	if sc.dev != nil {
		return sc.dev, nil
	}
	devs, err := sc.c.Devices(sc.ctx)
	if err != nil {
		return nil, err
	}
	names := func(ds []sim.Device) string {
		var s []string
		for _, d := range ds {
			s = append(s, fmt.Sprintf("%q (%s)", d.Name, d.State))
		}
		return strings.Join(s, ", ")
	}
	if len(devs) == 0 {
		return nil, simErrf("there are no iOS simulators in this guest")
	}
	var match []sim.Device
	if sc.device != "" {
		for _, d := range devs {
			if d.UDID == sc.device {
				match = []sim.Device{d}
				break
			}
			if strings.EqualFold(d.Name, sc.device) {
				match = append(match, d)
			}
		}
		if len(match) == 0 {
			return nil, simErrf("no simulator is called %q. There are: %s", sc.device, names(devs))
		}
		if len(match) > 1 {
			// Several with that name: the booted one, else ask for a udid.
			var on []sim.Device
			for _, d := range match {
				if d.Booted() {
					on = append(on, d)
				}
			}
			if len(on) != 1 {
				var ids []string
				for _, d := range match {
					ids = append(ids, d.UDID+" ("+d.Runtime+", "+d.State+")")
				}
				return nil, simErrf("%d simulators are called %q; give a udid with -d: %s", len(match), sc.device, strings.Join(ids, ", "))
			}
			match = on
		}
	} else {
		for _, d := range devs {
			if d.Booted() {
				match = append(match, d)
			}
		}
		switch {
		case len(match) == 0 && booted:
			return nil, simErrf("no simulator is booted. Boot one with `rux sim boot NAME`: %s", names(devs))
		case len(match) == 0:
			return nil, simErrf("which simulator? Give its name: %s", names(devs))
		case len(match) > 1:
			return nil, simErrf("%d simulators are booted; pick one with -d: %s", len(match), names(match))
		}
	}
	d := match[0]
	if booted && !d.Booted() {
		if d.State == "Booting" || d.State == "booting" {
			return nil, &sim.Error{Code: sim.CodeBooting, Message: d.Name + " is booting"}
		}
		return nil, &sim.Error{Code: sim.CodeNotBooted, Message: fmt.Sprintf("%s is %s.", d.Name, strings.ToLower(cmpOr(d.State, "not booted")))}
	}
	sc.device = cmpOr(sc.device, d.Name)
	sc.dev = &d
	return sc.dev, nil
}

// on sends op for the picked (booted) device.
func (sc *simCmd) on(op string, fields map[string]any, out any) error {
	dev, err := sc.pick(true)
	if err != nil {
		return err
	}
	f := map[string]any{"udid": dev.UDID}
	for k, v := range fields {
		f[k] = v
	}
	return sc.c.Do(sc.ctx, op, f, out)
}

// after prints what changed, with -s.
func (sc *simCmd) after() error {
	if !sc.snapshot {
		return nil
	}
	return sc.snap(false, true, false)
}

func (sc *simCmd) snap(interactive, diffOnly, asJSON bool) error {
	dev, err := sc.pick(true)
	if err != nil {
		return err
	}
	snap, err := sc.c.Snapshot(sc.ctx, dev.UDID, interactive)
	if err != nil {
		return err
	}
	st, diff := sim.Assign(loadSimState(dev.UDID), dev.UDID, snap)
	if err := saveSimState(st); err != nil {
		return simErrf("saving the snapshot's refs: %v", err)
	}
	if asJSON {
		return writeJSONOut(sc.out, map[string]any{"device": dev.UDID, "app": st.App, "size": st.Size, "elements": st.Elements,
			"diff": map[string]any{"first": diff.First, "app_changed": diff.AppChanged, "added": refsOf(diff.Added),
				"removed": refsOf(diff.Removed), "changed": changedRefs(diff.Changed)}})
	}
	if diffOnly && !diff.First && !diff.AppChanged {
		fmt.Fprint(sc.out, diff.Text(st.App))
		return nil
	}
	fmt.Fprint(sc.out, st.Text())
	if d := diff.Text(st.App); d != "" && !diff.AppChanged {
		fmt.Fprint(sc.out, "\n"+d)
	} else if diff.AppChanged {
		fmt.Fprintf(sc.out, "\nthe app changed (was %s); refs from before are gone\n", cmpOr(diff.PrevApp.Name, diff.PrevApp.Bundle))
	}
	return nil
}

func refsOf(els []sim.Element) []string {
	out := []string{}
	for _, e := range els {
		out = append(out, e.Ref)
	}
	return out
}

func changedRefs(cs []sim.Change) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.After.Ref)
	}
	return out
}

// target reads "X Y" or "@REF" from args, returning the point, what it was, and the rest.
func (sc *simCmd) target(args []string) (float64, float64, string, []string, error) {
	if len(args) >= 1 && strings.HasPrefix(args[0], "@") {
		e, err := sc.ref(args[0])
		if err != nil {
			return 0, 0, "", nil, err
		}
		x, y := e.Frame.Center()
		return float64(x), float64(y), e.Line(), args[1:], nil
	}
	if len(args) >= 2 {
		x, err1 := strconv.ParseFloat(args[0], 64)
		y, err2 := strconv.ParseFloat(args[1], 64)
		if err1 == nil && err2 == nil {
			return x, y, fmt.Sprintf("%g,%g", x, y), args[2:], nil
		}
	}
	return 0, 0, "", nil, simErrf("give X Y (screen pixels) or a ref like @e3 from rux sim snapshot")
}

// ref is an element of the device's last snapshot.
func (sc *simCmd) ref(ref string) (sim.Element, error) {
	dev, err := sc.pick(true)
	if err != nil {
		return sim.Element{}, err
	}
	st := loadSimState(dev.UDID)
	if st == nil {
		return sim.Element{}, simErrf("there's no snapshot of %s yet: run `rux sim snapshot` first, then use its refs", dev.Name)
	}
	e, ok := st.Ref(ref)
	if !ok {
		return sim.Element{}, simErrf("%s isn't on screen in the last snapshot of %s (refs aren't reused, so an old one stays gone). Run `rux sim snapshot` again", ref, dev.Name)
	}
	if !e.IsEnabled() {
		fmt.Fprintf(sc.out, "note: %s is disabled\n", ref)
	}
	return e, nil
}

func (sc *simCmd) tap(args []string) error {
	x, y, what, rest, err := sc.target(args)
	if err != nil {
		return err
	}
	long := 0.0
	if len(rest) > 0 && rest[0] == "--long" {
		long = 1
		if len(rest) > 1 {
			if long, err = strconv.ParseFloat(rest[1], 64); err != nil || long <= 0 {
				return simErrf("--long takes seconds")
			}
			rest = rest[1:]
		}
		rest = rest[1:]
	}
	if len(rest) > 0 {
		return simErrf("unexpected %q", strings.Join(rest, " "))
	}
	if long > 0 {
		if err := sc.on("swipe", map[string]any{"x1": x, "y1": y, "x2": x, "y2": y, "seconds": long}, nil); err != nil {
			return err
		}
		fmt.Fprintf(sc.out, "pressed %s at %g,%g for %gs\n", what, x, y, long)
	} else {
		if err := sc.on("tap", map[string]any{"x": x, "y": y}, nil); err != nil {
			return err
		}
		if strings.HasPrefix(args[0], "@") {
			fmt.Fprintf(sc.out, "tapped %s, at %g,%g\n", what, x, y)
		} else {
			fmt.Fprintf(sc.out, "tapped %s\n", what)
		}
	}
	return sc.after()
}

func (sc *simCmd) swipe(args []string) error {
	args, secsArg, _ := simFlagValue(args, "--seconds")
	secs := 0.3
	if secsArg != "" {
		var err error
		if secs, err = strconv.ParseFloat(secsArg, 64); err != nil || secs <= 0 || secs > 30 {
			return simErrf("--seconds takes seconds (up to 30)")
		}
	}
	var x1, y1, x2, y2 float64
	what := ""
	switch {
	case len(args) >= 1 && (args[0] == "up" || args[0] == "down" || args[0] == "left" || args[0] == "right"):
		dev, err := sc.pick(true)
		if err != nil {
			return err
		}
		box := sim.Rect{W: float64(dev.Size.W), H: float64(dev.Size.H)}
		what = "the screen"
		if len(args) == 2 {
			e, err := sc.ref(args[1])
			if err != nil {
				return err
			}
			box, what = e.Frame, e.Ref
		} else if len(args) > 2 {
			return simErrf("swipe DIRECTION takes at most one ref")
		}
		if box.W <= 0 || box.H <= 0 {
			return simErrf("don't know the screen size; give X1 Y1 X2 Y2")
		}
		cx, cy := box.X+box.W/2, box.Y+box.H/2
		dx, dy := box.W*0.3, box.H*0.3
		switch args[0] {
		case "up":
			x1, y1, x2, y2 = cx, cy+dy, cx, cy-dy
		case "down":
			x1, y1, x2, y2 = cx, cy-dy, cx, cy+dy
		case "left":
			x1, y1, x2, y2 = cx+dx, cy, cx-dx, cy
		case "right":
			x1, y1, x2, y2 = cx-dx, cy, cx+dx, cy
		}
		what = args[0] + " on " + what
	case len(args) == 4:
		var p [4]float64
		for i, a := range args {
			n, err := strconv.ParseFloat(a, 64)
			if err != nil {
				return simErrf("swipe X1 Y1 X2 Y2 takes numbers")
			}
			p[i] = n
		}
		x1, y1, x2, y2 = p[0], p[1], p[2], p[3]
	default:
		return simErrf("give swipe X1 Y1 X2 Y2, or swipe up|down|left|right [@REF]")
	}
	if err := sc.on("swipe", map[string]any{"x1": round1(x1), "y1": round1(y1), "x2": round1(x2), "y2": round1(y2), "seconds": secs}, nil); err != nil {
		return err
	}
	if what != "" {
		fmt.Fprintf(sc.out, "swiped %s (%.0f,%.0f to %.0f,%.0f)\n", what, x1, y1, x2, y2)
	} else {
		fmt.Fprintf(sc.out, "swiped %.0f,%.0f to %.0f,%.0f\n", x1, y1, x2, y2)
	}
	return sc.after()
}

var simKeyNames = map[string]bool{"enter": true, "escape": true, "backspace": true, "tab": true, "space": true, "up": true,
	"down": true, "left": true, "right": true, "home": true, "end": true, "pageup": true, "pagedown": true}

// simKey reads "enter", "cmd+a" or "f5" as a key request: {name, modifiers}.
func simKey(s string) (map[string]any, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "+")
	key := parts[len(parts)-1]
	mods := []string{}
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "cmd", "command", "meta":
			m = "cmd"
		case "ctrl", "control":
			m = "ctrl"
		case "alt", "option", "opt":
			m = "alt"
		case "shift":
		default:
			return nil, simErrf("unknown modifier %q: use cmd, shift, ctrl or alt", m)
		}
		mods = append(mods, m)
	}
	f := map[string]any{"modifiers": mods}
	switch {
	case key == "return":
		f["name"] = "enter"
	case key == "esc":
		f["name"] = "escape"
	case key == "delete":
		f["name"] = "backspace"
	case simKeyNames[key]:
		f["name"] = key
	case len(key) >= 2 && key[0] == 'f' && func() bool { n, err := strconv.Atoi(key[1:]); return err == nil && n >= 1 && n <= 12 }():
		f["name"] = key
	case len(key) == 1 && (key[0] >= 'a' && key[0] <= 'z' || key[0] >= '0' && key[0] <= '9'):
		f["name"] = key // a single character, as on a US keyboard
	default:
		return nil, simErrf("unknown key %q: use enter, escape, backspace, tab, space, up, down, left, right, home, end, pageup, pagedown, f1-f12, a-z or 0-9 (rux sim text types text)", key)
	}
	return f, nil
}

func (sc *simCmd) screenshot(args []string) error {
	args, out, _ := simFlagValue(args, "-o", "--out")
	args, caption, _ := simFlagValue(args, "-c", "--caption")
	args, jpg := simHasFlag(args, "--jpeg")
	args, noShare := simHasFlag(args, "--no-share")
	if len(args) > 0 {
		return simErrf("unexpected %q", strings.Join(args, " "))
	}
	format := "png"
	if jpg {
		format = "jpeg"
	}
	var resp struct {
		Path string `json:"path"`
	}
	if err := sc.on("screenshot", map[string]any{"format": format}, &resp); err != nil {
		return err
	}
	if resp.Path == "" {
		return simErrf("rox-simd took a screenshot but didn't say where it is")
	}
	path := resp.Path
	if out != "" {
		data, err := os.ReadFile(resp.Path)
		if err != nil {
			return simErrf("reading the screenshot: %v", err)
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return simErrf("%v", err)
		}
		path, _ = filepath.Abs(out)
	}
	fmt.Fprintf(sc.out, "screenshot of %s: %s\n", sc.dev.Name, path)
	if noShare {
		return nil
	}
	if os.Getenv("RUX_ASSET_URL") == "" {
		fmt.Fprintln(sc.out, "(not shared: this isn't a rux thread)")
		return nil
	}
	u, err := shareFile(path, cmpOr(caption, sc.dev.Name))
	if err != nil {
		return simErrf("sharing the screenshot: %v", err)
	}
	fmt.Fprintf(sc.out, "shared (%s)\n", u)
	return nil
}

// simdBin finds the rox-simd binary.
func simdBin() string {
	if p := os.Getenv("ROX_SIMD_BIN"); p != "" {
		return p
	}
	if p, err := exec.LookPath("rox-simd"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{filepath.Join(home, ".rox-simd", "bin", "rox-simd"), "/usr/local/bin/rox-simd", "/opt/homebrew/bin/rox-simd"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// doctor says whether rux sim can work here and what to do when it can't.
func (sc *simCmd) doctor() error {
	w := sc.out
	problems := 0
	bad := func(format string, a ...any) {
		problems++
		fmt.Fprintf(w, "✗ "+format+"\n", a...)
	}
	good := func(format string, a ...any) { fmt.Fprintf(w, "✓ "+format+"\n", a...) }
	if runtime.GOOS != "darwin" && os.Getenv("ROX_SIMD_SOCK") == "" {
		bad("this is %s, not macOS. iOS simulators need a macOS guest with Xcode: start the thread with runtime macos:xcode", runtime.GOOS)
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("xcode-select", "-p").Output(); err != nil {
			bad("no Xcode (xcode-select -p failed). The macos:xcode runtime's image has it; install Xcode or switch the thread's runtime")
		} else {
			dir := strings.TrimSpace(string(out))
			ver, _ := exec.Command("xcodebuild", "-version").Output()
			good("Xcode at %s (%s)", dir, strings.Join(strings.Fields(string(ver)), " "))
			if strings.Contains(dir, "CommandLineTools") {
				bad("xcode-select points at the Command Line Tools, which have no simulators. Run: sudo xcode-select -s /Applications/Xcode.app")
			}
		}
	}
	bin := simdBin()
	if bin != "" {
		ctx, cancel := context.WithTimeout(sc.ctx, 30*time.Second)
		var buf bytes.Buffer
		cmd := exec.CommandContext(ctx, bin, "check")
		cmd.Stdout, cmd.Stderr = &buf, &buf
		err := cmd.Run()
		cancel()
		good("rox-simd at %s", bin)
		fmt.Fprintf(w, "\n$ rox-simd check\n%s\n", strings.TrimRight(buf.String(), "\n"))
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 2 {
			bad("rox-simd check: some features are unsupported with this Xcode (above); those rux sim commands will fail with an unsupported error")
		} else if err != nil {
			bad("rox-simd check failed: %v", err)
		}
		fmt.Fprintln(w)
	}
	c, err := sim.Dial("")
	if err != nil {
		if bin == "" {
			bad("rox-simd isn't installed (not on PATH, nor in ~/.rox-simd/bin). It ships in the macos:xcode guest image; an older image doesn't have it")
		}
		bad("%v. rox-simd serve runs from launchd as the logged-in user; if the guest has no GUI session (autologin), it can't start. Check its LaunchAgent with: launchctl print gui/$(id -u)/io.rox.simd, and restart it with: launchctl kickstart -k gui/$(id -u)/io.rox.simd", err)
	} else {
		defer c.Close()
		c.Timeout = 15 * time.Second
		if bin == "" {
			// No binary to run, but the running helper reports the same over its socket.
			var rep simCheckReport
			if err := c.Do(sc.ctx, "check", nil, &rep); err == nil {
				fmt.Fprintf(w, "\nrox-simd %s, Xcode %s, macOS %s (its check, over the socket)\n", rep.Version, rep.Xcode, rep.MacOS)
				for _, f := range rep.Features {
					fmt.Fprintf(w, "%-14s %s  %s\n", f.Feature, map[bool]string{true: "ok", false: "unsupported"}[f.OK], f.Detail)
					if !f.OK {
						bad("%s is unsupported: %s", f.Feature, f.Detail)
					}
				}
				fmt.Fprintln(w)
			}
		}
		devs, err := c.Devices(sc.ctx)
		if err != nil {
			bad("rox-simd answers but listing devices failed: %v", simExplain(err, ""))
		} else {
			booted := 0
			for _, d := range devs {
				if d.Booted() {
					booted++
				}
			}
			good("rox-simd is running (%s): %d simulator(s), %d booted", sim.SocketPath(), len(devs), booted)
			if len(devs) == 0 {
				bad("there are no iOS simulators: create one with xcrun simctl create")
			} else if booted == 0 {
				fmt.Fprintln(w, "  boot one with: rux sim boot NAME")
			}
		}
	}
	if problems > 0 {
		return simErrf("%d problem(s); see above", problems)
	}
	fmt.Fprintln(w, "rux sim is ready")
	return nil
}

// simProgress prints a dot every interval until stopped, so a long boot shows it's alive.
func simProgress(w io.Writer, every time.Duration) func() {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		start := time.Now()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				fmt.Fprintf(w, "  still booting (%.0f s)…\n", time.Since(start).Seconds())
			}
		}
	}()
	return func() { close(done) }
}

// simCheckReport is rox-simd's check op (and GET /check).
type simCheckReport struct {
	Version      string `json:"version"`
	Xcode        string `json:"xcode"`
	MacOS        string `json:"macos"`
	DeveloperDir string `json:"developer_dir"`
	GUISession   bool   `json:"gui_session"`
	Features     []struct {
		Feature string `json:"feature"`
		OK      bool   `json:"ok"`
		Detail  string `json:"detail"`
	} `json:"features"`
}
