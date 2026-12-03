package quorum

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// When nothing has room, the error names every authority and why: its slots used of its max, or
// that it can't run the guest, or that it's too small. A full pack shouldn't look like a mystery.
func TestScheduleErrorsNameEachAuthority(t *testing.T) {
	c := func(name string, used, max int, caps ...string) candidate {
		return candidate{Name: name, Host: HostInfo{CPUs: 8, Mem: 32 << 30, GuestsUsed: used, GuestsMax: max, Caps: caps}}
	}
	cands := []candidate{c("mac", 6, 6, "macos", "container:apple"), c("jarvis", 3, 4, "linux", "container:docker"), c("asus", 2, 2, "container:docker")}
	_, err := schedule(cands, PlaceRequest{Kinds: []string{"container:docker", "container:apple"}, Mem: 8 << 30})
	if !errors.Is(err, ErrNoCapacity) || errorCode(err) != "no_capacity" {
		t.Fatalf("full pack: %v", err)
	}
	for _, want := range []string{"mac has 6 of 6 guest slots used", "jarvis has 3 of 4 guest slots used and the guest needs 2", "asus has 2 of 2 guest slots used"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no capacity error %q doesn't say %q", err, want)
		}
	}

	// An authority that can't run the guest says what it can run.
	_, err = schedule(cands, PlaceRequest{Kinds: []string{"container:docker"}, Mem: 8 << 30})
	if !errors.Is(err, ErrNoCapacity) || !strings.Contains(err.Error(), "mac can run macos, container:apple") {
		t.Errorf("incapable one in a full pack: %v", err)
	}
	_, err = schedule(cands, PlaceRequest{Kinds: []string{"fly"}})
	if !errors.Is(err, ErrIncapable) || !strings.Contains(err.Error(), "jarvis can run linux, container:docker") {
		t.Errorf("nobody runs fly: %v", err)
	}

	// An authority that would run the guest on another machine (it only drives Proxmox) isn't
	// limited by its own slots or size.
	pve := c("asus", 2, 2, "proxmox", "host")
	pve.Host.Mem = 4 << 30
	got, err := schedule([]candidate{cands[0], pve}, PlaceRequest{Kinds: []string{"container:apple", "proxmox"}, Mem: 8 << 30})
	if err != nil || got.Name != "asus" {
		t.Errorf("proxmox-only host with full slots: %v %v, want asus", got.Name, err)
	}
	mixed := c("asus", 2, 2, "proxmox", "container:docker")
	if _, err := schedule([]candidate{mixed}, PlaceRequest{Kinds: []string{"container:docker", "proxmox"}}); !errors.Is(err, ErrNoCapacity) {
		t.Errorf("a host that may run the guest itself still needs a slot: %v", err)
	}
}

// With no authority online the error says so, not that there's no free slot.
func TestScheduleNoneOnline(t *testing.T) {
	_, err := schedule(nil, PlaceRequest{})
	if !errors.Is(err, ErrNoneOnline) || errors.Is(err, ErrNoCapacity) || errorCode(err) != "none_online" || statusFor("none_online") != 503 {
		t.Fatalf("no candidates: %v", err)
	}
	if retryable(err) {
		t.Error("no authority online shouldn't be retried until the place timeout")
	}

	h := newPackHub(nil)
	h.reports["jarvis"] = &entry{seen: time.Now().Add(-40 * time.Second)}
	h.reject("asus", "it couldn't be read: unexpected EOF")
	if got := h.awayText("jarvis", "stale"); got != "jarvis (stale: last report 40s ago)" {
		t.Errorf("jarvis: %q", got)
	}
	if got := h.awayText("asus", "unreachable"); got != "asus (unreachable: no report since this leader took over, its report was refused: it couldn't be read: unexpected EOF)" {
		t.Errorf("asus: %q", got)
	}
}

// The leader leaves out members that aren't online, and says which and why.
func TestPlacementNamesMembersNotOnline(t *testing.T) {
	nodes := createPack(t, "a", "b", "c")
	l := leaderOf(nodes)
	var down *tnode
	for _, x := range nodes {
		if x != l {
			down = x
		}
	}
	waitFor(t, down.name+" online", 10*time.Second, func() bool { return l.n.pack.fresh(down.name) })
	down.stop()
	waitFor(t, down.name+" not online", 10*time.Second, func() bool { return !l.n.pack.fresh(down.name) })
	// No one has reported capabilities, so no one can take a zoned project's thread.
	_, err := l.n.Place(context.Background(), PlaceRequest{Kinds: []string{"linux"}, Zoned: true})
	if !errors.Is(err, ErrIncapable) || !strings.Contains(err.Error(), "not online, so not considered: "+down.name+" (") {
		t.Fatalf("place with %s down: %v", down.name, err)
	}
	// rux quorum status shows each authority's slots and whether placement considers it.
	seen := map[string]AuthoritySlots{}
	for _, a := range l.n.Status().Slots {
		seen[a.Name] = a
	}
	if a := seen[l.name]; len(seen) != 3 || a.Status != "online" || a.Max != 4 || a.Used != 0 {
		t.Errorf("status slots: %+v", seen)
	}
	if seen[down.name].Status == "online" {
		t.Errorf("%s shows online in status: %+v", down.name, seen[down.name])
	}
}
