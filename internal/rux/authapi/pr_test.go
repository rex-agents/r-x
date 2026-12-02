package authapi

import (
	"fmt"
	"testing"
)

func TestFindPRs(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string // repo#n url-as-written
	}{
		{"opened https://github.com/rex-agents/r-x/pull/38.", []string{"rex-agents/r-x#38 https://github.com/rex-agents/r-x/pull/38"}},
		{"(see https://github.com/a/b/pull/7)", []string{"a/b#7 https://github.com/a/b/pull/7"}},
		{"[PR](https://github.com/a/b.c/pull/12) and **https://github.com/a/b/pull/3**", []string{"a/b.c#12 https://github.com/a/b.c/pull/12", "a/b#3 https://github.com/a/b/pull/3"}},
		{"https://github.com/a/b/pull/9/files, then https://github.com/a/b/pull/9#issuecomment-1", []string{"a/b#9 https://github.com/a/b/pull/9/files"}},
		{"https://github.com/a/b/pull/5?w=1!", []string{"a/b#5 https://github.com/a/b/pull/5?w=1"}},
		{"http://www.github.com/A/B/pull/1: done", []string{"A/B#1 http://www.github.com/A/B/pull/1"}},
		{"<https://github.com/a/b/pull/2>", []string{"a/b#2 https://github.com/a/b/pull/2"}},
		{"issue https://github.com/a/b/issues/38", nil},
		{"commit https://github.com/a/b/commit/abc123 and https://github.com/a/b/pulls", nil},
		{"https://github.com/a/b/pull/12abc https://github.com/a/b/pull/0 https://gitlab.com/a/b/pull/1", nil},
		{"https://github.com/a/b/pull/ https://github.com/-a/b/pull/1", nil},
		{"https://notgithub.com/a/b/pull/4", nil},
	} {
		var got []string
		for _, p := range FindPRs(c.in) {
			got = append(got, fmt.Sprintf("%s#%d %s", p.Repo, p.Number, c.in[p.Start:p.End]))
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("FindPRs(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParsePRRef(t *testing.T) {
	for _, c := range []struct {
		repo string
		n    int
		url  string
		want string
	}{
		{"owner/repo", 38, "", "owner/repo#38"},
		{"owner/repo#4", 0, "", "owner/repo#4"},
		{"https://github.com/o/r", 2, "", "o/r#2"},
		{"", 0, "https://github.com/o/r/pull/5/files", "o/r#5"},
		{"o/r", 0, "", ""},
		{"o", 3, "", ""},
		{"o/r/x", 3, "", ""},
		{"", 0, "https://github.com/o/r/issues/5", ""},
		{"../..", 1, "", ""},
	} {
		r, n, ok := ParsePRRef(c.repo, c.n, c.url)
		got := ""
		if ok {
			got = fmt.Sprintf("%s#%d", r, n)
		}
		if got != c.want {
			t.Errorf("ParsePRRef(%q, %d, %q) = %q, want %q", c.repo, c.n, c.url, got, c.want)
		}
	}
}
