package transcript

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/rex-agents/r-x/internal/harness"
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// Pull request cards (authapi/pr.go): a GitHub PR link in a message is drawn as a bordered block
// after it, with the PR's state, title, author, branches, size, checks, review and mergeability,
// and its URL (which the terminal links). A rux ui PullRequest element is the same block.

// maxPRCards caps the cards one entry draws: a message linking many PRs, or a tool listing them.
const (
	maxPRCards     = 6
	maxToolPRCards = 2
)

// entryPRs are the PRs entry e shows as cards: those its text links (an agent's reply, a user's
// message), or a few a Bash command printed (gh pr create).
func entryPRs(e harness.Entry) []authapi.PRSpan {
	var ps []authapi.PRSpan
	switch e.Kind {
	case "text", "user":
		ps = authapi.FindPRs(e.Text)
		if len(ps) > maxPRCards {
			ps = ps[:maxPRCards]
		}
	case "tool":
		if e.Tool != "Bash" || e.Running || e.IsError {
			return nil
		}
		ps = authapi.FindPRs(e.Result)
		if len(ps) > maxToolPRCards {
			ps = ps[:maxToolPRCards]
		}
	}
	return ps
}

// PRStateColor is a PR state's color: open green, draft grey, merged violet, closed red.
func PRStateColor(state string) lipgloss.Color {
	switch state {
	case authapi.PROpen:
		return Green
	case authapi.PRMerged:
		return Violet
	case authapi.PRClosed:
		return Red
	}
	return Dim
}

// prCard draws PR p's card, from the cache when it was drawn before like this.
func (t *Renderer) prCard(sp authapi.PRSpan, w int) string {
	var pr authapi.PullRequest
	known := false
	if t.PRs != nil {
		pr, known = t.PRs(sp.Repo, sp.Number)
	}
	key := fmt.Sprintf("%s|%d|%t|%+v|%v|%s", sp.Key(), w, known, pr, pr.Checks, Ago(pr.Updated, time.Now()))
	if c, ok := t.prCards[key]; ok {
		return c
	}
	c := PRCard(sp.Repo, sp.Number, pr, known, w)
	if t.prCards == nil || len(t.prCards) > 200 {
		t.prCards = map[string]string{}
	}
	t.prCards[key] = c
	return c
}

// PRCard draws a pull request's card w columns wide. known is false while the authority hasn't
// answered; a PR without State is a plain card: repo#number, why, and the link.
func PRCard(repo string, n int, pr authapi.PullRequest, known bool, w int) string {
	w = min(max(w, 24), 72)
	inner := w - 4
	if pr.Repo == "" {
		pr.Repo, pr.Number = repo, n
	}
	url := cmpOr(pr.URL, authapi.PRURL(repo, n))
	var pill string
	switch {
	case !known:
		pill = StFaint.Render("…")
	case pr.State == "":
		pill = StFaint.Render("GitHub")
	default:
		pill = lipgloss.NewStyle().Foreground(PRStateColor(pr.State)).Render("● " + pr.State)
	}
	head := lipgloss.NewStyle().Foreground(Violet).Render("⇄ ") + StBold.Render(Truncate(fmt.Sprintf("%s #%d", pr.Repo, pr.Number), max(inner-lipgloss.Width(pill)-4, 8)))
	lines := []string{head + strings.Repeat(" ", max(inner-lipgloss.Width(head)-lipgloss.Width(pill), 1)) + pill}
	dot := StFaint.Render(" · ")
	join := func(parts []string) string {
		var keep []string
		for _, p := range parts {
			if p != "" {
				keep = append(keep, p)
			}
		}
		return strings.Join(keep, dot)
	}
	if pr.State != "" {
		lines = append(lines, StText.Render(Truncate(pr.Title, inner)))
		var size string
		if pr.Additions+pr.Deletions+pr.Files > 0 {
			size = lipgloss.NewStyle().Foreground(Green).Render(fmt.Sprintf("+%d", pr.Additions)) + " " +
				lipgloss.NewStyle().Foreground(Red).Render(fmt.Sprintf("−%d", pr.Deletions)) + StDim.Render(fmt.Sprintf(" %d %s", pr.Files, plural(pr.Files, "file", "files")))
		}
		var branches string
		if pr.Base != "" || pr.Head != "" {
			branches = StDim.Render(Truncate(pr.Base+" ← "+pr.Head, max(inner/2, 16)))
		}
		lines = append(lines, Truncate(join([]string{StDim.Render(pr.Author), branches, size}), inner))
		if c := pr.Checks; c != nil {
			s := lipgloss.NewStyle().Foreground(Green).Render(fmt.Sprintf("✓ %d", c.Passing))
			if c.Failing > 0 {
				s += "  " + lipgloss.NewStyle().Foreground(Red).Render(fmt.Sprintf("✗ %d", c.Failing))
			}
			if c.Pending > 0 {
				s += "  " + lipgloss.NewStyle().Foreground(Yellow).Render(fmt.Sprintf("◌ %d", c.Pending))
			}
			if c.Skipped > 0 {
				s += "  " + StFaint.Render(fmt.Sprintf("%d skipped", c.Skipped))
			}
			if len(c.Failed) > 0 {
				s += StFaint.Render("  failing: ") + lipgloss.NewStyle().Foreground(Red).Render(strings.Join(c.Failed, ", "))
			}
			lines = append(lines, Truncate(StDim.Render("checks ")+s, inner))
		}
		var review, merge string
		switch pr.Review {
		case authapi.PRApproved:
			review = lipgloss.NewStyle().Foreground(Green).Render("✓ approved")
		case authapi.PRChangesRequested:
			review = lipgloss.NewStyle().Foreground(Red).Render("± changes requested")
		case authapi.PRReviewRequired:
			review = lipgloss.NewStyle().Foreground(Yellow).Render("○ review required")
		}
		switch pr.Mergeable {
		case authapi.PRMergeable:
			merge = StDim.Render("no conflicts")
		case authapi.PRConflicts:
			merge = lipgloss.NewStyle().Foreground(Red).Render("✗ conflicts")
		}
		var ago string
		if a := Ago(pr.Updated, time.Now()); a != "" {
			ago = StFaint.Render("updated " + a)
		}
		if l := join([]string{review, merge, ago}); l != "" {
			lines = append(lines, Truncate(l, inner))
		}
	} else if known && pr.Error != "" {
		lines = append(lines, StDim.Render(Truncate(pr.Error, inner)))
	}
	lines = append(lines, StAccent.Render(url))
	edge := Faint
	if pr.State != "" {
		edge = PRStateColor(pr.State)
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(Faint).BorderLeftForeground(edge).Padding(0, 1).Width(w - 2).Render(strings.Join(lines, "\n"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
