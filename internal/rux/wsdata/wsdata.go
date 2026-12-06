// Package wsdata is a /next workspace's live data, as the terminal and the server see it: the
// catalog of reads and writes (guide.json's "data", written from web/src/data/catalog.ts), a
// workspace's sources (each a read of the rux API, or another source reshaped), the reshaping
// itself (where, sort, limit, groupBy, first, count), the $computed formatting functions, and the
// "api" action's request. It mirrors web/src/data/eval.ts; both run testdata/cases.json, so the
// web app and the terminal show the same data the same way.
package wsdata

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Read is an endpoint a source may read: a GET path with {param}s, and the part of the
// response it holds (At, a JSON pointer).
type Read struct {
	Path        string            `json:"path"`
	At          string            `json:"at,omitempty"`
	Params      map[string]string `json:"params,omitempty"`
	Shape       string            `json:"shape"` // list or object
	Poll        float64           `json:"poll"`  // seconds
	MinPoll     float64           `json:"minPoll"`
	Description string            `json:"description"`
	Fields      map[string]string `json:"fields"`
}

// Write is an endpoint the "api" action may call.
type Write struct {
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Params      map[string]string `json:"params,omitempty"`
	Body        map[string]string `json:"body,omitempty"`
	Description string            `json:"description"`
	Confirm     bool              `json:"confirm,omitempty"`
	Refreshes   []string          `json:"refreshes"`
}

// Manifest is guide.json's "data".
type Manifest struct {
	Reads      map[string]Read  `json:"reads"`
	Writes     map[string]Write `json:"writes"`
	Functions  []string         `json:"functions"`
	Transforms []string         `json:"transforms"`
}

