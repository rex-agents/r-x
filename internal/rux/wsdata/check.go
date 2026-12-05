package wsdata

// Checking a workspace's sources and what its specs read from them (web/src/data/validate.ts):
// the composer's repair (wsspec.ParseSetup) drops sources that can't run, and the server
// (next_validate_sources.go) tells an agent what it got wrong.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
)

// Problems reports what's wrong with sources, without changing them: a read that isn't one, an
// input that doesn't exist or loops back, both get and from (or neither), a bad poll or limit.
func (m *Manifest) Problems(sources map[string]Source, where string) []string {
	var probs []string
	names := make([]string, 0, len(sources))
	for n := range sources {
		names = append(names, n)
	}
	sort.Strings(names)
	known := map[string]Source{}
	for _, n := range names {
		s := sources[n]
		switch {
		case !sourceName.MatchString(n):
			probs = append(probs, fmt.Sprintf("%s: source name %q: use a letter then letters, digits or _ (at most 32)", where, n))
			continue
		case (s.Get == "") == (s.From == ""):
			probs = append(probs, fmt.Sprintf("%s: source %s: give exactly one of get and from", where, n))
			continue
		case s.Get != "" && m != nil && !m.hasRead(s.Get):
			probs = append(probs, fmt.Sprintf("%s: source %s reads %q, which isn't a read (%s)", where, n, s.Get, m.readNames()))
			continue
		}
		if s.Poll != 0 && (s.Poll < 1 || s.Poll > 3600) {
			probs = append(probs, fmt.Sprintf("%s: source %s: poll is seconds, 1-3600", where, n))
		}
		if s.Limit != nil && (*s.Limit < 0 || *s.Limit > 1000) {
			probs = append(probs, fmt.Sprintf("%s: source %s: limit is 0-1000", where, n))
		}
		if s.Get != "" && m != nil {
			r := m.Reads[s.Get]
			for p := range r.Params {
				if _, ok := s.Params[p]; !ok {
					probs = append(probs, fmt.Sprintf("%s: source %s: the read %s needs params.%s (%s)", where, n, s.Get, p, r.Params[p]))
				}
			}
		}
		known[n] = s
	}
	ok := map[string]bool{}
	for _, n := range Order(known) {
		ok[n] = true
	}
	for _, n := range names {
		if s, in := known[n]; in && !ok[n] {
			probs = append(probs, fmt.Sprintf("%s: source %s is from %q, which isn't a source of this workspace (or loops back)", where, n, s.From))
		}
	}
	return probs
}

// Repair keeps the sources that can run (a known read, or an input that exists), recording what
// it dropped. Nil when none are left.
func (m *Manifest) Repair(sources map[string]Source, where string, problems *[]string) map[string]Source {
	known := map[string]Source{}
	for n, s := range sources {
		if s.Get != "" && m != nil && !m.hasRead(s.Get) {
			*problems = append(*problems, fmt.Sprintf("%s: source %s reads %q, which isn't a read; removed it", where, n, s.Get))
			continue
		}
		known[n] = s
	}
	out := map[string]Source{}
	ok := map[string]bool{}
	for _, n := range Order(known) {
		ok[n] = true
	}
	names := make([]string, 0, len(known))
	for n := range known {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !ok[n] {
			*problems = append(*problems, fmt.Sprintf("%s: source %s is from %q, which isn't a source of this workspace (or loops back); removed it", where, n, known[n].From))
			continue
		}
		out[n] = known[n]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var (
	sourceName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)
	dataRef    = regexp.MustCompile(`(?:"|\$\{)/(data|sources)/([A-Za-z][A-Za-z0-9_]*)`)
)

func (m *Manifest) hasRead(n string) bool { _, ok := m.Reads[n]; return ok }

func (m *Manifest) readNames() string {
	names := make([]string, 0, len(m.Reads))
	for n := range m.Reads {
		names = append(names, n)
	}
	sort.Strings(names)
	b, _ := json.Marshal(names)
	return "one of " + string(b)
}

// CheckRefs reports what a spec (any JSON value: a panel, a route, a whole workspace) reads
// that isn't there: /data/<name> or /sources/<name> of an undeclared source, and "api" calls
// that aren't writes.
func (m *Manifest) CheckRefs(where string, spec any, sources map[string]Source) []string {
	var probs []string
	b, _ := json.Marshal(spec)
	seen := map[string]bool{}
	for _, g := range dataRef.FindAllStringSubmatch(string(b), -1) {
		if _, ok := sources[g[2]]; ok || seen[g[1]+g[2]] {
			continue
		}
		seen[g[1]+g[2]] = true
		probs = append(probs, fmt.Sprintf("%s: reads /%s/%s, but the workspace has no source %q (add it to \"sources\")", where, g[1], g[2], g[2]))
	}
	var v any
	json.Unmarshal(b, &v)
	for _, c := range apiCalls(v, nil) {
		if m != nil {
			if _, ok := m.Writes[c]; !ok {
				probs = append(probs, fmt.Sprintf("%s: api call %q isn't a write rux allows", where, c))
			}
		}
	}
	sort.Strings(probs)
	return probs
}

func apiCalls(v any, out []string) []string {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out = apiCalls(e, out)
		}
	case map[string]any:
		if x["action"] == "api" {
			p, _ := x["params"].(map[string]any)
			c, _ := p["call"].(string)
			out = append(out, c)
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = apiCalls(x[k], out)
		}
	}
	return out
}
