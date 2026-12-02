package rux

import (
	"time"
)

// Built-in actions are declared here rather than in a folder under ~/.rux/actions. They show in
// a project's settings like the others, off until the user turns them on, and they run a hidden
// rux command on the host (the Mac) instead of a script.

// iosSimTool runs a guest's iOS app in the host Mac's iOS Simulator and opens it as a review
// (iossim.go, review_hostsim.go, docs/rux/actions.md#ios-sim).
const iosSimTool = "ios-sim"

const iosSimWarning = "Runs your app in your Mac's iOS Simulator, outside the guest's sandbox, with your user's access. Only enable it for code you trust."

// builtinActions are the built-in actions' specs. They're fixed, so they never have an Error.
func builtinActions() []*toolSpec {
	return []*toolSpec{{
		Name: iosSimTool,
		Description: "Build your iOS app on the Mac and run it in the Mac's iOS Simulator, opened as a review (like rux review --sim) " +
			"that people use and annotate in their browser. Pass --source . (your checkout). The build runs sandboxed (no network, none of the Mac's files); " +
			"the app then runs in a simulator device of this thread's own, which is deleted when the review stops or the thread is archived. " +
			"After it's running, end your turn: notes come to you as a message. --stop ends the review and deletes the device.",
		Args: []toolArg{
			{Name: "source", Type: "file", Description: "the repo checkout to build on the Mac (usually .); only files git keeps are sent"},
			{Name: "project", Description: "the .xcodeproj or .xcworkspace, from the repo root (default: the project's setting, else the only one found)"},
			{Name: "scheme", Description: "the scheme to build (default: the project's setting, else the project's first)"},
			{Name: "device", Description: `the simulator model, e.g. "iPhone 17 Pro" (default: the newest iPhone)`},
			{Name: "stop", Type: "bool", Description: "stop this thread's simulator review and delete its device instead of building"},
		},
		Settings: []toolSetting{
			{Name: "project", Description: "the .xcodeproj or .xcworkspace, relative to the repo root"},
			{Name: "scheme", Description: "the scheme to build"},
		},
		Approval:    "ask",
		Concurrency: 1,
		Timeout:     "30m",
		timeout:     30 * time.Minute,
		MaxUploadMB: 2048,
		Run:         `exec "$RUX_BIN" __ios-sim`,
		Builtin:     true,
		Warning:     iosSimWarning,
	}}
}

// isBuiltinAction reports whether name is a built-in action's.
func isBuiltinAction(name string) bool {
	for _, b := range builtinActions() {
		if b.Name == name {
			return true
		}
	}
	return false
}
