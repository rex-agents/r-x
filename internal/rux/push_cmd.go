package rux

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/rex-agents/r-x/internal/rux/authapi"
	"github.com/rex-agents/r-x/internal/rux/transcript"
)

// authorityPush is rux authority push devices|test|revoke.
func authorityPush(args []string) {
	if len(args) == 0 {
		args = []string{"devices"}
	}
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, "rux:", err)
		os.Exit(1)
	}
	switch args[0] {
	case "devices", "ls", "list":
		var ds []authapi.PushDevice
		if err := callAuthority("GET", "/api/push/devices", nil, &ds); err != nil {
			fail(err)
		}
		if len(args) > 1 && args[1] == "--json" {
			b, _ := json.MarshalIndent(ds, "", "  ")
			fmt.Println(string(b))
			return
		}
		if len(ds) == 0 {
			fmt.Println("No device gets notifications. Open rux on your phone (or any browser) and ask your lead to turn on notifications.")
			return
		}
		for _, d := range ds {
			fmt.Println(pushDeviceLine(d))
		}
	case "test":
		var body map[string]string
		if len(args) > 1 {
			id, err := pushDeviceArg(args[1])
			if err != nil {
				fail(err)
			}
			body = map[string]string{"id": id}
		}
		var rs []authapi.PushResult
		if err := callAuthority("POST", "/api/push/test", body, &rs); err != nil {
			fail(err)
		}
		bad := 0
		for _, r := range rs {
			switch {
			case r.Gone:
				bad++
				fmt.Printf("%s %s (%s): gone from its push service, so it was removed\n", lipgloss.NewStyle().Foreground(transcript.Red).Render("✗"), r.Label, r.ID)
			case r.Error != "":
				bad++
				fmt.Printf("%s %s (%s): %s\n", lipgloss.NewStyle().Foreground(transcript.Red).Render("✗"), r.Label, r.ID, r.Error)
			default:
				fmt.Printf("%s %s (%s): sent (%d)\n", transcript.StAccent.Render("◆"), r.Label, r.ID, r.Status)
			}
		}
		if bad > 0 {
			os.Exit(1)
		}
	case "contact":
		authorityPushContact(args[1:])
	case "revoke", "rm":
		if len(args) < 2 {
			helpExit("authority", "push", "revoke")
		}
		id, err := pushDeviceArg(args[1])
		if err != nil {
			fail(err)
		}
		if err := callAuthority("DELETE", "/api/push/devices/"+url.PathEscape(id), nil, nil); err != nil {
			fail(err)
		}
		fmt.Printf("%s %s no longer gets notifications.\n", transcript.StAccent.Render("◆"), id)
	default:
		helpExit("authority", "push")
	}
}

// pushDeviceArg resolves an id, id prefix or label to a device id.
func pushDeviceArg(arg string) (string, error) {
	var ds []authapi.PushDevice
	if err := callAuthority("GET", "/api/push/devices", nil, &ds); err != nil {
		return "", err
	}
	var hits []authapi.PushDevice
	for _, d := range ds {
		if d.ID == arg {
			return d.ID, nil
		}
		if strings.HasPrefix(d.ID, arg) || strings.EqualFold(d.Label, arg) {
			hits = append(hits, d)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0].ID, nil
	case 0:
		return "", fmt.Errorf("no device %q (rux authority push devices lists them)", arg)
	}
	return "", fmt.Errorf("%q matches %d devices; use the id", arg, len(hits))
}

func pushDeviceLine(d authapi.PushDevice) string {
	var on []string
	if d.Prefs.Input {
		on = append(on, "input")
	}
	if d.Prefs.Finished {
		on = append(on, "finished")
	}
	if d.Prefs.Errors {
		on = append(on, "errors")
	}
	if len(on) == 0 {
		on = []string{"nothing"}
	}
	line := fmt.Sprintf("%s  %-22s %-22s %s", d.ID, d.Label, d.Service, strings.Join(on, ","))
	if len(d.Prefs.Projects) > 0 {
		line += " · projects " + strings.Join(d.Prefs.Projects, ",")
	}
	if !d.LastSent.IsZero() {
		line += " · last sent " + time.Since(d.LastSent).Round(time.Minute).String() + " ago"
	}
	if d.LastError != "" {
		line += " · " + lipgloss.NewStyle().Foreground(transcript.Red).Render("last error: "+d.LastError)
	}
	return line
}
