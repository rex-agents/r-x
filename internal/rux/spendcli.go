package rux

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// rux thread usage / budget and rux project budget: spend (metering.go) from the command line.

// parseSpendFlags reads --usd N, --tokens N (2M, 500k) and the bools named in bools; the rest are
// positional.
func parseSpendFlags(args []string, bools ...string) (usd *float64, tokens *int64, set map[string]bool, pos []string, err error) {
	set = map[string]bool{}
	isBool := map[string]bool{}
	for _, b := range bools {
		isBool[b] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case !strings.HasPrefix(a, "-"):
			pos = append(pos, a)
		case isBool[name]:
			set[name] = true
		case name == "usd" || name == "tokens":
			if !hasVal {
				if i+1 >= len(args) {
					return nil, nil, nil, nil, fmt.Errorf("--%s takes a value", name)
				}
				val, i = args[i+1], i+1
			}
			if name == "usd" {
				f, e := strconv.ParseFloat(strings.TrimPrefix(val, "$"), 64)
				if e != nil || f < 0 {
					return nil, nil, nil, nil, fmt.Errorf("--usd takes dollars, such as 5 (0 removes it)")
				}
				usd = &f
			} else {
				n, e := parseTokens(val)
				if e != nil {
					return nil, nil, nil, nil, e
				}
				tokens = &n
			}
		default:
			return nil, nil, nil, nil, fmt.Errorf("unknown flag %s", a)
		}
	}
	return usd, tokens, set, pos, nil
}

// parseTokens reads a token count: 500000, 500k, 2M, 1.5m.
func parseTokens(s string) (int64, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	mul := 1.0
	switch {
	case strings.HasSuffix(s, "k"):
		mul, s = 1e3, strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mul, s = 1e6, strings.TrimSuffix(s, "m")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("--tokens takes a count, such as 500k or 2M (0 removes it)")
	}
	return int64(f * mul), nil
}

func runThreadUsage(args []string) {
	threadCLIGuard()
	_, _, set, pos, err := parseSpendFlags(args, "json")
	if err != nil || len(pos) != 1 {
		helpExit("thread", "usage")
	}
	ts, err := listThreads(true)
	if err != nil {
		fail("rux thread usage: %v", err)
	}
	t, err := resolveThread(pos[0], ts)
	if err != nil {
		fail("rux thread usage: %v", err)
	}
	var u threadUsageResp
	if err := callAuthority("GET", threadAPIPath(t.ID, "/usage"), nil, &u); err != nil {
		fail("rux thread usage: %v", err)
	}
	if set["json"] {
		b, _ := json.MarshalIndent(u, "", "  ")
		fmt.Println(string(b))
		return
	}
	writeUsage(os.Stdout, t.Title, u)
}

// writeUsage prints a thread's usage for people.
func writeUsage(w io.Writer, title string, u threadUsageResp) {
	us := u.Usage
	fmt.Fprintf(w, "%s  %s\n", u.Thread, title)
	if us == nil || us.Requests == 0 {
		fmt.Fprintln(w, "  nothing metered yet (its model calls go through the authority's model proxy once it runs)")
	} else {
		t := us.Tokens
		fmt.Fprintf(w, "  cost     %s est. · %s\n", usdText(us.USD), planText(us.Plan))
		if covered(us.Plan) {
			fmt.Fprintln(w, "           covered by the plan: what the same use would cost on the API")
		}
		fmt.Fprintf(w, "  tokens   %s: input %s · output %s", tokText(t.Total()), tokText(t.Input), tokText(t.Output))
		if t.Reasoning > 0 {
			fmt.Fprintf(w, " (%s reasoning)", tokText(t.Reasoning))
		}
		fmt.Fprintf(w, " · cache read %s · cache write %s · %d requests\n", tokText(t.CacheRead), tokText(t.CacheWrite), us.Requests)
		fmt.Fprintf(w, "  windows  today %s · 7 days %s\n", usdText(us.USDToday), usdText(us.USDWeek))
		if us.EngineUSD > 0 {
			fmt.Fprintf(w, "  engine   %s by its own estimate (Claude Code's total_cost_usd)\n", usdText(us.EngineUSD))
		}
		if us.Unpriced > 0 {
			fmt.Fprintf(w, "  unpriced %s tokens of models the price table doesn't know (add them in harness.json's \"prices\")\n", tokText(us.Unpriced))
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "  MODEL\tTOKENS\tEST.\tREQUESTS")
		ms := append([]authapi.ModelUsage(nil), us.Models...)
		sort.Slice(ms, func(i, j int) bool { return ms[i].USD > ms[j].USD })
		for _, m := range ms {
			cost := usdText(m.USD)
			if !m.Priced {
				cost = "unpriced"
			}
			fmt.Fprintf(tw, "  %s/%s\t%s\t%s\t%d\n", m.Provider, m.Model, tokText(m.Tokens.Total()), cost, m.Requests)
		}
		tw.Flush()
		for _, q := range us.Quota {
			fmt.Fprintf(w, "  quota    %s\n", quotaLine(q))
		}
		fmt.Fprintf(w, "  prices   table %s; estimates at list prices\n", us.PriceTable)
	}
	if b := u.Budget; hasLimit(b) {
		fmt.Fprintf(w, "  budget   %s · %.0f%% used", budgetLimitText(b), us.BudgetPct)
		if us.Blocked {
			fmt.Fprint(w, " · reached: model calls refused (rux thread budget to raise it)")
		}
		fmt.Fprintln(w)
	}
	if ts := u.Task; ts != nil {
		fmt.Fprintf(w, "  %s\n", taskSpendText(ts))
	}
}

