package authapi

import (
	"fmt"
	"strings"
)

// UpdatesAvailable is the pack's authorities that have a newer r-x release to install.
func UpdatesAvailable(p Pack) []AuthorityInfo {
	var out []AuthorityInfo
	for _, a := range p.Authorities {
		if u := a.Host.Update; u != nil && u.Available {
			out = append(out, a)
		}
	}
	return out
}

// UpdateNotice is the one line the TUIs show when this authority or a pack member has an
// update, from the statuses the pack already carries (never the network); "" when none has.
func UpdateNotice(p Pack) string {
	bs := UpdatesAvailable(p)
	switch len(bs) {
	case 0:
		return ""
	case 1:
		u := bs[0].Host.Update
		return fmt.Sprintf("r-x %s is out (%s runs %s): %s", u.Latest, bs[0].Name, u.Current, u.Command)
	}
	latest, cmds, parts := bs[0].Host.Update.Latest, map[string]bool{}, make([]string, len(bs))
	for i, a := range bs {
		cmds[a.Host.Update.Command] = true
		parts[i] = a.Name
	}
	if len(cmds) == 1 {
		return fmt.Sprintf("r-x %s is out for %d authorities (%s): run %s on each", latest, len(bs), strings.Join(parts, ", "), bs[0].Host.Update.Command)
	}
	for i, a := range bs {
		parts[i] = a.Name + ": " + a.Host.Update.Command
	}
	return fmt.Sprintf("r-x %s is out for %d authorities (%s)", latest, len(bs), strings.Join(parts, "; "))
}
