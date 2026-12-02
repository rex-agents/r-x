package rix

import (
	"archive/tar"
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rex-agents/r-x/internal/sys"
)

// Skills: what rix finds under the skills folders, and what of each skill it copies.
//
// A skill is a folder with a SKILL.md. Every sync and every listing reads a skill through
// ScanSkill, which applies the same rules (skill sync hardening):
//
//   - Links are copied only when they point at a file inside the skill's own folder. A link that
//     leaves the folder, or points at a folder, is left out and reported.
//   - Files that look like credentials are never copied: by name (.env*, *.pem, *.key, *.p12,
//     *.pfx, id_rsa-style keys, credentials*, .netrc, …) or by content (AWS, OpenAI, Anthropic and
//     GitHub token patterns, private key blocks). The rest of the skill still is.
//   - A skill over MaxSkillBytes, or with more than MaxSkillFiles files, isn't copied at all.
//   - .git folders and anything that isn't a regular file are skipped.

const (
	// MaxSkillBytes is the most a skill may hold; a larger one isn't copied.
	MaxSkillBytes = 10 << 20
	// MaxSkillFiles is the most files a skill may hold.
	MaxSkillFiles = 2000
	// secretScanBytes is how much of each file the content scan reads.
	secretScanBytes = 1 << 20
)

// Engine names, as rux shows them.
const (
	EngineClaude = "claude-code"
	EngineCodex  = "codex"
)

// SkillRoot is a folder skills are read from, the folder they land in inside a guest, and the
// agent that reads that folder there.
type SkillRoot struct {
	Dir   string // on this machine
	Guest string // relative to the guest's home: .claude/skills, .codex/skills or .agents/skills
	Agent string // claude or codex
}

// SkillRoots are where skills come from. from is "" for this machine's own folders (honouring
// CLAUDE_CONFIG_DIR and CODEX_HOME), or a folder laid out like a home, such as the copy of the
// vault host's skills that rux stages for a guest in a pack.
//
// Engine support follows from the folder: Claude Code reads ~/.claude/skills; Codex reads
// ~/.codex/skills and ~/.agents/skills. A skill reaches an engine when it's in a folder that
// engine reads.
func SkillRoots(from string) []SkillRoot {
	if from != "" {
		return []SkillRoot{
			{filepath.Join(from, ".claude", "skills"), ".claude/skills", "claude"},
			{filepath.Join(from, ".codex", "skills"), ".codex/skills", "codex"},
			{filepath.Join(from, ".agents", "skills"), ".agents/skills", "codex"},
		}
	}
	return []SkillRoot{
		{filepath.Join(AgentHome("claude"), "skills"), ".claude/skills", "claude"},
		{filepath.Join(AgentHome("codex"), "skills"), ".codex/skills", "codex"},
		{filepath.Join(sys.Home(), ".agents", "skills"), ".agents/skills", "codex"},
	}
}

// EngineFor is the engine an agent's skills folder serves.
func EngineFor(agent string) string {
	if agent == "codex" {
		return EngineCodex
	}
	return EngineClaude
}

// SkillFile is one file a skill copies.
type SkillFile struct {
	Rel  string // slash-separated, inside the skill folder
	Path string // on this machine (a link's target)
	Mode fs.FileMode
	Size int64
}

// SkillSkip is a file left out of a skill, and why.
type SkillSkip struct {
	Path string `json:"path"`           // inside the skill folder
	Why  string `json:"why"`            // "secret", "link", "other"
	What string `json:"what,omitempty"` // what it looks like: "AWS secret access key", "a .env file"
}

// SkillScan is what ScanSkill found in one skill folder.
type SkillScan struct {
	Dir      string
	Files    []SkillFile
	Skipped  []SkillSkip
	Size     int64
	TooLarge bool // over MaxSkillBytes or MaxSkillFiles: nothing of it is copied
	RunsCode []string
}

// Secrets are the files left out because they look like credentials.
func (s *SkillScan) Secrets() []SkillSkip {
	var out []SkillSkip
	for _, k := range s.Skipped {
		if k.Why == "secret" {
			out = append(out, k)
		}
	}
	return out
}

