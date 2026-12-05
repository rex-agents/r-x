package uispec

import (
	"encoding/json"
	"fmt"
	"regexp"
)

// reviewRef matches a thread's or a review's id as Reviews takes them: the app puts them in API
// paths, so nothing that could step out of one.
var reviewRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// checkReviews checks a Reviews element's ids. Expressions ($state…) pass: they're read later.
func checkReviews(el json.RawMessage) error {
	var e struct {
		Props map[string]any `json:"props"`
	}
	json.Unmarshal(el, &e)
	for _, k := range []string{"thread", "review"} {
		v, ok := e.Props[k].(string)
		if ok && v != "" && !reviewRef.MatchString(v) {
			return fmt.Errorf("Reviews %s %q isn't an id", k, v)
		}
		if !ok && e.Props[k] != nil {
			if _, expr := e.Props[k].(map[string]any); !expr {
				return fmt.Errorf("Reviews %s must be an id", k)
			}
		}
	}
	return nil
}
