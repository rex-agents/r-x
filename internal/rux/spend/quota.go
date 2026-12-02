package spend

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Quota reads the rate-limit and plan-quota windows from a response's headers:
//
//   - Anthropic, API key: anthropic-ratelimit-{requests,tokens,input-tokens,output-tokens}-{limit,remaining,reset}
//     (reset in RFC 3339);
//   - Anthropic, Claude subscription: anthropic-ratelimit-unified-[WINDOW-]{utilization,reset,status}
//     (utilization a 0–1 share, reset in unix seconds; WINDOW such as 5h or 7d);
//   - OpenAI: x-ratelimit-{limit,remaining,reset}-{requests,tokens} (reset a duration such as 6m0s);
//   - the ChatGPT backend (Codex signed in with ChatGPT): x-codex-{primary,secondary}-{used-percent,
//     window-minutes,reset-after-seconds,reset-at}.
//
// It returns nil when there are none. now turns relative resets into times.
func Quota(h http.Header, now time.Time) []authapi.Quota {
	by := map[string]*authapi.Quota{}
	get := func(name string) *authapi.Quota {
		q := by[name]
		if q == nil {
			q = &authapi.Quota{Name: name}
			by[name] = q
		}
		return q
	}
	windows := map[string]int64{} // codex window minutes, to name the window
	for k, vs := range h {
		if len(vs) == 0 {
			continue
		}
		k, v := strings.ToLower(k), strings.TrimSpace(vs[0])
		switch {
		case strings.HasPrefix(k, "anthropic-ratelimit-unified"):
			rest := strings.TrimPrefix(strings.TrimPrefix(k, "anthropic-ratelimit-unified"), "-")
			name, field := "plan", rest
			if i := strings.LastIndexByte(rest, '-'); i >= 0 {
				name, field = rest[:i], rest[i+1:]
			}
			switch field {
			case "utilization":
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					get(name).UsedPct = round1(f * 100)
				}
			case "reset":
				get(name).Reset = resetTime(v, now)
			case "status":
				get(name).Status = v
			}
		case strings.HasPrefix(k, "anthropic-ratelimit-"):
			rest := strings.TrimPrefix(k, "anthropic-ratelimit-")
			i := strings.LastIndexByte(rest, '-')
			if i < 0 {
				continue
			}
			name, field := rest[:i], rest[i+1:]
			setCount(get(name), field, v, now)
		case strings.HasPrefix(k, "x-ratelimit-"):
			rest := strings.TrimPrefix(k, "x-ratelimit-")
			field, name, ok := strings.Cut(rest, "-")
			if !ok {
				continue
			}
			setCount(get(name), field, v, now)
		case strings.HasPrefix(k, "x-codex-primary-") || strings.HasPrefix(k, "x-codex-secondary-"):
			rest := strings.TrimPrefix(k, "x-codex-")
			name, field, _ := strings.Cut(rest, "-")
			switch field {
			case "used-percent":
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					get(name).UsedPct = round1(f)
				}
			case "window-minutes":
				if n, err := strconv.ParseInt(v, 10, 64); err == nil {
					windows[name] = n
				}
			case "reset-after-seconds":
				if n, err := strconv.ParseInt(v, 10, 64); err == nil && get(name).Reset == "" {
					get(name).Reset = now.Add(time.Duration(n) * time.Second).UTC().Format(time.RFC3339)
				}
			case "reset-at":
				get(name).Reset = resetTime(v, now)
			}
		}
	}
	for name, mins := range windows {
		if q := by[name]; q != nil && mins > 0 {
			delete(by, name)
			q.Name = windowName(mins)
			by[q.Name] = q
		}
	}
	if len(by) == 0 {
		return nil
	}
	out := make([]authapi.Quota, 0, len(by))
	for _, q := range by {
		if q.Limit == 0 && q.Remaining == 0 && q.UsedPct == 0 && q.Reset == "" && q.Status == "" {
			continue
		}
		out = append(out, *q)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func setCount(q *authapi.Quota, field, v string, now time.Time) {
	switch field {
	case "limit":
		q.Limit, _ = strconv.ParseInt(v, 10, 64)
	case "remaining":
		q.Remaining, _ = strconv.ParseInt(v, 10, 64)
	case "reset":
		q.Reset = resetTime(v, now)
	}
	if q.Limit > 0 {
		q.UsedPct = round1(float64(q.Limit-q.Remaining) * 100 / float64(q.Limit))
	}
}

// resetTime reads a reset as RFC 3339, unix seconds, or a duration from now ("6m0s", "20ms", "1.5s").
func resetTime(v string, now time.Time) string {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 1e9 {
		return time.Unix(n, 0).UTC().Format(time.RFC3339)
	}
	if d, err := time.ParseDuration(v); err == nil {
		return now.Add(d).UTC().Format(time.RFC3339)
	}
	return ""
}

// windowName names a window of so many minutes: 300 is 5h, 10080 is 7d.
func windowName(mins int64) string {
	switch {
	case mins%1440 == 0:
		return strconv.FormatInt(mins/1440, 10) + "d"
	case mins%60 == 0:
		return strconv.FormatInt(mins/60, 10) + "h"
	}
	return strconv.FormatInt(mins, 10) + "m"
}

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }
