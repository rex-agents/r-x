package rux

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/termtext"
)

// callAuthority sends one API request to the local authority and decodes the answer. A failure
// comes back as the authority's own explanation.
// Inside a thread's guest it goes through the runner listener's /settings (theme.go), which
// allows only the settings agents may change.
func callAuthority(method, path string, in, out any) error {
	target, bearer := "", ""
	if base, q, tok, ok := guestSettingsBase(); ok && strings.HasPrefix(path, "/api/") {
		target, bearer = base+strings.TrimPrefix(path, "/api")+q, tok
	} else {
		base, err := ensureAuthority()
		if err != nil {
			return err
		}
		target = strings.TrimRight(base, "/") + path
	}
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		return err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 3 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	// The answer's strings are cleaned of terminal control sequences before anything prints them.
	data = termtext.CleanJSON(data)
	if resp.StatusCode/100 != 2 {
		var e struct{ Error string }
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return fmt.Errorf("%s", e.Error)
		}
		return fmt.Errorf("%s", termtext.Clean(resp.Status+": "+strings.TrimSpace(string(data))))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}
