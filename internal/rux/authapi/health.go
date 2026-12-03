package authapi

import (
	"fmt"
	"strings"
)

// DiskNotice is the line the TUIs show while an authority's disk is low (DiskLevel), the
// fullest first; "" when none is.
func DiskNotice(p Pack) string {
	var worst *AuthorityInfo
	for i := range p.Authorities {
		a := &p.Authorities[i]
		if a.Status == "down" || DiskLevel(a.Host.Disk, a.Host.DiskFree) == "" {
			continue
		}
		if worst == nil || a.Host.DiskFree < worst.Host.DiskFree {
			worst = a
		}
	}
	if worst == nil {
		return ""
	}
	free := fmt.Sprintf("%.1f GB", float64(worst.Host.DiskFree)/(1<<30))
	if DiskLevel(worst.Host.Disk, worst.Host.DiskFree) == DiskCritical {
		return fmt.Sprintf("%s's disk is full (%s free): new guests and threads are refused until there's more space", worst.Name, free)
	}
	return fmt.Sprintf("%s's disk is low (%s free): guests' disks turn read-only when it fills up", worst.Name, free)
}

// HealthNotice is the line the TUIs show for a thread with a problem (ThreadSummary.Health),
// or "".
func HealthNotice(t *ThreadSummary) string {
	if t == nil || t.Health == nil {
		return ""
	}
	h, bits := t.Health, []string(nil)
	if h.Storage != "" {
		bits = append(bits, "storage degraded: "+h.Storage)
	}
	if h.Runner != "" {
		bits = append(bits, h.Runner)
	}
	switch {
	case h.Undelivered == 1:
		bits = append(bits, "a message hasn't been delivered")
	case h.Undelivered > 1:
		bits = append(bits, fmt.Sprintf("%d messages haven't been delivered", h.Undelivered))
	}
	if len(bits) == 0 {
		return ""
	}
	return cmpOr(t.Title, t.ID) + ": " + strings.Join(bits, "; ")
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
