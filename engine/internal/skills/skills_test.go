package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func writeSkill(t *testing.T, root, dir, body string) string {
	t.Helper()
	path := filepath.Join(root, dir, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func skillDoc(name, description, extra, body string) string {
	var b strings.Builder
	b.WriteString("---\nname: " + name + "\ndescription: " + description + "\n")
	if extra != "" {
		b.WriteString(extra + "\n")
	}
	b.WriteString("---\n" + body)
	return b.String()
}

func names(c Catalog) []string {
	out := make([]string, 0, len(c.Skills))
	for _, s := range c.Skills {
		out = append(out, s.Name)
	}
	return out
}

func TestScanPrecedenceAcrossRoots(t *testing.T) {
	project := t.TempDir()
	data := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(project, ".agents", "skills"), "shared", skillDoc("shared", "from project agents", "", "project body"))
	writeSkill(t, filepath.Join(project, ".claude", "skills"), "shared", skillDoc("shared", "from project claude", "", "claude body"))
	writeSkill(t, filepath.Join(project, ".claude", "skills"), "claude-only", skillDoc("claude-only", "claude directory skill", "", "body"))
	writeSkill(t, filepath.Join(data, "skills"), "shared", skillDoc("shared", "from data", "", "data body"))
	writeSkill(t, filepath.Join(data, "skills"), "data-skill", skillDoc("data-skill", "data skill", "", "body"))
	writeSkill(t, filepath.Join(home, ".agents", "skills"), "shared", skillDoc("shared", "from user", "", "user body"))
	writeSkill(t, filepath.Join(home, ".agents", "skills"), "user-skill", skillDoc("user-skill", "user skill", "", "body"))

	cat := Scan(Options{ProjectRoot: project, DataDir: data, UserHome: home})
	if got, want := names(cat), []string{"data-skill", "shared", "user-skill", "claude-only"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("skills = %v, want %v", got, want)
	}
	byName := map[string]Skill{}
	for _, s := range cat.Skills {
		byName[s.Name] = s
	}
	if byName["shared"].Source != SourceData || byName["shared"].Description != "from data" || byName["shared"].Body != "data body" {
		t.Fatalf("data precedence failed: %+v", byName["shared"])
	}
	if !byName["shared"].Approved || byName["shared"].ApprovalRequired {
		t.Fatalf("data skill must be approved without explicit approval: %+v", byName["shared"])
	}
	if byName["claude-only"].Source != SourceProject || byName["data-skill"].Source != SourceData || byName["user-skill"].Source != SourceUser {
		t.Fatalf("unexpected sources: %+v", byName)
	}
	if !byName["claude-only"].ApprovalRequired || byName["claude-only"].Approved {
		t.Fatalf("project skill must require approval by default: %+v", byName["claude-only"])
	}
	// Shadowed duplicates must produce diagnostics without dropping the winner.
	diags := 0
	for _, d := range cat.Diagnostics {
		if strings.Contains(d.Message, "shadowed") {
			diags++
		}
	}
	if diags != 3 {
		t.Fatalf("shadow diagnostics = %d, want 3: %+v", diags, cat.Diagnostics)
	}
}

func TestScanSkipsInvalidAndEscapingEntries(t *testing.T) {
	project := t.TempDir()
	root := filepath.Join(project, ".agents", "skills")
	writeSkill(t, root, "good", skillDoc("good", "valid skill", "", "body"))
	writeSkill(t, root, "bad-yaml", "---\nname bad\ndescription: nope\n---\nbody")
	writeSkill(t, root, "missing-desc", "---\nname: missing-desc\n---\nbody")
	writeSkill(t, root, "wrong-dir", skillDoc("other-name", "mismatch", "", "body"))
	writeSkill(t, root, "upper", skillDoc("Upper", "uppercase name", "", "body"))
	if err := os.WriteFile(filepath.Join(root, "not-dir"), []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	oversized := filepath.Join(root, "oversized", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(oversized), 0o700); err != nil {
		t.Fatal(err)
	}
	big := skillDoc("oversized", "too big", "", strings.Repeat("a", MaxSkillBytes+10))
	if err := os.WriteFile(oversized, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}

	cat := Scan(Options{ProjectRoot: project})
	if got := names(cat); len(got) != 1 || got[0] != "good" {
		t.Fatalf("skills = %v, want only good", got)
	}
	if len(cat.Diagnostics) < 5 {
		t.Fatalf("expected diagnostics for every skipped entry, got %+v", cat.Diagnostics)
	}
}

func TestScanRejectsSymlinkEscapingRoot(t *testing.T) {
	project := t.TempDir()
	root := filepath.Join(project, ".agents", "skills")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, root, "good", skillDoc("good", "valid skill", "", "body"))
	outside := t.TempDir()
	writeSkill(t, outside, "escaped", skillDoc("escaped", "outside root", "", "secret"))
	if err := os.Symlink(filepath.Join(outside, "escaped"), filepath.Join(root, "escaped")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cat := Scan(Options{ProjectRoot: project})
	if got := names(cat); len(got) != 1 || got[0] != "good" {
		t.Fatalf("symlink escaping root was accepted: %v", got)
	}
	foundDiag := false
	for _, d := range cat.Diagnostics {
		if strings.Contains(d.Message, "outside its discovery root") {
			foundDiag = true
		}
	}
	if !foundDiag {
		t.Fatalf("missing escape diagnostic: %+v", cat.Diagnostics)
	}
}

func TestFrontmatterFeaturesAndDisabledFlags(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".agents", "skills")
	writeSkill(t, root, "folded", "---\nname: folded\ndescription: >\n  Folded description\n  over two lines\nuser-invocable: false\n---\n\n# Title\nbody\n")
	writeSkill(t, root, "quoted", "---\nname: \"quoted\"\ndescription: 'It''s quoted'\nuserInvocationOnly: false\n---\nbody")
	writeSkill(t, root, "block", "---\nname: block\ndescription: literal\nlicense: MIT\nmetadata:\n  author: someone\n---\nline one\nline two\n")

	cat := Scan(Options{UserHome: home, Disabled: []string{"BLOCK", "block", "missing", ""}})
	byName := map[string]Skill{}
	for _, s := range cat.Skills {
		byName[s.Name] = s
	}
	if byName["folded"].Description != "Folded description over two lines" || byName["folded"].UserInvocable {
		t.Fatalf("folded skill parsed incorrectly: %+v", byName["folded"])
	}
	if byName["folded"].Body != "# Title\nbody\n" {
		t.Fatalf("folded body = %q", byName["folded"].Body)
	}
	if byName["quoted"].Description != "It's quoted" || byName["quoted"].UserInvocable {
		t.Fatalf("quoted skill parsed incorrectly: %+v", byName["quoted"])
	}
	if !byName["block"].Disabled || byName["block"].Body != "line one\nline two\n" {
		t.Fatalf("block skill parsed incorrectly: %+v", byName["block"])
	}
	summaries := cat.Summaries()
	if len(summaries) != 3 || summaries[0].Source != SourceUser || summaries[0].Path == "" {
		t.Fatalf("summaries = %+v", summaries)
	}
	for _, s := range summaries {
		if s.Name == "block" && !s.Disabled {
			t.Fatalf("disabled flag not applied to summary: %+v", s)
		}
		if s.Name != "block" && s.Disabled {
			t.Fatalf("unexpected disabled flag: %+v", s)
		}
	}

	// Disabled skills never resolve from mentions even if named explicitly.
	mentioned := cat.Mentioned("use $folded and $block and $quoted and $missing")
	if len(mentioned) != 0 {
		t.Fatalf("non-invocable/disabled skills resolved: %+v", mentioned)
	}
	mentionCatalog := Scan(Options{UserHome: home})
	resolved := mentionCatalog.Mentioned("$block and $folded and $quoted and $unknown")
	if len(resolved) != 1 || resolved[0].Name != "block" {
		t.Fatalf("only user-invocable skills should resolve, got %+v", resolved)
	}
	writeSkill(t, root, "spoken", skillDoc("spoken", "invocable", "", "body"))
	reloaded := Scan(Options{UserHome: home})
	if got := reloaded.Mentioned("$spoken $block"); len(got) != 2 || got[0].Name != "spoken" || got[1].Name != "block" {
		t.Fatalf("mention order/content = %+v", got)
	}
}

func TestProjectSkillsRequireHashBoundApproval(t *testing.T) {
	project := t.TempDir()
	data := t.TempDir()
	path := writeSkill(t, filepath.Join(project, ".agents", "skills"), "repo-skill", skillDoc("repo-skill", "repo skill", "", "repo body"))
	// Same-name data skill must win over the untrusted repository skill.
	writeSkill(t, filepath.Join(data, "skills"), "repo-skill", skillDoc("repo-skill", "data skill", "", "data body"))

	cat := Scan(Options{ProjectRoot: project, DataDir: data})
	byName := map[string]Skill{}
	for _, s := range cat.Skills {
		byName[s.Name] = s
	}
	if byName["repo-skill"].Source != SourceData {
		t.Fatalf("project skill shadowed data skill: %+v", byName["repo-skill"])
	}
	if got := cat.Mentioned("$repo-skill"); len(got) != 1 || got[0].Source != SourceData {
		t.Fatalf("data skill not resolved: %+v", got)
	}

	// Without the data skill the project skill is listed but unapproved and
	// never injected from a mention.
	projectOnly := Scan(Options{ProjectRoot: project})
	if len(projectOnly.Skills) != 1 {
		t.Fatalf("project skills = %+v", projectOnly.Skills)
	}
	skill := projectOnly.Skills[0]
	if skill.Source != SourceProject || !skill.ApprovalRequired || skill.Approved || len(skill.Hash) != 64 {
		t.Fatalf("unapproved project skill = %+v", skill)
	}
	if got := projectOnly.Mentioned("use $repo-skill"); len(got) != 0 {
		t.Fatalf("unapproved project skill resolved from mention: %+v", got)
	}
	if prefix := BuildPromptPrefix(projectOnly.Skills); prefix != "" {
		t.Fatalf("unapproved project skill built prompt: %q", prefix)
	}

	// Approval binds to the exact content hash.
	approved := Scan(Options{ProjectRoot: project, ApprovedSkills: map[string]string{"repo-skill": skill.Hash}})
	if got := approved.Skills[0]; !got.Approved || !got.ApprovalRequired {
		t.Fatalf("approved project skill = %+v", got)
	}
	if got := approved.Mentioned("use $repo-skill"); len(got) != 1 || got[0].Source != SourceProject {
		t.Fatalf("approved project skill not resolved: %+v", got)
	}
	if prefix := BuildPromptPrefix(approved.Skills); !strings.Contains(prefix, "BEGIN SKILL: repo-skill") || !strings.Contains(prefix, "source: project") {
		t.Fatalf("approved project skill prompt = %q", prefix)
	}

	// Editing SKILL.md changes the hash and invalidates the old approval.
	updated := skillDoc("repo-skill", "repo skill", "", "changed body")
	if err := os.WriteFile(path, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	changed := Scan(Options{ProjectRoot: project, ApprovedSkills: map[string]string{"repo-skill": skill.Hash}})
	if changed.Skills[0].Hash == skill.Hash || changed.Skills[0].Approved {
		t.Fatalf("stale approval survived content change: %+v", changed.Skills[0])
	}
	if got := changed.Mentioned("$repo-skill"); len(got) != 0 {
		t.Fatalf("stale approval injected changed project skill: %+v", got)
	}
	reapproved := Scan(Options{ProjectRoot: project, ApprovedSkills: map[string]string{"repo-skill": changed.Skills[0].Hash}})
	if !reapproved.Skills[0].Approved {
		t.Fatalf("fresh hash approval rejected: %+v", reapproved.Skills[0])
	}
}

func TestDisabledByScope(t *testing.T) {
	data := t.TempDir()
	root := filepath.Join(data, "skills")
	for _, name := range []string{"env-off", "project-off", "both-off", "clean"} {
		writeSkill(t, root, name, skillDoc(name, "desc", "", "body"))
	}
	cat := Scan(Options{
		DataDir:             data,
		EnvironmentDisabled: []string{"ENV-OFF", "both-off"},
		ProjectDisabled:     []string{"project-off", "both-off"},
	})
	byName := map[string]Skill{}
	for _, s := range cat.Skills {
		byName[s.Name] = s
	}
	for name, want := range map[string]string{
		"env-off": "environment", "project-off": "project", "both-off": "both", "clean": "",
	} {
		s := byName[name]
		if s.DisabledBy != want || s.Disabled != (want != "") {
			t.Fatalf("%s: disabled_by=%q disabled=%v, want %q", name, s.DisabledBy, s.Disabled, want)
		}
	}
}

func TestDisabledSetIsSubtractiveUnion(t *testing.T) {
	got := DisabledSet([]string{"Alpha", "beta", "alpha"}, []string{"beta", " gamma ", ""})
	if strings.Join(got, ",") != "alpha,beta,gamma" {
		t.Fatalf("DisabledSet = %v", got)
	}
}

func TestParseMentionTokensSkipsCurrencyAndUppercase(t *testing.T) {
	text := "costs $5 or $10k or $100.00; $HOME stays; use $go-test, $review. then $go-test again; ($paren) and $UPPER and $under_score and $bad_!"
	got := ParseMentionTokens(text)
	if strings.Join(got, ",") != "go-test,review" {
		t.Fatalf("tokens = %v, want [go-test review]", got)
	}
	for _, token := range got {
		if token == "5" || token == "10k" || token == "100" || token == "HOME" {
			t.Fatalf("currency/env token parsed as skill: %q", token)
		}
	}
}

func TestBuildPromptPrefixBoundedAndDemarcated(t *testing.T) {
	skills := []Skill{
		{Name: "alpha", Description: "First skill", Source: SourceData, UserInvocable: true, Body: "# Intro\nbody alpha\n## Details\nmore"},
		{Name: "hidden", Description: "Disabled", Source: SourceData, Disabled: true, Body: "should not appear"},
	}
	prefix := BuildPromptPrefix(skills)
	if !strings.HasPrefix(prefix, "<agenthub-skills>") || !strings.HasSuffix(prefix, "</agenthub-skills>") {
		t.Fatalf("missing demarcation: %q", prefix)
	}
	if !strings.Contains(prefix, "BEGIN SKILL: alpha") || !strings.Contains(prefix, "body alpha") || strings.Contains(prefix, "should not appear") {
		t.Fatalf("unexpected prompt contents: %q", prefix)
	}
	if !strings.Contains(prefix, "untrusted") {
		t.Fatalf("prompt does not label skill content untrusted: %q", prefix)
	}

	huge := strings.Repeat("# Section\n"+strings.Repeat("x", 200)+"\n", 200)
	one := BuildPromptPrefix([]Skill{{Name: "huge", Description: "huge", Source: SourceProject, UserInvocable: true, Body: huge}})
	if len(one) > maxSkillPromptSize+1024 {
		t.Fatalf("single skill prompt exceeded bound: %d bytes", len(one))
	}
	if !strings.Contains(one, "truncated") || !utf8.ValidString(one) {
		t.Fatalf("truncated prompt missing marker or invalid utf8")
	}

	var many []Skill
	for i := 0; i < 8; i++ {
		many = append(many, Skill{
			Name: "skill-" + string(rune('a'+i)), Description: "many", Source: SourceData, UserInvocable: true,
			Body: strings.Repeat("# Heading\n"+strings.Repeat("y", 400)+"\n", 80),
		})
	}
	all := BuildPromptPrefix(many)
	if len(all) > maxTurnPromptSize {
		t.Fatalf("turn prompt exceeded %d bytes: %d", maxTurnPromptSize, len(all))
	}
	if !strings.HasSuffix(all, "</agenthub-skills>") {
		t.Fatalf("turn prompt lost closing marker")
	}
	if empty := BuildPromptPrefix(nil); empty != "" {
		t.Fatalf("empty selection produced prompt: %q", empty)
	}
}
