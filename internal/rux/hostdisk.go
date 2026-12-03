package rux

import (
	"log"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The host's disk. A full one turns guests' disks read-only and makes the authority's own
// writes fail, so rux watches it (HostInfo.Disk and DiskFree, the volume holding the home
// folder, where the guests' images and the data folder are):
//
//   - warning, under 5 GB or 5% free: a banner in the apps, a push, and the monitor says so;
//   - critical, under 1 GB free: new guests, threads and image builds are refused (HTTP 507)
//     until there's space. Messages to running threads still go through.

const diskCriticalFree = 1 << 30 // as authapi.DiskLevel

// hostDiskSpace is the host volume's size and free space; tests replace it.
var hostDiskSpace = homeDisk

var hostDiskLevel = authapi.DiskLevel

// diskAllowsWork refuses new guests, threads and image builds while the host's disk is
// critically low.
func (s *server) diskAllowsWork() error {
	total, free := hostDiskSpace()
	if hostDiskLevel(total, free) != authapi.DiskCritical {
		return nil
	}
	return &reqError{507, "this authority's disk has " + fmtBytes(int64(free)) + " free, under " + fmtBytes(diskCriticalFree) +
		": new guests and threads are refused until there's more space. Messages to running threads still go through"}
}

// diskWatch checks the host's disk, and tells the user (a log line and a push) when it gets
// low; it returns the level now.
func (s *server) diskWatch(last string) string {
	total, free := hostDiskSpace()
	lvl := hostDiskLevel(total, free)
	if lvl == last {
		return lvl
	}
	switch {
	case lvl == "":
		log.Printf("host disk: %s free of %s again", fmtBytes(int64(free)), fmtBytes(int64(total)))
		return lvl
	case lvl == authapi.DiskWarn && last == authapi.DiskCritical:
		log.Printf("host disk: %s free; new guests are allowed again", fmtBytes(int64(free)))
		return lvl
	}
	title := s.authName() + ": disk low"
	body := fmtBytes(int64(free)) + " free of " + fmtBytes(int64(total)) + ". Guests' disks turn read-only when it fills up; free some space (rox ls, rox down)."
	if lvl == authapi.DiskCritical {
		title = s.authName() + ": disk full"
		body = fmtBytes(int64(free)) + " free: new guests and threads are refused until there's more space. Free some space (rox ls, rox down)."
	}
	log.Printf("host disk: %s", body)
	n := authapi.PushNote{Kind: authapi.PushError, Title: title, Body: pushBody(body),
		Tag: "rux-disk", URL: "#/monitor", Authority: s.authName(), TS: time.Now().UnixMilli()}
	go s.pushDeliver(n)
	return lvl
}

// healthLoop watches the host's disk every 30 seconds, and every 2 minutes checks threads whose
// runner is away and retries writes that failed (watchdog.go).
func (s *server) healthLoop() {
	level := s.diskWatch("")
	s.reconcileGuests(0) // at startup: threads whose guest stopped or vanished while rux was down
	for i := 1; ; i++ {
		time.Sleep(30 * time.Second)
		level = s.diskWatch(level)
		if i%4 == 0 {
			s.retryStorage()
			s.reconcileGuests(watchdogAfter)
		}
	}
}