// Source is one of a workspace's sources (web/src/shell/setup.ts sourceSchema): Get a read (with
// Params for its path and Poll in seconds), or From another source; then the transforms.
type Source struct {
	Get     string         `json:"get,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
	Poll    float64        `json:"poll,omitempty"`
	From    string         `json:"from,omitempty"`
	Where   map[string]any `json:"where,omitempty"`
	Sort    any            `json:"sort,omitempty"` // "field", "field:desc" or a list of them
	Limit   *int           `json:"limit,omitempty"`
	GroupBy string         `json:"groupBy,omitempty"`
	First   bool           `json:"first,omitempty"`
	Count   bool           `json:"count,omitempty"`
	// History keeps the last n values, one each time the source's read loads: [{at, value}].
	History int `json:"history,omitempty"`
}

// UnmarshalJSON reads a source leniently: a field of the wrong type is left out (the server's
// checks name it), so one odd field can't stop a whole workspace document from loading.
func (s *Source) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*s = Source{}
	s.Get, _ = m["get"].(string)
	s.From, _ = m["from"].(string)
	s.GroupBy, _ = m["groupBy"].(string)
	s.Params, _ = m["params"].(map[string]any)
	s.Where, _ = m["where"].(map[string]any)
	s.Poll, _ = m["poll"].(float64)
	s.First, _ = m["first"].(bool)
	s.Count, _ = m["count"].(bool)
	if h, ok := m["history"].(float64); ok && h > 0 {
		s.History = int(math.Min(h, 500))
	}
	switch m["sort"].(type) {
	case string, []any:
		s.Sort = m["sort"]
	}
	if l, ok := m["limit"].(float64); ok {
		n := int(math.Floor(l))
		s.Limit = &n
	}
	return nil
}

// Get reads json-render state at a path, for {"$state": ...} in params and conditions.
type Get func(path string) any

// Pointer reads a JSON pointer ("/a/0/b") in v.
func Pointer(v any, ptr string) any {
	if ptr == "" {
		return v
	}
	cur := v
	for _, raw := range strings.Split(ptr, "/")[1:] {
		if raw == "" {
			continue
		}
		part := strings.ReplaceAll(strings.ReplaceAll(raw, "~1", "/"), "~0", "~")
		switch x := cur.(type) {
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			cur = x[i]
		case map[string]any:
			cur = x[part]
		default:
			return nil
		}
	}
	return cur
}

// Field reads a row's field: "status", "usage/usd" or "usage.usd"; a number indexes a list ("load/0").
func Field(row any, path string) any {
	cur := row
	for _, part := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '.' }) {
		switch x := cur.(type) {
		case map[string]any:
			cur = x[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			cur = x[i]
		default:
			return nil
		}
	}
	return cur
}

// Dyn is {"$state": path} read from state, else v.
func Dyn(v any, get Get) any {
	if m, ok := v.(map[string]any); ok && len(m) == 1 {
		if p, ok := m["$state"].(string); ok {
			if get == nil {
				return nil
			}
			return get(p)
		}
	}
	return v
}

func unset(v any) bool { return v == nil || v == "" }

// Str is v as the web app's String(v) shows it.
func Str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case int:
		return float64(x), true
	case string:
		if strings.TrimSpace(x) == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

var param = regexp.MustCompile(`\{(\w+)\}`)

// ReadURL is the URL a source reads, or false while a param it needs is unset (it waits).
func (m *Manifest) ReadURL(s Source, get Get) (string, bool) {
	if m == nil {
		return "", false
	}
	r, ok := m.Reads[s.Get]
	if !ok {
		return "", false
	}
	missing := false
	u := param.ReplaceAllStringFunc(r.Path, func(t string) string {
		v := Dyn(s.Params[t[1:len(t)-1]], get)
		switch v.(type) {
		case map[string]any, []any:
			missing = true
			return ""
		}
		if unset(v) {
			missing = true
			return ""
		}
		return url.PathEscape(Str(v))
	})
	return u, !missing
}

// PollSeconds is the seconds between a source's reloads: its own, kept to the read's range.
func (m *Manifest) PollSeconds(s Source) float64 {
	if m == nil {
		return 0
	}
	r, ok := m.Reads[s.Get]
	if !ok {
		return 0
	}
	want := r.Poll
	if s.Poll > 0 {
		want = s.Poll
	}
	return math.Min(math.Max(want, r.MinPoll), 3600)
}

func jsonEq(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// eq is the web app's eq: equal JSON, or a number and its text.
func eq(a, b any) bool {
	if jsonEq(a, b) {
		return true
	}
	switch x := a.(type) {
	case float64:
		if s, ok := b.(string); ok {
			return Str(x) == s
		}
	case string:
		if f, ok := b.(float64); ok {
			return x == Str(f)
		}
	}
	return false
}

func cmp(a, b any) int {
	switch {
	case unset(a) && unset(b):
		return 0
	case unset(a):
		return 1 // unset sorts last
	case unset(b):
		return -1
	}
	if x, ok := a.(float64); ok {
		if y, ok := b.(float64); ok {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
	}
	if x, ok := a.(bool); ok {
		if y, ok := b.(bool); ok {
			switch {
			case x == y:
				return 0
			case !x:
				return -1
			}
			return 1
		}
	}
	return strings.Compare(Str(a), Str(b))
}

var ops = []string{"eq", "ne", "gt", "gte", "lt", "lte", "in", "contains", "exists"}

// anyText is a row's strings and numbers, for a "*" search.
func anyText(row any) string {
	m, ok := row.(map[string]any)
	if !ok {
		return Str(row)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		switch m[k].(type) {
		case string, float64:
			parts = append(parts, Str(m[k]))
		}
	}
	return strings.Join(parts, "\n")
}

// passes reports whether a row's field value meets a condition. f is the field ("*": any).
func passes(row any, f string, cond any, get Get) bool {
	var v any
	if f != "*" {
		v = Field(row, f)
	}
	c := Dyn(cond, get)
	if unset(c) {
		return true
	}
	if l, ok := c.([]any); ok {
		if len(l) == 0 {
			return true
		}
		for _, x := range l {
			if eq(v, x) {
				return true
			}
		}
		return false
	}
	if m, ok := c.(map[string]any); ok {
		has := false
		for _, op := range ops {
			if _, ok := m[op]; ok {
				has = true
			}
		}
		if has {
			for _, op := range ops {
				raw, ok := m[op]
				if !ok {
					continue
				}
				want := Dyn(raw, get)
				if unset(want) && op != "exists" {
					continue
				}
				switch op {
				case "eq":
					if !eq(v, want) {
						return false
					}
				case "ne":
					if eq(v, want) {
						return false
					}
				case "gt":
					if unset(v) || cmp(v, want) <= 0 {
						return false
					}
				case "gte":
					if unset(v) || cmp(v, want) < 0 {
						return false
					}
				case "lt":
					if unset(v) || cmp(v, want) >= 0 {
						return false
					}
				case "lte":
					if unset(v) || cmp(v, want) > 0 {
						return false
					}
				case "in":
					if l, ok := want.([]any); ok && len(l) > 0 {
						found := false
						for _, x := range l {
							if eq(v, x) {
								found = true
							}
						}
						if !found {
							return false
						}
					}
				case "contains":
					var hay string
					switch {
					case f == "*":
						hay = anyText(row)
					case v == nil:
					default:
						if l, ok := v.([]any); ok {
							parts := make([]string, len(l))
							for i, x := range l {
								parts[i] = Str(x)
							}
							hay = strings.Join(parts, "\n")
						} else {
							hay = Str(v)
						}
					}
					if !strings.Contains(strings.ToLower(hay), strings.ToLower(Str(want))) {
						return false
					}
				case "exists":
					if (want != false) == unset(v) {
						return false
					}
				}
			}
			return true
		}
	}
	return eq(v, c)
}

func sorts(s any) []string {
	switch x := s.(type) {
	case string:
		if x != "" {
			return []string{x}
		}
	case []any:
		var out []string
		for _, e := range x {
			if t, ok := e.(string); ok && t != "" {
				out = append(out, t)
			}
		}
		return out
	case []string:
		return x
	}
	return nil
}

// Apply reshapes a source's input: where, sort, limit, groupBy, then first or count. Anything
// but a list passes through.
func Apply(input any, s Source, get Get) any {
	rows, ok := input.([]any)
	if !ok {
		return input
	}
	if len(s.Where) > 0 {
		keys := make([]string, 0, len(s.Where))
		for k := range s.Where {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var kept []any
		for _, r := range rows {
			all := true
			for _, k := range keys {
				if !passes(r, k, s.Where[k], get) {
					all = false
					break
				}
			}
			if all {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	if by := sorts(s.Sort); len(by) > 0 {
		type key struct {
			f    string
			desc bool
		}
		ks := make([]key, len(by))
		for i, b := range by {
			f, dir, _ := strings.Cut(b, ":")
			ks[i] = key{f, dir == "desc"}
		}
		rows = append([]any{}, rows...)
		sort.SliceStable(rows, func(i, j int) bool {
			for _, k := range ks {
				x, y := Field(rows[i], k.f), Field(rows[j], k.f)
				d := cmp(x, y)
				if d != 0 && !unset(x) && !unset(y) && k.desc {
					d = -d
				}
				if d != 0 {
					return d < 0
				}
			}
			return false
		})
	}
	if s.Limit != nil && *s.Limit >= 0 && *s.Limit < len(rows) {
		rows = rows[:*s.Limit]
	}
	if rows == nil {
		rows = []any{}
	}
	out := rows
	if s.GroupBy != "" {
		var groups []any
		at := map[string]int{}
		for _, r := range rows {
			k := Str(Field(r, s.GroupBy))
			i, ok := at[k]
			if !ok {
				i = len(groups)
				at[k] = i
				groups = append(groups, map[string]any{"key": k, "count": 0.0, "items": []any{}})
			}
			g := groups[i].(map[string]any)
			g["count"] = g["count"].(float64) + 1
			g["items"] = append(g["items"].([]any), r)
		}
		if groups == nil {
			groups = []any{}
		}
		out = groups
	}
	if s.First {
		if len(out) == 0 {
			return nil
		}
		return out[0]
	}
	if s.Count {
		return float64(len(out))
	}
	return out
}

// Order is the order to compute sources in (a from-source after its input); sources with an
// unknown input, or in a cycle, are left out.
func Order(defs map[string]Source) []string {
	var out []string
	done, bad, path := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var visit func(n string) bool
	visit = func(n string) bool {
		if done[n] {
			return true
		}
		if bad[n] || path[n] {
			return false
		}
		d, ok := defs[n]
		if !ok {
			return false
		}
		path[n] = true
		ok = d.Get != "" || (d.From != "" && visit(d.From))
		delete(path, n)
		if ok {
			done[n] = true
			out = append(out, n)
		} else {
			bad[n] = true
		}
		return ok
	}
	names := make([]string, 0, len(defs))
	for n := range defs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		visit(n)
	}
	return out
}

// Request is the HTTP request an "api" action makes.
type Request struct {
	Method string
	URL    string
	Body   map[string]any
	Write  Write
}

// WriteRequest is the request for an "api" action's params: {"call": name, path params and body
// fields beside it, or in "params" and "body"}.
func (m *Manifest) WriteRequest(p map[string]any) (Request, error) {
	call, _ := p["call"].(string)
	w, ok := Write{}, false
	if m != nil {
		w, ok = m.Writes[call]
	}
	if !ok {
		if call == "" {
			call = "(no call)"
		}
		return Request{}, fmt.Errorf("%s isn't a write rux allows", call)
	}
	pick := func(group, k string) any {
		if g, ok := p[group].(map[string]any); ok {
			if v, ok := g[k]; ok && v != nil {
				return v
			}
		}
		return p[k]
	}
	missing := ""
	u := param.ReplaceAllStringFunc(w.Path, func(t string) string {
		name := t[1 : len(t)-1]
		v := pick("params", name)
		switch v.(type) {
		case map[string]any, []any:
			v = nil
		}
		if unset(v) {
			if missing == "" {
				missing = name
			}
			return ""
		}
		return url.PathEscape(Str(v))
	})
	if missing != "" {
		return Request{}, fmt.Errorf("%s needs %s", call, missing)
	}
	r := Request{Method: w.Method, URL: u, Write: w}
	if len(w.Body) > 0 {
		r.Body = map[string]any{}
		for k := range w.Body {
			if v := pick("body", k); v != nil {
				r.Body[k] = v
			}
		}
	}
	return r, nil
}

// ---- $computed ----

// Func is a $computed function: resolved args in, a value out.
type Func func(args map[string]any) any

func group3(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	var b strings.Builder
	pre := len(digits) % 3
	b.WriteString(digits[:pre])
	for i := pre; i < len(digits); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// fixed is the web app's Math.abs(n).toFixed(d), with a tie rounding up as there.
func fixed(n float64, d int) string {
	if d == 0 {
		return strconv.FormatFloat(math.Floor(math.Abs(n)+0.5), 'f', 0, 64)
	}
	return strconv.FormatFloat(math.Abs(n), 'f', d, 64)
}

func withSign(n float64, s string) string {
	if n < 0 && strings.Trim(s, "0.,") != "" {
		return "-" + s
	}
	return s
}

func parseTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case float64:
		if x <= 0 {
			return time.Time{}, false
		}
		return time.UnixMilli(int64(x)), true
	case string:
		for _, f := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
			if t, err := time.Parse(f, x); err == nil {
				return t, t.Unix() > 0
			}
		}
	}
	return time.Time{}, false
}

// Ago is "5m ago" for a time, against now.
func Ago(v any, now time.Time) string {
	t, ok := parseTime(v)
	if !ok {
		return ""
	}
	s := math.Max(0, now.Sub(t).Seconds())
	switch {
	case s < 60:
		return "just now"
	case s < 3600:
		return fmt.Sprintf("%dm ago", int(s/60))
	case s < 86400:
		return fmt.Sprintf("%dh ago", int(s/3600))
	}
	return fmt.Sprintf("%dd ago", int(s/86400))
}

// Tone is a status's tone (accent, success, warning, danger, info, muted).
func Tone(status, connected any) string {
	switch Str(status) {
	case "running", "working":
		return "accent"
	case "idle":
		if connected == false {
			return "muted"
		}
		return "success"
	case "waiting":
		return "warning"
	case "done", "ok", "online":
		return "success"
	case "waking", "starting", "provisioning":
		return "info"
	case "failed", "lost", "down", "error":
		return "danger"
	}
	return "muted"
}

// Functions are the $computed functions by name (web/src/data/eval.ts makeFunctions).
func Functions(now func() time.Time) map[string]Func {
	return map[string]Func{
		"ago": func(a map[string]any) any { return Ago(a["value"], now()) },
		"money": func(a map[string]any) any {
			n, ok := num(a["value"])
			switch {
			case !ok:
				return ""
			case n == 0:
				return "$0"
			case math.Abs(n) >= 100:
				return withSign(n, "$"+group3(fixed(n, 0)))
			}
			return withSign(n, "$"+fixed(n, 2))
		},
		"number": func(a map[string]any) any {
			n, ok := num(a["value"])
			if !ok {
				return ""
			}
			d, _ := num(a["digits"])
			digits := int(math.Min(math.Max(math.Trunc(d), 0), 6))
			s := fixed(n, digits)
			i, f, _ := strings.Cut(s, ".")
			out := group3(i)
			if f != "" {
				out += "." + f
			}
			return withSign(n, out)
		},
		"bytes": func(a map[string]any) any {
			n, ok := num(a["value"])
			if !ok {
				return ""
			}
			if n <= 0 {
				return "0 B"
			}
			u := []string{"B", "KB", "MB", "GB", "TB"}
			i := int(math.Max(0, math.Min(float64(len(u)-1), math.Floor(math.Log(n)/math.Log(1024)))))
			p := 0
			if i >= 3 {
				p = 1
			}
			return fixed(n/math.Pow(1024, float64(i)), p) + " " + u[i]
		},
		"percent": func(a map[string]any) any {
			n, ok := num(a["value"])
			if !ok {
				return ""
			}
			p := n
			if of, ok := num(a["of"]); ok {
				p = 0
				if of != 0 {
					p = n / of * 100
				}
			}
			return fmt.Sprintf("%d%%", int(math.Floor(p+0.5)))
		},
		"count": func(a map[string]any) any {
			if l, ok := a["value"].([]any); ok {
				return float64(len(l))
			}
			return 0.0
		},
		"tone": func(a map[string]any) any { return Tone(a["value"], a["connected"]) },
		"statusLabel": func(a map[string]any) any {
			switch s := Str(a["value"]); s {
			case "idle":
				if a["connected"] == false {
					return "idle"
				}
				return "waiting for you"
			case "running":
				return "working"
			default:
				return s
			}
		},
		"join": func(a map[string]any) any {
			l, ok := a["value"].([]any)
			if !ok {
				return Str(a["value"])
			}
			sep, ok := a["sep"].(string)
			if !ok {
				sep = ", "
			}
			parts := make([]string, len(l))
			for i, x := range l {
				parts[i] = Str(x)
			}
			return strings.Join(parts, sep)
		},
		"upper":    func(a map[string]any) any { return strings.ToUpper(Str(a["value"])) },
		"monogram": func(a map[string]any) any { return Monogram(Str(a["value"])) },
		"last": func(a map[string]any) any {
			l, _ := a["value"].([]any)
			if len(l) == 0 {
				return nil
			}
			if f, ok := a["field"].(string); ok {
				return Field(l[len(l)-1], f)
			}
			return l[len(l)-1]
		},
		"pluck": func(a map[string]any) any {
			l, _ := a["value"].([]any)
			f, ok := a["field"].(string)
			out := []any{}
			if !ok {
				return out
			}
			for _, r := range l {
				out = append(out, Field(r, f))
			}
			return out
		},
		"sum": func(a map[string]any) any {
			l, _ := a["value"].([]any)
			f, byField := a["field"].(string)
			t := 0.0
			for _, r := range l {
				v := r
				if byField {
					v = Field(r, f)
				}
				if n, ok := num(v); ok {
					t += n
				}
			}
			return t
		},
	}
}

var monoWords = regexp.MustCompile(`[^a-z0-9]+`)
var monoTLD = regexp.MustCompile(`\.[a-z]{2,6}$`)

// Monogram is a name's two letters for a glyph tile, as web/src/ds/signalsModel.ts monogram:
// "r-x" → "rx", "rox-macos" → "rm", "Home" → "ho", "chrisdmacrae.com" → "cm".
func Monogram(name string) string {
	raw := strings.ToLower(strings.TrimSpace(name))
	var words []string
	for _, w := range monoWords.Split(raw, -1) {
		if w != "" {
			words = append(words, w)
		}
	}
	domain := monoTLD.MatchString(raw) && len(words) > 1
	if domain {
		words = words[:len(words)-1]
	}
	switch {
	case len(words) == 0:
		return "··"
	case len(words) == 1:
		w := []rune(words[0])
		if domain && len(w) >= 8 {
			return string([]rune{w[0], w[len(w)/2]})
		}
		return string(w[:min(2, len(w))])
	}
	return string([]rune{[]rune(words[0])[0], []rune(words[1])[0]})
}