func quotaLine(q authapi.Quota) string {
	s := q.Name
	switch {
	case q.Limit > 0:
		s += fmt.Sprintf(" %s of %s left", tokText(q.Remaining), tokText(q.Limit))
	default:
		s += fmt.Sprintf(" %.0f%% used", q.UsedPct)
	}
	if q.Status != "" && q.Status != "allowed" {
		s += " · " + q.Status
	}
	if t, err := time.Parse(time.RFC3339, q.Reset); err == nil {
		s += " · resets " + t.Local().Format("Jan 2 15:04")
	}
	return s
}

func runThreadBudget(args []string) {
	threadCLIGuard()
	usd, tokens, set, pos, err := parseSpendFlags(args, "task", "json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "rux thread budget: %v\n\n", err)
		helpExit("thread", "budget")
	}
	if len(pos) != 1 {
		helpExit("thread", "budget")
	}
	ts, err := listThreads(true)
	if err != nil {
		fail("rux thread budget: %v", err)
	}
	t, err := resolveThread(pos[0], ts)
	if err != nil {
		fail("rux thread budget: %v", err)
	}
	var u threadUsageResp
	if usd != nil || tokens != nil {
		var out struct {
			Usage threadUsageResp `json:"usage"`
		}
		if err := callAuthority("POST", threadAPIPath(t.ID, "/budget"), budgetReq{USD: usd, Tokens: tokens, Task: set["task"]}, &out); err != nil {
			fail("rux thread budget: %v", err)
		}
		u = out.Usage
	} else if err := callAuthority("GET", threadAPIPath(t.ID, "/usage"), nil, &u); err != nil {
		fail("rux thread budget: %v", err)
	}
	if set["json"] {
		b, _ := json.MarshalIndent(u, "", "  ")
		fmt.Println(string(b))
		return
	}
	writeUsage(os.Stdout, t.Title, u)
}

// projectBudgetCmd is rux project budget [PROJECT] [--usd N] [--tokens N] [--json]: the project's
// default task limit.
func projectBudgetCmd(args []string, usage func()) {
	usd, tokens, set, pos, err := parseSpendFlags(args, "json")
	if err != nil || len(pos) > 1 {
		usage()
	}
	var ps []project
	projectCall("GET", "/api/projects", nil, &ps)
	id := ""
	if len(pos) == 1 {
		for _, p := range ps {
			if p.ID == pos[0] || strings.EqualFold(p.Name, pos[0]) {
				id = p.ID
			}
		}
		if id == "" {
			fail("rux project budget: there's no project %q (rux project ls lists them)", pos[0])
		}
	} else if id = checkoutProject(); id == "" {
		fail("rux project budget: name a project (rux project ls); this directory has no origin remote to pick one from")
	}
	path := "/api/projects/" + url.PathEscape(id)
	var p projectView
	if usd != nil || tokens != nil {
		projectCall("GET", path, nil, &p)
		b := authapi.Budget{}
		if p.TaskBudget != nil {
			b = *p.TaskBudget
		}
		if usd != nil {
			b.USD = *usd
		}
		if tokens != nil {
			b.Tokens = *tokens
		}
		projectCall("PATCH", path, map[string]any{"task_budget": b}, &p)
	} else {
		projectCall("GET", path, nil, &p)
	}
	if set["json"] {
		b, _ := json.MarshalIndent(map[string]any{"project": p.ID, "task_budget": p.TaskBudget}, "", "  ")
		fmt.Println(string(b))
		return
	}
	if !hasLimit(p.TaskBudget) {
		fmt.Printf("%s: no default task limit (tasks spend what their agents' own budgets allow)\n", p.ID)
		return
	}
	fmt.Printf("%s: each task may spend %s (its orchestrator and agents together; a task's own limit wins)\n", p.ID, budgetLimitText(p.TaskBudget))
}
