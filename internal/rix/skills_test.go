package rix

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/contract"
	"github.com/rex-agents/r-x/internal/sys"
)

// Fake credentials, built at run time so no token-shaped literal sits in the source.
var (
	fakeAWS       = "AKIA" + strings.Repeat("Q", 16)
	fakeAnthropic = "sk-ant-" + strings.Repeat("a", 30)
	fakeOpenAI    = "sk-proj-" + strings.Repeat("o", 40)
	fakeGitHub    = "ghp_" + strings.Repeat("b", 36)
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, data := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFrontmatter(t *testing.T) {
	cases := []struct {
		in   string
		want map[string]string
	}{
		{"---\nname: go-testing\ndescription: Table-driven tests, -race.\n---\n# body", map[string]string{"name": "go-testing", "description": "Table-driven tests, -race."}},
		{"\ufeff---\nname: \"quoted: yes\"\ndescription: 'it''s fine'\n---\n", map[string]string{"name": "quoted: yes", "description": "it's fine"}},
		{"---\nname: x\ndescription: >\n  folded over\n  two lines\nallowed-tools:\n  - Bash\nlicense: MIT # comment\n---\n", map[string]string{"name": "x", "description": "folded over two lines", "allowed-tools": "", "license": "MIT"}},
		{"---\ndescription: |-\n  kept\n  lines\n---\n", map[string]string{"description": "kept\nlines"}},
		{"# no frontmatter\nname: nope\n", map[string]string{}},
	}
	for _, c := range cases {
		if got := Frontmatter([]byte(c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Frontmatter(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestSecretPatterns(t *testing.T) {
	for name, want := range map[string]bool{".env": true, ".env.local": true, ".env.example": false, "server.pem": true, "tls.KEY": true,
		"cert.p12": true, "id_rsa": true, "id_ed25519.pub": true, "id_mapping.py": false, "credentials.json": true, ".netrc": true,
		"SKILL.md": false, "keys.md": false, "run.sh": false} {
		if got := SecretName(name) != ""; got != want {
			t.Errorf("SecretName(%s) = %v, want %v", name, got, want)
		}
	}
	for text, want := range map[string]string{
		"aws_access_key_id = " + fakeAWS:                      "an AWS access key",
		"AWS_SECRET_ACCESS_KEY=" + strings.Repeat("Ab1/", 10): "AWS_SECRET_ACCESS_KEY",
		"ANTHROPIC_API_KEY=" + fakeAnthropic:                  "an Anthropic API key",
		"OPENAI_API_KEY=" + fakeOpenAI:                        "an OpenAI API key",
		"token: " + fakeGitHub:                                "a GitHub token",
		"-----BEGIN OPENSSH PRIVATE KEY-----\nabc":            "a private key",
		"Set AKIAIOSFODNN7EXAMPLE in the docs":                "",
		"export OPENAI_API_KEY=sk-...":                        "",
		"just prose about keys":                               "",
	} {
		if got := SecretContent([]byte(text)); got != want {
			t.Errorf("SecretContent(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestScanSkillHardening(t *testing.T) {
	home := isolate(t)
	outside := filepath.Join(home, "private")
	writeFiles(t, outside, map[string]string{"notes.txt": "host-only", "dir/x": "y"})
	skill := filepath.Join(home, "skills-src", "deploy")
	writeFiles(t, skill, map[string]string{
		"SKILL.md":           "---\nname: deploy\ndescription: Deploys.\n---\n",
		"scripts/run.py":     "print(1)",
		"ref.md":             "ok",
		".env":               "X=1",
		".env.example":       "X=",
		"config/creds.txt":   "AWS_SECRET_ACCESS_KEY=" + strings.Repeat("Zz9+", 10),
		"keys/id_ed25519":    "k",
		".git/config":        "x",
		"notes/inline-token": "use " + fakeGitHub,
	})
	must(t, os.Symlink(filepath.Join(outside, "notes.txt"), filepath.Join(skill, "escape.txt")))
	must(t, os.Symlink("../../private/notes.txt", filepath.Join(skill, "scripts", "relative-escape")))
	must(t, os.Symlink(outside, filepath.Join(skill, "outdir")))
	must(t, os.Symlink("ref.md", filepath.Join(skill, "alias.md")))
	// The skill folder itself may be a link: its target is the skill.
	link := filepath.Join(home, ".claude", "skills", "deploy")
	must(t, os.MkdirAll(filepath.Dir(link), 0o755))
	must(t, os.Symlink(skill, link))

	scan, err := ScanSkill(link)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, f := range scan.Files {
		files = append(files, f.Rel)
	}
	sort.Strings(files)
	if want := []string{".env.example", "SKILL.md", "alias.md", "ref.md", "scripts/run.py"}; !reflect.DeepEqual(files, want) {
		t.Errorf("files %v, want %v", files, want)
	}
	skipped := map[string]string{}
	for _, k := range scan.Skipped {
		skipped[k.Path] = k.Why
	}
	want := map[string]string{".env": "secret", "config/creds.txt": "secret", "keys/id_ed25519": "secret", "notes/inline-token": "secret",
		"escape.txt": "link", "scripts/relative-escape": "link", "outdir": "link"}
	if !reflect.DeepEqual(skipped, want) {
		t.Errorf("skipped %v, want %v", skipped, want)
	}
	if !reflect.DeepEqual(scan.RunsCode, []string{"Python"}) {
		t.Errorf("runs code %v", scan.RunsCode)
	}
	for _, f := range scan.Files {
		data, _ := os.ReadFile(f.Path)
		if strings.Contains(string(data), "host-only") {
			t.Errorf("%s reads a file outside the skill", f.Rel)
		}
	}
}

func TestScanSkillSizeCap(t *testing.T) {
	home := isolate(t)
	skill := filepath.Join(home, "big")
	writeFiles(t, skill, map[string]string{"SKILL.md": "x"})
	f, err := os.Create(filepath.Join(skill, "blob.bin"))
	must(t, err)
	must(t, f.Truncate(MaxSkillBytes+1))
	f.Close()
	scan, err := ScanSkill(skill)
	if err != nil || !scan.TooLarge {
		t.Fatalf("scan %+v, %v: want too large", scan, err)
	}
	if _, warn := scanForCopy("big", skill); !strings.Contains(warn, "over 10 MB") {
		t.Errorf("warning %q", warn)
	}
}

func TestListSkillsEnginesFollowTheFolder(t *testing.T) {
	home := isolate(t)
	writeFiles(t, home, map[string]string{
		".claude/skills/both/SKILL.md":        "---\nname: both\ndescription: In two folders.\n---\n",
		".agents/skills/both/SKILL.md":        "---\nname: both\n---\n",
		".agents/skills/both/extra.md":        "more",
		".claude/skills/claude-only/SKILL.md": "---\ndescription: Claude.\n---\n",
		".codex/skills/codex-only/SKILL.md":   "x",
		".claude/skills/rox/SKILL.md":         "rox's own skill stays on the host",
		".claude/skills/no-skill-md/README":   "not a skill",
	})
	got := map[string][]string{}
	var both SkillInfo
	for _, s := range ListSkills("") {
		got[s.Name] = s.Engines
		if s.Name == "both" {
			both = s
		}
	}
	want := map[string][]string{"both": {EngineClaude, EngineCodex}, "claude-only": {EngineClaude}, "codex-only": {EngineCodex}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("engines %v, want %v", got, want)
	}
	if both.Description != "In two folders." || both.Files != 2 || !reflect.DeepEqual(both.Roots, []string{".claude/skills", ".agents/skills"}) {
		t.Errorf("both %+v", both)
	}
}

// syncArchive runs SyncSetup against a fake guest and returns the archive's file names.
func syncArchive(t *testing.T, g *contract.Guest) (map[string]string, *Outcome) {
	t.Helper()
	t.Setenv("ROX_BIN", "/bin/rox")
	fake := sys.NewFake()
	t.Cleanup(fake.Install())
	c, _ := LoadConfig("")
	out := &Outcome{}
	if err := SyncSetup(c, g, out); err != nil {
		t.Fatal(err)
	}
	calls := fake.Ran("rix sync")
	if len(calls) != 1 {
		t.Fatalf("calls %+v", fake.Calls)
	}
	files := map[string]string{}
	tr := tar.NewReader(strings.NewReader(calls[0].Stdin))
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if h.Typeflag == tar.TypeReg {
			var b bytes.Buffer
			_, _ = b.ReadFrom(tr)
			files[h.Name] = b.String()
		}
	}
	return files, out
}

func TestSyncCopiesOnlyChosenSkillsAndNoSecrets(t *testing.T) {
	home := isolate(t)
	writeFiles(t, home, map[string]string{
		".claude/skills/go-testing/SKILL.md": "a", ".claude/skills/go-testing/.env": "K=1",
		".claude/skills/pdf-forms/SKILL.md":  "b",
		".agents/skills/go-testing/SKILL.md": "c",
		"secret.txt":                         "host-only",
	})
	must(t, os.Symlink(filepath.Join(home, "secret.txt"), filepath.Join(home, ".claude/skills/go-testing/leak")))
	g := &contract.Guest{Name: "rv-skills-0123456789ab", Agents: map[string]string{"claude": "1", "codex": "1"}}

	// No choice: every skill, as before, but never the secret or the link.
	files, out := syncArchive(t, g)
	for _, p := range []string{".claude/skills/go-testing/SKILL.md", ".claude/skills/pdf-forms/SKILL.md", ".agents/skills/go-testing/SKILL.md"} {
		if _, ok := files[p]; !ok {
			t.Errorf("missing %s in %v", p, files)
		}
	}
	for p, data := range files {
		if strings.HasSuffix(p, "/.env") || strings.HasSuffix(p, "/leak") || data == "host-only" {
			t.Errorf("copied %s", p)
		}
	}
	if w := strings.Join(out.Warnings, "\n"); !strings.Contains(w, "Secret found: go-testing/.env") || !strings.Contains(w, "go-testing/leak") {
		t.Errorf("warnings %q", w)
	}

	// The guest's choice: only go-testing.
	only := []string{"go-testing"}
	must(t, rememberSkills(g.Name, &only, ""))
	files, _ = syncArchive(t, g)
	if _, ok := files[".claude/skills/pdf-forms/SKILL.md"]; ok {
		t.Error("copied a skill that isn't chosen")
	}
	if _, ok := files[".agents/skills/go-testing/SKILL.md"]; !ok {
		t.Error("chosen skill missing from Codex's folder")
	}

	// None, read from a staged folder instead of this machine.
	staged := filepath.Join(home, "staged")
	writeFiles(t, staged, map[string]string{".claude/skills/vault-skill/SKILL.md": "from the vault host"})
	only = []string{"vault-skill"}
	must(t, rememberSkills(g.Name, &only, staged))
	files, _ = syncArchive(t, g)
	if files[".claude/skills/vault-skill/SKILL.md"] != "from the vault host" || len(filesUnder(files, ".claude/skills/go-testing")) > 0 {
		t.Errorf("staged sync %v", files)
	}
}

func filesUnder(files map[string]string, prefix string) []string {
	var out []string
	for p := range files {
		if strings.HasPrefix(p, prefix+"/") {
			out = append(out, p)
		}
	}
	return out
}

func TestSkillsArchiveRoundTrip(t *testing.T) {
	home := isolate(t)
	writeFiles(t, home, map[string]string{
		".claude/skills/a/SKILL.md": "a", ".claude/skills/a/sub/x.md": "x", ".claude/skills/a/id_rsa": "k",
		".agents/skills/b/SKILL.md": "b", ".claude/skills/c/SKILL.md": "c",
	})
	var buf bytes.Buffer
	warnings, err := WriteSkillsArchive(&buf, "", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "a/id_rsa") {
		t.Errorf("warnings %v", warnings)
	}
	dest := filepath.Join(home, "dest")
	must(t, ExtractSkillsArchive(&buf, dest))
	got := ListSkills(dest)
	if len(got) != 2 || got[0].Name != "a" || got[0].Files != 2 || got[1].Name != "b" {
		t.Errorf("extracted %+v", got)
	}
	if sys.IsFile(filepath.Join(dest, ".claude/skills/a/id_rsa")) || sys.IsFile(filepath.Join(dest, ".claude/skills/c/SKILL.md")) {
		t.Error("extracted what wasn't asked for")
	}

	bad := func(h *tar.Header, data string) error {
		var b bytes.Buffer
		tw := tar.NewWriter(&b)
		h.Size = int64(len(data))
		_ = tw.WriteHeader(h)
		_, _ = tw.Write([]byte(data))
		_ = tw.Close()
		return ExtractSkillsArchive(&b, filepath.Join(home, "bad"))
	}
	for _, h := range []*tar.Header{
		{Name: ".claude/skills/../../etc/x", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "/abs/.claude/skills/a/x", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: ".claude/other/a/x", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: ".claude/skills/a/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	} {
		if err := bad(h, "x"); err == nil {
			t.Errorf("accepted %s", h.Name)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
