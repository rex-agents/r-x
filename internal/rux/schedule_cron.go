package rux

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// cronSpec is a parsed schedule (schedules.go): five cron fields, a macro (@daily), or
// @every DURATION. Times are the authority host's local time.
type cronSpec struct {
	every                    time.Duration // @every: a fixed interval, from the last run (or now)
	min, hour, dom, mon, dow uint64        // bit sets: minute 0-59, hour 0-23, day 1-31, month 1-12, weekday 0-6
	domAny, dowAny           bool          // "*" in day-of-month / day-of-week (cron's OR rule when both are restricted)
}

var cronMacros = map[string]string{
	"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *",
	"@weekly": "0 0 * * 0", "@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
}

var cronMonths = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
var cronDays = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

// minEvery is the shortest @every; cron fields can't go below a minute either.
const minEvery = time.Minute

// parseCron parses a schedule: "*/15 * * * *", "0 9 * * mon-fri", "@daily", "@every 2h".
func parseCron(s string) (cronSpec, error) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "@every"); ok {
		d, err := time.ParseDuration(strings.TrimSpace(rest))
		if err != nil {
			return cronSpec{}, fmt.Errorf("@every takes a duration such as 30m or 6h: %v", err)
		}
		if d < minEvery {
			return cronSpec{}, fmt.Errorf("@every is at least %s", minEvery)
		}
		return cronSpec{every: d}, nil
	}
	if m, ok := cronMacros[strings.ToLower(s)]; ok {
		s = m
	} else if strings.HasPrefix(s, "@") {
		return cronSpec{}, fmt.Errorf("unknown schedule %q (the macros are @hourly, @daily, @weekly, @monthly, @yearly and @every DURATION)", s)
	}
	f := strings.Fields(s)
	if len(f) != 5 {
		return cronSpec{}, fmt.Errorf("a cron schedule has five fields, minute hour day-of-month month day-of-week (such as \"0 9 * * mon-fri\"); got %d", len(f))
	}
	var c cronSpec
	var err error
	if c.min, err = cronField(f[0], 0, 59, nil); err != nil {
		return c, fmt.Errorf("minute: %v", err)
	}
	if c.hour, err = cronField(f[1], 0, 23, nil); err != nil {
		return c, fmt.Errorf("hour: %v", err)
	}
	if c.dom, err = cronField(f[2], 1, 31, nil); err != nil {
		return c, fmt.Errorf("day of month: %v", err)
	}
	if c.mon, err = cronField(f[3], 1, 12, cronMonths); err != nil {
		return c, fmt.Errorf("month: %v", err)
	}
	if c.dow, err = cronField(strings.ReplaceAll(f[4], "7", "0"), 0, 6, cronDays); err != nil {
		return c, fmt.Errorf("day of week: %v", err)
	}
	c.domAny, c.dowAny = f[2] == "*" || f[2] == "?", f[4] == "*" || f[4] == "?"
	return c, nil
}

// cronField parses one field: *, N, A-B, any of them /STEP, and lists of those.
func cronField(s string, lo, hi int, names map[string]int) (uint64, error) {
	num := func(v string) (int, error) {
		if n, ok := names[strings.ToLower(v)]; ok {
			return n, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < lo || n > hi {
			return 0, fmt.Errorf("%q isn't %d-%d", v, lo, hi)
		}
		return n, nil
	}
	var bits uint64
	for _, part := range strings.Split(s, ",") {
		rng, stepS, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepS)
			if err != nil || n < 1 {
				return 0, fmt.Errorf("bad step %q", stepS)
			}
			step = n
		}
		a, b := lo, hi
		switch {
		case rng == "*" || rng == "?":
		case strings.Contains(rng, "-"):
			x, y, _ := strings.Cut(rng, "-")
			var err error
			if a, err = num(x); err != nil {
				return 0, err
			}
			if b, err = num(y); err != nil {
				return 0, err
			}
			if a > b {
				return 0, fmt.Errorf("range %q runs backwards", rng)
			}
		default:
			n, err := num(rng)
			if err != nil {
				return 0, err
			}
			a, b = n, n
			if hasStep {
				b = hi // N/STEP: from N to the end
			}
		}
		for i := a; i <= b; i += step {
			bits |= 1 << uint(i)
		}
	}
	return bits, nil
}

func (c cronSpec) has(bits uint64, v int) bool { return bits&(1<<uint(v)) != 0 }

func (c cronSpec) dayMatches(t time.Time) bool {
	dom, dow := c.has(c.dom, t.Day()), c.has(c.dow, int(t.Weekday()))
	switch {
	case c.domAny && c.dowAny:
		return true
	case c.domAny:
		return dow
	case c.dowAny:
		return dom
	default:
		return dom || dow // cron: either restricted day field matches
	}
}

// next is the first time after from that the schedule fires (zero if none within five years).
// last is the previous run, which @every counts from.
func (c cronSpec) next(from, last time.Time) time.Time {
	if c.every > 0 {
		if last.IsZero() || last.Add(c.every).Before(from) {
			return from.Add(c.every).Truncate(time.Second)
		}
		return last.Add(c.every)
	}
	t := from.Truncate(time.Minute).Add(time.Minute)
	end := from.AddDate(5, 0, 0)
	for t.Before(end) {
		switch {
		case !c.has(c.mon, int(t.Month())):
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
		case !c.dayMatches(t):
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
		case !c.has(c.hour, t.Hour()):
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
		case !c.has(c.min, t.Minute()):
			t = t.Add(time.Minute)
		default:
			return t
		}
	}
	return time.Time{}
}
