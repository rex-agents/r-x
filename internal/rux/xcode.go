package rux

import (
	"cmp"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// macOS guests with Xcode (zone kind macos:xcode) run the iOS Simulator. They're Tart macOS VMs
// started from the authority's Xcode template (rox template macos --xcode), which rox up gets
// with --image; caps.go reports the kind when rox's config has one. The runner checks that
// xcrun simctl runs before it starts, so a template without a working Simulator fails clearly.

// xcodeCheckFailed starts the line the guest prints when xcrun simctl doesn't run.
const xcodeCheckFailed = "this guest can't run the iOS Simulator"

// The size a macos:xcode guest gets unless the thread or its project sets one: the Simulator
// wants 8G or more, and Xcode builds want cores. A host too small for these gets what it has.
const (
	xcodeCPUs        = 6
	xcodeMemory      = "12G"
	xcodeSmallMemory = "8G"
)

// xcodeResources fills in the cpus and memory a macos:xcode guest doesn't set.
func xcodeResources(cpus int, memory string, host authapi.HostInfo) (int, string) {
	if cpus == 0 && (host.CPUs == 0 || host.CPUs > xcodeCPUs) {
		cpus = xcodeCPUs
	}
	if memory == "" {
		switch {
		case host.Mem == 0 || host.Mem >= memoryBytes(xcodeMemory)+4<<30:
			memory = xcodeMemory
		case host.Mem > memoryBytes(xcodeSmallMemory)+2<<30:
			memory = xcodeSmallMemory
		} // else the template's own size, which is all a host this small has room for
	}
	return cpus, memory
}

// xcodeImage is the template a thread's macos:xcode guest starts from: the one recorded, else
// the one rox's config has now, which it records.
func (s *server) xcodeImage(t *thread) (string, error) {
	t.mu.Lock()
	image := t.meta.GuestImage
	t.mu.Unlock()
	if image != "" {
		return image, nil
	}
	image, err := xcodeTemplate(s.roxBin)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	t.meta.GuestImage = cmp.Or(t.meta.GuestImage, image)
	image = t.meta.GuestImage
	t.saveMeta()
	t.mu.Unlock()
	return image, nil
}
