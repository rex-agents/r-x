package rux

import (
	"os"
	"path/filepath"
	"testing"
)

// A host's used guest slots are the threads that hold a guest. Lost threads, and failed ones
// whose guest rox no longer lists, hold none; they used to keep their slot forever.
func TestGuestsUsedSkipsGoneGuests(t *testing.T) {
	s, th, _ := testServer(t) // t1: idle, rox, guest rv-x-0123456789ab
	add := func(id, status, guest, backend string) {
		t.Helper()
		x, err := openThread(filepath.Join(s.dataDir, "threads", id), &threadMeta{ID: id, Token: id, Status: status, Backend: backend, Guest: guest})
		if err != nil {
			t.Fatal(err)
		}
		s.threads[id] = x
	}
	add("lost", "lost", "rv-lost", "rox")
	add("failed-gone", "failed", "rv-failed-gone", "rox")
	add("failed-live", "failed", "rv-failed-live", "rox")
	add("destroyed", "destroyed", "rv-destroyed", "rox")
	add("local", "idle", "here", "local")
	add("starting", "provisioning", "rv-starting", "rox") // not listed by rox yet
	listed := 0
	s.guestLister = func() []roxGuest {
		listed++
		return []roxGuest{{Name: "rv-x-0123456789ab"}, {Name: "rv-failed-live"}}
	}
	if n := s.guestsUsed(); n != 3 { // t1, failed-live, starting
		t.Errorf("guests used = %d, want 3", n)
	}
	if listed != 1 {
		t.Errorf("rox ls ran %d times, want once", listed)
	}

	// Without a failed thread, rox ls isn't needed.
	delete(s.threads, "failed-gone")
	delete(s.threads, "failed-live")
	listed = 0
	if n := s.guestsUsed(); n != 2 || listed != 0 {
		t.Errorf("guests used = %d (rox ls %d times), want 2 and none", n, listed)
	}
	_ = th
}

// Removing a thread whose guest is already gone finishes the removal instead of failing, so
// it doesn't sit "failed" with a guest name.
func TestDestroyGoneGuestIsDestroyed(t *testing.T) {
	s, th, _ := testServer(t)
	bin := filepath.Join(t.TempDir(), "rox")
	script := "#!/bin/sh\necho 'No managed workspace named rv-x-0123456789ab' >&2\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.roxBin = bin
	s.destroyThread(th)
	waitStatus(t, th, "destroyed")
}

// A guest holds a slot per 4 GiB of its memory, rounded up, and at least one.
func TestGuestSlotsByMemory(t *testing.T) {
	s, th, _ := testServer(t)
	th.mu.Lock()
	th.meta.Memory = "12G"
	th.mu.Unlock()
	x, err := openThread(filepath.Join(s.dataDir, "threads", "t2"), &threadMeta{ID: "t2", Token: "t2", Status: "idle", Backend: "rox", Guest: "rv-2", Memory: "5G"})
	if err != nil {
		t.Fatal(err)
	}
	s.threads["t2"] = x
	if n := s.guestsUsed(); n != 5 { // 3 + 2
		t.Errorf("slots used = %d, want 5", n)
	}
	for mem, want := range map[uint64]int{0: 1, 1 << 30: 1, 4 << 30: 1, 4<<30 + 1: 2, 12 << 30: 3} {
		if got := slotsFor(mem); got != want {
			t.Errorf("slotsFor(%d) = %d, want %d", mem, got, want)
		}
	}
}

// Guests on another machine (Fly, Railway, a Proxmox node) don't use this host's slots, and a
// request that can only go there isn't placed by this host's size.
func TestRemoteGuestsUseNoSlots(t *testing.T) {
	s, _, _ := testServer(t) // t1: a local container, one slot
	for i, rt := range []string{"fly", "railway", "proxmox", "proxmox-vm"} {
		id := "r" + string(rune('0'+i))
		x, err := openThread(filepath.Join(s.dataDir, "threads", id), &threadMeta{ID: id, Token: id, Status: "idle", Backend: "rox", Guest: "rv-" + id, Runtime: rt, Memory: "16G"})
		if err != nil {
			t.Fatal(err)
		}
		s.threads[id] = x
	}
	if n := s.guestsUsed(); n != 1 {
		t.Errorf("slots used = %d, want 1 (remote guests use none)", n)
	}
	if sizedKinds([]string{"proxmox", "proxmox-vm"}, "", false) || sizedKinds([]string{"fly"}, "", false) {
		t.Error("remote-only kinds shouldn't be placed by host size")
	}
	if !sizedKinds([]string{"proxmox", "container:docker"}, "", false) {
		t.Error("a container among the kinds is sized here")
	}
}