var (
	secretNames = []struct {
		re   *regexp.Regexp
		what string
	}{
		{regexp.MustCompile(`^\.env$|^\.env\.`), "a .env file"},
		{regexp.MustCompile(`(?i)\.(pem|key|p12|pfx|keystore|jks|ppk|asc|gpg)$`), "a key or certificate file"},
		{regexp.MustCompile(`^id_[A-Za-z0-9]+(\.pub)?$`), "an SSH key"},
		{regexp.MustCompile(`(?i)^credentials`), "a credentials file"},
		{regexp.MustCompile(`^\.(netrc|pgpass|npmrc|pypirc|git-credentials)$`), "a credentials file"},
		{regexp.MustCompile(`(?i)^(secrets?|token)(\.[a-z]+)?$`), "a secrets file"},
	}
	// .env.example and friends hold no values by convention.
	safeEnv = regexp.MustCompile(`^\.env\.(example|sample|template|dist)$`)

	secretContent = []struct {
		re   *regexp.Regexp
		what string
	}{
		{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`), "a private key"},
		{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), "an AWS access key"},
		{regexp.MustCompile(`(?i)aws_secret_access_key\s*[=:]\s*["']?[A-Za-z0-9/+=]{30,}`), "AWS_SECRET_ACCESS_KEY"},
		{regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`), "an Anthropic API key"},
		{regexp.MustCompile(`\bsk-(proj-|svcacct-|admin-)?[A-Za-z0-9_-]{32,}`), "an OpenAI API key"},
		{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}`), "a GitHub token"},
		{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{40,}`), "a GitHub token"},
	}
	// Documentation's placeholders aren't secrets.
	placeholder = regexp.MustCompile(`(?i)example|xxxxxxxx|your[_-]?(key|token)|placeholder|redacted|\.\.\.`)
)

// SecretName says what a file's name makes it look like, or "" when it looks harmless.
func SecretName(name string) string {
	if safeEnv.MatchString(name) {
		return ""
	}
	for _, p := range secretNames {
		if p.re.MatchString(name) {
			return p.what
		}
	}
	return ""
}

// SecretContent says what credential data holds, or "".
func SecretContent(data []byte) string {
	for _, p := range secretContent {
		for _, m := range p.re.FindAll(data, 8) {
			if !placeholder.Match(m) {
				return p.what
			}
		}
	}
	return ""
}

var codeKinds = map[string]string{".py": "Python", ".sh": "shell", ".bash": "shell", ".js": "Node", ".mjs": "Node",
	".ts": "Node", ".rb": "Ruby", ".go": "Go", ".pl": "Perl", ".ps1": "PowerShell"}

// ScanSkill reads a skill folder under the hardening rules. dir may itself be a link (a skill
// installed by linking it into the skills folder): its target is the skill's folder.
func ScanSkill(dir string) (*SkillScan, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	s := &SkillScan{Dir: root}
	kinds := map[string]bool{}
	inside := func(p string) bool {
		rel, err := filepath.Rel(root, p)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		if p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		target := p
		if d.Type()&fs.ModeSymlink != 0 {
			real, err := filepath.EvalSymlinks(p)
			if err != nil || !inside(real) {
				s.Skipped = append(s.Skipped, SkillSkip{Path: rel, Why: "link", What: "a link out of the skill's folder"})
				return nil
			}
			target = real
		}
		info, err := os.Stat(target)
		if err != nil {
			return nil
		}
		if !info.Mode().IsRegular() {
			what := "not a regular file"
			if info.IsDir() {
				what = "a link to a folder"
			}
			s.Skipped = append(s.Skipped, SkillSkip{Path: rel, Why: "other", What: what})
			return nil
		}
		if what := SecretName(d.Name()); what != "" {
			if inside := secretInFile(target); inside != "" {
				what += " holding " + inside
			}
			s.Skipped = append(s.Skipped, SkillSkip{Path: rel, Why: "secret", What: what})
			return nil
		}
		if what := secretInFile(target); what != "" {
			s.Skipped = append(s.Skipped, SkillSkip{Path: rel, Why: "secret", What: what})
			return nil
		}
		s.Files = append(s.Files, SkillFile{Rel: rel, Path: target, Mode: info.Mode().Perm(), Size: info.Size()})
		s.Size += info.Size()
		if k := codeKinds[strings.ToLower(path.Ext(rel))]; k != "" {
			kinds[k] = true
		} else if info.Mode().Perm()&0o111 != 0 {
			kinds["programs"] = true
		}
		if s.Size > MaxSkillBytes || len(s.Files) > MaxSkillFiles {
			s.TooLarge = true
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for k := range kinds {
		s.RunsCode = append(s.RunsCode, k)
	}
	sort.Strings(s.RunsCode)
	return s, nil
}

func secretInFile(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, secretScanBytes))
	return SecretContent(data)
}

// Frontmatter reads the YAML frontmatter at the top of a SKILL.md: its top-level keys, with
// plain, quoted and block (| and >) string values. Nested values are kept as "" under their key.
func Frontmatter(data []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	if !sc.Scan() || strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff")) != "---" {
		return out
	}
	var key, block string
	var lines []string
	flush := func() {
		if key == "" || block == "" {
			return
		}
		sep := " "
		if block == "|" {
			sep = "\n"
		}
		out[key] = strings.TrimSpace(strings.Join(lines, sep))
		key, block, lines = "", "", nil
	}
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "---" || strings.TrimSpace(line) == "..." {
			break
		}
		if block != "" {
			if strings.TrimSpace(line) == "" || line[0] == ' ' || line[0] == '\t' {
				lines = append(lines, strings.TrimSpace(line))
				continue
			}
			flush()
		}
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || line[0] == '-' {
			continue // nested values and comments
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case v == "|" || v == ">" || strings.HasPrefix(v, "|-") || strings.HasPrefix(v, ">-") || v == "|+" || v == ">+":
			key, block, lines = k, v[:1], nil
		case len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"'):
			out[k] = strings.ReplaceAll(strings.ReplaceAll(v[1:len(v)-1], `\"`, `"`), `\n`, "\n")
		case len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'':
			out[k] = strings.ReplaceAll(v[1:len(v)-1], "''", "'")
		default:
			if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
			out[k] = v
		}
	}
	flush()
	return out
}

// SkillInfo is one skill as rix lists it: rux's inventory reads these.
type SkillInfo struct {
	Name        string      `json:"name"` // the folder's name, which is what a guest gets
	Title       string      `json:"title,omitempty"`
	Description string      `json:"description,omitempty"`
	Roots       []string    `json:"roots"`   // guest folders it's in: .claude/skills, …
	Engines     []string    `json:"engines"` // claude-code, codex
	Files       int         `json:"files"`
	Size        int64       `json:"size"`
	Skipped     []SkillSkip `json:"skipped,omitempty"`
	TooLarge    bool        `json:"too_large,omitempty"`
	RunsCode    []string    `json:"runs_code,omitempty"`
	Error       string      `json:"error,omitempty"`
}

// SkillDir is a skill folder found under a root.
type SkillDir struct {
	Name string
	Root SkillRoot
	Dir  string
}

// FindSkills lists the skill folders under roots: folders (or links to folders) with a SKILL.md
// and a usable name. rox's own skill is left out: rox isn't installed in guests.
func FindSkills(roots []SkillRoot) []SkillDir {
	var out []SkillDir
	for _, r := range roots {
		entries, err := os.ReadDir(r.Dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			dir := filepath.Join(r.Dir, e.Name())
			if skillName.MatchString(e.Name()) && !unsyncedSkills[e.Name()] && sys.IsFile(filepath.Join(dir, "SKILL.md")) {
				out = append(out, SkillDir{Name: e.Name(), Root: r, Dir: dir})
			}
		}
	}
	return out
}

// ListSkills is the inventory of skills under from ("" for this machine's folders): one entry
// per name, with every folder it's in.
func ListSkills(from string) []SkillInfo {
	return ListSkillsIn(SkillRoots(from))
}

// ListSkillsIn is ListSkills for any set of folders, such as a checkout's .claude/skills.
func ListSkillsIn(roots []SkillRoot) []SkillInfo {
	byName := map[string]*SkillInfo{}
	var names []string
	for _, d := range FindSkills(roots) {
		info := byName[d.Name]
		if info == nil {
			info = &SkillInfo{Name: d.Name}
			byName[d.Name] = info
			names = append(names, d.Name)
		}
		info.Roots = append(info.Roots, d.Root.Guest)
		if e := EngineFor(d.Root.Agent); !containsString(info.Engines, e) {
			info.Engines = append(info.Engines, e)
		}
		scan, err := ScanSkill(d.Dir)
		if err != nil {
			info.Error = err.Error()
			continue
		}
		if info.Description == "" {
			if data, err := os.ReadFile(filepath.Join(scan.Dir, "SKILL.md")); err == nil {
				fm := Frontmatter(data)
				info.Title, info.Description = fm["name"], fm["description"]
			}
		}
		// The same name in two folders: the copy with more files (then bytes) is what the listing describes.
		if len(scan.Files) > info.Files || (len(scan.Files) == info.Files && scan.Size >= info.Size) {
			info.Files, info.Size = len(scan.Files), scan.Size
		}
		info.TooLarge = info.TooLarge || scan.TooLarge
		for _, k := range scan.RunsCode {
			if !containsString(info.RunsCode, k) {
				info.RunsCode = append(info.RunsCode, k)
			}
		}
		for _, k := range scan.Skipped {
			if len(info.Roots) > 1 {
				k.Path = d.Root.Guest + "/" + d.Name + "/" + k.Path
			}
			info.Skipped = append(info.Skipped, k)
		}
	}
	sort.Strings(names)
	out := make([]SkillInfo, 0, len(names))
	for _, n := range names {
		sort.Strings(byName[n].Engines)
		out = append(out, *byName[n])
	}
	return out
}

// SkillChoice narrows the skills a sync copies. The zero value is every skill in this machine's
// folders, as rix has always synced.
type SkillChoice struct {
	// Only, when not nil, names the only skills to copy; an empty list copies none.
	Only *[]string
	// From is a folder laid out like a home to read skills from instead of this machine's.
	From string
}

func (c SkillChoice) allows(name string) bool { return c.Only == nil || containsString(*c.Only, name) }

// skillsFor maps each guest path an agent's skills go to (.claude/skills/NAME) to its folder here.
func (c SkillChoice) skillsFor(agent string) map[string]string {
	skills := map[string]string{}
	var roots []SkillRoot
	for _, r := range SkillRoots(c.From) {
		if r.Agent == agent {
			roots = append(roots, r)
		}
	}
	for _, d := range FindSkills(roots) {
		if c.allows(d.Name) {
			skills[d.Root.Guest+"/"+d.Name] = d.Dir
		}
	}
	return skills
}

// WriteSkillsArchive writes a tar of the named skills under from ("" for this machine's), each
// at its guest path (.claude/skills/NAME/…), with the hardening rules applied: it's what the
// vault host sends a pack member. It returns warnings for what it left out.
func WriteSkillsArchive(w io.Writer, from string, names []string) ([]string, error) {
	tw := tar.NewWriter(w)
	var warnings []string
	for _, d := range FindSkills(SkillRoots(from)) {
		if !containsString(names, d.Name) {
			continue
		}
		ws, err := writeSkill(tw, d.Root.Guest+"/"+d.Name, d.Dir)
		if err != nil {
			return warnings, err
		}
		warnings = append(warnings, ws...)
	}
	return warnings, tw.Close()
}

// writeSkill adds one skill folder to an archive at target, and says what it left out.
func writeSkill(tw *tar.Writer, target, dir string) ([]string, error) {
	scan, warn := scanForCopy(path.Base(target), dir)
	if scan == nil {
		return []string{warn}, nil
	}
	return writeScan(tw, target, scan)
}

// scanForCopy scans a skill about to be copied, or says why none of it is.
func scanForCopy(name, dir string) (*SkillScan, string) {
	scan, err := ScanSkill(dir)
	if err != nil {
		return nil, fmt.Sprintf("Could not read the %s skill (%v), so guests don't get it", name, err)
	}
	if scan.TooLarge {
		return nil, fmt.Sprintf("The %s skill is over %d MB or %d files, so guests don't get it", name, MaxSkillBytes>>20, MaxSkillFiles)
	}
	return scan, ""
}

// writeScan adds a scanned skill's files to an archive at target, and says what it left out.
func writeScan(tw *tar.Writer, target string, scan *SkillScan) ([]string, error) {
	name := path.Base(target)
	var warnings []string
	for _, k := range scan.Skipped {
		switch k.Why {
		case "secret":
			warnings = append(warnings, fmt.Sprintf("Secret found: %s/%s looks like %s, so it's never copied (the rest of the skill is)", name, k.Path, k.What))
		case "link":
			warnings = append(warnings, fmt.Sprintf("Left out %s/%s: it links out of the skill's folder", name, k.Path))
		}
	}
	if err := tw.WriteHeader(&tar.Header{Name: target + "/", Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
		return warnings, err
	}
	dirs := map[string]bool{}
	for _, f := range scan.Files {
		for d := path.Dir(f.Rel); d != "." && !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	for _, d := range sortedSet(dirs) {
		if err := tw.WriteHeader(&tar.Header{Name: target + "/" + d + "/", Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
			return warnings, err
		}
	}
	for _, f := range scan.Files {
		data, err := os.ReadFile(f.Path)
		if err != nil {
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: target + "/" + f.Rel, Size: int64(len(data)), Mode: int64(f.Mode), Typeflag: tar.TypeReg}); err != nil {
			return warnings, err
		}
		if _, err := tw.Write(data); err != nil {
			return warnings, err
		}
	}
	return warnings, nil
}

// ExtractSkillsArchive unpacks a WriteSkillsArchive tar into dir, a folder laid out like a home.
// It accepts only folders and regular files under the three skills folders, with no "..", and
// no more than MaxSkillBytes per skill.
func ExtractSkillsArchive(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	sizes := map[string]int64{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(h.Name, "/")
		parts := strings.Split(name, "/")
		if path.IsAbs(name) || path.Clean(name) != name || len(parts) < 3 || !safeSyncedPath(name) ||
			parts[1] != "skills" || !skillName.MatchString(parts[2]) {
			return fmt.Errorf("the skills archive has an unexpected entry %q", h.Name)
		}
		dest := filepath.Join(dir, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			skill := strings.Join(parts[:3], "/")
			sizes[skill] += h.Size
			if sizes[skill] > MaxSkillBytes {
				return fmt.Errorf("the skills archive's %s is over %d MB", parts[2], MaxSkillBytes>>20)
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fs.FileMode(h.Mode).Perm()&0o755|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, io.LimitReader(tr, MaxSkillBytes+1))
			f.Close()
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("the skills archive has an entry that isn't a file or folder: %q", h.Name)
		}
	}
}

// skillChoice is the choice a guest was launched or last applied with.
func (s *GuestState) skillChoice() SkillChoice {
	c := SkillChoice{From: s.SkillsFrom}
	if s.SkillsChosen {
		only := append([]string{}, s.Skills...)
		c.Only = &only
	}
	return c
}

// rememberSkills records a guest's skill choice, for its syncs from now on.
func rememberSkills(guest string, only *[]string, from string) error {
	if only != nil {
		for _, n := range *only {
			if !skillName.MatchString(n) {
				return fmt.Errorf("%q isn't a skill name", n)
			}
		}
	}
	if from != "" && !filepath.IsAbs(from) {
		return fmt.Errorf("--skills-from needs an absolute path, not %s", from)
	}
	state, err := loadState(guest)
	if err != nil {
		return err
	}
	state.SkillsChosen, state.Skills, state.SkillsFrom = only != nil, nil, from
	if only != nil {
		state.Skills = append([]string{}, *only...)
		sort.Strings(state.Skills)
	}
	return saveState(guest, state)
}

// ParseSkillList reads a --skills value: a comma list of names; "" or "none" is none.
func ParseSkillList(v string) ([]string, error) {
	out := []string{}
	for _, n := range strings.Split(v, ",") {
		n = strings.TrimSpace(n)
		if n == "" || n == "none" {
			continue
		}
		if !skillName.MatchString(n) {
			return nil, fmt.Errorf("%q isn't a skill name", n)
		}
		if !containsString(out, n) {
			out = append(out, n)
		}
	}
	return out, nil
}
