// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package checks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/repo"
)

const header = "// Copyright 2026 Example. Licensed under the Apache License, Version 2.0.\n"

func mechanical(id string, check aspis.Check, scope aspis.Scope) (r aspis.Rule) {
	r = aspis.Rule{ID: id, Title: id, Tier: aspis.TierTaste, Kind: aspis.KindMechanical, Rationale: "test", Scope: scope, Check: &check}
	return r
}

// run stages files into a fresh repository and judges them under rule. The gate's own files,
// .aspis.yaml and the exceptions file, are committed rather than staged, since the gate reads
// them from HEAD and would refuse them anywhere else.
func run(t *testing.T, rule aspis.Rule, files map[string]string, message string) (rep Report) {
	t.Helper()
	staged := map[string]string{}
	gate := map[string]string{}
	for name, content := range files {
		if name == repo.ConfigFile || name == repo.ExceptionsFile {
			gate[name] = content
			continue
		}
		staged[name] = content
	}
	root := repo.StageFiles(t, staged)
	for name, content := range gate {
		repo.CommitConfig(t, root, name, content)
	}
	msg := ""
	if message != "" {
		msg = repo.MessageFile(t, message)
	}
	chg := repo.MustLoad(t, root, msg)
	var err error
	rep, err = DefaultRegistry().Run(context.Background(), aspis.RuleSet{Version: 1, Rules: []aspis.Rule{rule}}, &chg, time.Now())
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	return rep
}

func TestRegexForbid(t *testing.T) {
	t.Parallel()

	rule := mechanical("R", aspis.Check{Type: "regex-forbid", Patterns: []string{`@latest\b`}, AllowMarker: "aspis:allow R"}, aspis.Scope{Paths: []string{"**/Makefile"}})
	rep := run(t, rule, map[string]string{
		"Makefile":  "deps:\n\tgo install x@latest\n\tgo install y@latest # aspis:allow R\n",
		"README.md": "go install z@latest\n",
		"bin/blob":  "\x00\x01@latest",
	}, "")
	if len(rep.Findings) != 1 {
		t.Fatalf("expected exactly one finding, got %+v", rep.Findings)
	}
	f := rep.Findings[0]
	if f.Path != "Makefile" || f.Line != 2 || f.Rule != "R" || !strings.Contains(f.Reproduction, "grep") {
		t.Fatalf("unexpected finding %+v", f)
	}
}

func TestRegexForbidPatternsFromFile(t *testing.T) {
	t.Parallel()

	list := filepath.Join(t.TempDir(), "terms.txt")
	err := os.WriteFile(list, []byte("# comment\n\nAcmeCorp\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	rule := mechanical("P", aspis.Check{Type: "regex-forbid", PatternsFrom: list}, aspis.Scope{})
	rep := run(t, rule, map[string]string{"notes.md": "we met AcmeCorp today\n"}, "")
	if len(rep.Findings) != 1 {
		t.Fatalf("expected one finding from the mounted list, got %+v", rep.Findings)
	}
}

func TestPathForbid(t *testing.T) {
	t.Parallel()

	rule := mechanical("H", aspis.Check{Type: "path-forbid", Paths: []string{"hack/**"}}, aspis.Scope{})
	rep := run(t, rule, map[string]string{"hack/x.sh": "x", "scripts/x.sh": "x"}, "")
	if len(rep.Findings) != 1 || rep.Findings[0].Path != "hack/x.sh" {
		t.Fatalf("expected a finding for hack/x.sh only, got %+v", rep.Findings)
	}
}

func TestFileHeader(t *testing.T) {
	t.Parallel()

	rule := mechanical("L", aspis.Check{Type: "file-header", Pattern: `^// Copyright .* Apache License`}, aspis.Scope{Paths: []string{"**/*.go"}})
	rep := run(t, rule, map[string]string{"ok.go": header + "package x\n", "bad.go": "package x\n"}, "")
	if len(rep.Findings) != 1 || rep.Findings[0].Path != "bad.go" || rep.Findings[0].Line != 1 {
		t.Fatalf("expected a finding for bad.go line 1, got %+v", rep.Findings)
	}
}

func TestPairedChange(t *testing.T) {
	t.Parallel()

	rule := mechanical("T", aspis.Check{Type: "paired-change", Requires: []string{"**/*_test.go"}},
		aspis.Scope{Paths: []string{"**/*.go"}, Exclude: []string{"**/*_test.go"}})

	unpaired := run(t, rule, map[string]string{"a.go": "package a\n"}, "")
	if len(unpaired.Findings) != 1 {
		t.Fatalf("expected a finding for code without tests, got %+v", unpaired.Findings)
	}
	paired := run(t, rule, map[string]string{"a.go": "package a\n", "a_test.go": "package a\n"}, "")
	if len(paired.Findings) != 0 {
		t.Fatalf("expected no finding when tests accompany code, got %+v", paired.Findings)
	}
	docsOnly := run(t, rule, map[string]string{"README.md": "x\n"}, "")
	if len(docsOnly.Findings) != 0 {
		t.Fatalf("expected no finding when no code changed, got %+v", docsOnly.Findings)
	}
}

func TestTermFrequency(t *testing.T) {
	t.Parallel()

	rule := mechanical("C", aspis.Check{Type: "term-frequency", Terms: []aspis.TermLimit{{Term: "load-bearing", Max: 0}, {Term: "seam", Max: 1}}}, aspis.Scope{Paths: []string{"**/*.md"}})
	rep := run(t, rule, map[string]string{"post.md": "A Load-Bearing wall. A seam. Another seam.\n", "fine.md": "one seam\n"}, "")
	if len(rep.Findings) != 2 {
		t.Fatalf("expected two findings on post.md, got %+v", rep.Findings)
	}
}

func TestMarkdownHeadings(t *testing.T) {
	t.Parallel()

	rule := mechanical("M", aspis.Check{Type: "markdown-headings-title-case"}, aspis.Scope{Paths: []string{"**/*.md"}})
	content := strings.Join([]string{
		"# Good Title With a Minor Word",
		"## Bad heading here",
		"## Configuring `make lint` and v2.16.0",
		"```",
		"# not a heading inside a fence",
		"```",
		"### The Change Matches the Request",
		"",
	}, "\n")
	rep := run(t, rule, map[string]string{"doc.md": content}, "")
	if len(rep.Findings) != 1 || rep.Findings[0].Line != 2 {
		t.Fatalf("expected exactly one finding on line 2, got %+v", rep.Findings)
	}
}

func TestCommitChecks(t *testing.T) {
	t.Parallel()

	subject := mechanical("S", aspis.Check{Type: "commit-subject", Pattern: `^(feat|fix)(\([a-z]+\))?: [a-z].+$`}, aspis.Scope{Commit: true})
	forbidden := mechanical("F", aspis.Check{Type: "commit-trailer-forbidden", Patterns: []string{`^Co-Authored-By:.*Claude`}}, aspis.Scope{Commit: true})
	required := mechanical("Q", aspis.Check{Type: "commit-trailer-required", Pattern: `^Signed-off-by: .+ <.+@.+>$`}, aspis.Scope{Commit: true})
	files := map[string]string{"a.txt": "a\n"}

	good := "feat(core): add the thing\n\nBody.\n\nSigned-off-by: A B <a@b.c>\n"
	for _, r := range []aspis.Rule{subject, forbidden, required} {
		rep := run(t, r, files, good)
		if len(rep.Findings) != 0 {
			t.Errorf("rule %s: expected the good message to pass, got %+v", r.ID, rep.Findings)
		}
	}

	bad := "Add The Thing\n\nCo-Authored-By: Claude <noreply@anthropic.com>\n"
	for _, r := range []aspis.Rule{subject, forbidden, required} {
		rep := run(t, r, files, bad)
		if len(rep.Findings) != 1 {
			t.Errorf("rule %s: expected one finding on the bad message, got %+v", r.ID, rep.Findings)
		}
	}

	rep := run(t, subject, files, "")
	if len(rep.Findings) != 0 {
		t.Errorf("expected commit rules to be silent without a message, got %+v", rep.Findings)
	}
}

func TestExceptionsWaiveFindings(t *testing.T) {
	t.Parallel()

	rule := mechanical("H", aspis.Check{Type: "path-forbid", Paths: []string{"hack/**"}}, aspis.Scope{})
	rep := run(t, rule, map[string]string{
		"hack/x.sh":              "x",
		".aspis/exceptions.yaml": "exceptions:\n  - rule: H\n    path: hack/**\n    reason: upstream scaffolding\n",
	}, "")
	if len(rep.Findings) != 0 || len(rep.Waived) != 1 {
		t.Fatalf("expected the finding to be waived, got %+v", rep)
	}
	if !strings.Contains(rep.Waived[0].Message, "upstream scaffolding") {
		t.Fatalf("expected the waiver reason in the message, got %q", rep.Waived[0].Message)
	}
}

func TestRunReportsUnknownCheckAndSkipsReaders(t *testing.T) {
	t.Parallel()

	root := repo.StageFiles(t, map[string]string{"a.txt": "a\n"})
	chg := repo.MustLoad(t, root, "")
	reader := aspis.Rule{ID: "R", Title: "r", Tier: aspis.TierTaste, Kind: aspis.KindReader, Rationale: "x", Guidance: "look"}
	rep, err := DefaultRegistry().Run(context.Background(), aspis.RuleSet{Version: 1, Rules: []aspis.Rule{reader}}, &chg, time.Now())
	if err != nil || len(rep.Skipped) != 1 {
		t.Fatalf("expected the reader rule to be skipped, got %+v %v", rep, err)
	}

	unknown := mechanical("U", aspis.Check{Type: "no-such-check"}, aspis.Scope{})
	_, err = DefaultRegistry().Run(context.Background(), aspis.RuleSet{Version: 1, Rules: []aspis.Rule{unknown}}, &chg, time.Now())
	if !errors.Is(err, ErrUnknownCheck) {
		t.Fatalf("expected ErrUnknownCheck, got %v", err)
	}
}

func TestFindingString(t *testing.T) {
	t.Parallel()

	f := Finding{Rule: "X", Title: "t", Path: "a.go", Line: 3, Message: "m", Reproduction: "r"}
	if got := f.String(); !strings.HasPrefix(got, "a.go:3: X (t): m") || !strings.Contains(got, "reproduce: r") {
		t.Fatalf("unexpected rendering %q", got)
	}
	c := Finding{Rule: "X", Title: "t", Message: "m", Reproduction: "r"}
	if got := c.String(); !strings.HasPrefix(got, "commit: X") {
		t.Fatalf("unexpected rendering for a commit finding %q", got)
	}
}

func TestRepoChecks(t *testing.T) {
	t.Parallel()

	defaults := []repo.Command{{Name: "lint", Run: "make lint"}, {Name: "test", Run: "make test"}}
	rule := mechanical("O", aspis.Check{Type: "repo-checks", Default: defaults}, aspis.Scope{})

	passing := run(t, rule, map[string]string{"Makefile": "lint:\n\t@true\ntest:\n\t@true\n"}, "")
	if len(passing.Findings) != 0 {
		t.Fatalf("expected the Makefile default to pass, got %+v", passing.Findings)
	}
	failing := run(t, rule, map[string]string{"Makefile": "lint:\n\t@echo broken; false\ntest:\n\t@true\n"}, "")
	if len(failing.Findings) != 1 || failing.Findings[0].Reproduction != "make lint" {
		t.Fatalf("expected one finding reproduced by make lint, got %+v", failing.Findings)
	}
	configured := run(t, rule, map[string]string{
		".aspis.yaml": "checks:\n  - name: first\n    run: true\n  - name: second\n    run: echo configured && false\n",
	}, "")
	if len(configured.Findings) != 1 || configured.Findings[0].Reproduction != "echo configured && false" || configured.Findings[0].Path != repo.ConfigFile {
		t.Fatalf("expected the configured command to be the finding, got %+v", configured.Findings)
	}
	overMakefile := run(t, rule, map[string]string{".aspis.yaml": "checks:\n  - name: ok\n    run: true\n", "Makefile": "lint:\n\t@false\n"}, "")
	if len(overMakefile.Findings) != 0 {
		t.Fatalf("expected configured checks to replace the Makefile default, got %+v", overMakefile.Findings)
	}
	none := run(t, rule, map[string]string{"README.md": "no oracle\n"}, "")
	if len(none.Findings) != 1 || !strings.Contains(none.Findings[0].Message, "declares no checks") {
		t.Fatalf("expected a repository with no oracle to be refused, got %+v", none.Findings)
	}
}

func TestSetExcludeAppliesToEveryRule(t *testing.T) {
	t.Parallel()

	rule := mechanical("V", aspis.Check{Type: "regex-forbid", Patterns: []string{`forbidden`}}, aspis.Scope{})
	set := aspis.RuleSet{Version: 1, Exclude: []string{"vendor/**"}, Rules: []aspis.Rule{rule}}
	root := repo.StageFiles(t, map[string]string{"vendor/x/x.go": "forbidden\n", "pkg/y.go": "forbidden\n"})
	chg := repo.MustLoad(t, root, "")
	rep, err := DefaultRegistry().Run(context.Background(), set, &chg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Findings) != 1 || rep.Findings[0].Path != "pkg/y.go" {
		t.Fatalf("expected the vendored file to be excluded and pkg/y.go flagged, got %+v", rep.Findings)
	}
}

func TestTreeRequires(t *testing.T) {
	t.Parallel()

	rule := mechanical("CI", aspis.Check{
		Type:     "tree-requires",
		Paths:    []string{".github/workflows/*.yml", ".github/workflows/*.yaml"},
		Patterns: []string{`make lint`, `make test`},
	}, aspis.Scope{})

	absent := run(t, rule, map[string]string{"Makefile": "lint:\n\t@true\n"}, "")
	if len(absent.Findings) != 1 || !strings.Contains(absent.Findings[0].Message, "no file") {
		t.Fatalf("expected a finding when no workflow exists, got %+v", absent.Findings)
	}
	partial := run(t, rule, map[string]string{".github/workflows/ci.yml": "steps:\n  - run: make lint\n"}, "")
	if len(partial.Findings) != 1 || !strings.Contains(partial.Findings[0].Message, `"make test"`) {
		t.Fatalf("expected the missing pattern to be the finding, got %+v", partial.Findings)
	}
	split := run(t, rule, map[string]string{
		".github/workflows/lint.yml":  "steps:\n  - run: make lint\n",
		".github/workflows/test.yaml": "steps:\n  - run: make test\n",
	}, "")
	if len(split.Findings) != 0 {
		t.Fatalf("expected patterns satisfied across files to pass, got %+v", split.Findings)
	}
}

// withUpstream gives a test repository a committed history and an upstream so merge-base has
// something to resolve.
func withUpstream(t *testing.T, root string) {
	t.Helper()
	ctx := context.Background()
	for _, args := range [][]string{
		{"commit", "-q", "-m", "base"},
		{"branch", "-M", "main"},
		{"remote", "add", "origin", root},
		{"fetch", "-q", "origin"},
		{"branch", "-q", "--set-upstream-to=origin/main"},
	} {
		_, err := repo.Git(ctx, root, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
}

func TestCIStatus(t *testing.T) {
	rule := mechanical("CI", aspis.Check{Type: "ci-status"}, aspis.Scope{})
	cases := []struct {
		name    string
		out     string
		fail    error
		note    string
		finding string
	}{
		{"green is a note", `[{"name":"CI","status":"completed","conclusion":"success"}]`, nil, "CI is success", ""},
		{"red is a note, not a finding", `[{"name":"CI","status":"completed","conclusion":"failure"}]`, nil, "CI is failure", ""},
		{"in progress is a note", `[{"name":"CI","status":"in_progress","conclusion":""}]`, nil, "CI is in_progress", ""},
		{"no runs is a note", `[]`, nil, "no run recorded", ""},
		{"unreadable is a finding", ``, errors.New("gh: not logged in"), "", "cannot be read"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			previous := ghRunner
			ghRunner = func(_ context.Context, _ string, _ ...string) (out []byte, err error) {
				out = []byte(tc.out)
				err = tc.fail
				return out, err
			}
			t.Cleanup(func() { ghRunner = previous })
			root := repo.StageFiles(t, map[string]string{"a.txt": "a\n"})
			withUpstream(t, root)
			repo.WriteUnstaged(t, root, "b.txt", "b\n")
			chg := repo.MustLoad(t, root, "")
			rep, err := DefaultRegistry().Run(context.Background(), aspis.RuleSet{Version: 1, Rules: []aspis.Rule{rule}}, &chg, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if tc.note != "" && (len(rep.Findings) != 0 || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0].Message, tc.note)) {
				t.Fatalf("expected one note containing %q and no finding, got notes %+v findings %+v", tc.note, rep.Notes, rep.Findings)
			}
			if tc.finding != "" && (len(rep.Findings) != 1 || !strings.Contains(rep.Findings[0].Message, tc.finding)) {
				t.Fatalf("expected a finding containing %q, got %+v", tc.finding, rep.Findings)
			}
		})
	}

	t.Run("no upstream is a finding", func(t *testing.T) {
		root := repo.StageFiles(t, map[string]string{"a.txt": "a\n"})
		chg := repo.MustLoad(t, root, "")
		rep, err := DefaultRegistry().Run(context.Background(), aspis.RuleSet{Version: 1, Rules: []aspis.Rule{rule}}, &chg, time.Now())
		if err != nil || len(rep.Findings) != 1 || !strings.Contains(rep.Findings[0].Message, "no upstream") {
			t.Fatalf("expected a no-upstream finding, got %+v %v", rep.Findings, err)
		}
	})
}

func TestPathForbidSeesDeletions(t *testing.T) {
	t.Parallel()

	rule := mechanical("H", aspis.Check{Type: "path-forbid", Paths: []string{"rules/*.yaml"}}, aspis.Scope{})
	root := repo.StageFiles(t, map[string]string{"rules/base.yaml": "version: 1\n", "a.txt": "a\n"})
	_, err := repo.Git(context.Background(), root, "commit", "-q", "-m", "base")
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Git(context.Background(), root, "rm", "-q", "rules/base.yaml")
	if err != nil {
		t.Fatal(err)
	}
	chg := repo.MustLoad(t, root, "")
	rep, err := DefaultRegistry().Run(context.Background(), aspis.RuleSet{Version: 1, Rules: []aspis.Rule{rule}}, &chg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Findings) != 1 || rep.Findings[0].Path != "rules/base.yaml" {
		t.Fatalf("expected the deleted rule file to be a finding, got %+v", rep.Findings)
	}
}

func TestRegexForbidScansTheCommitMessageWhenScoped(t *testing.T) {
	t.Parallel()

	scoped := mechanical("T", aspis.Check{Type: "regex-forbid", Patterns: []string{`AcmeCorp`}}, aspis.Scope{Commit: true, Paths: []string{"**/*.md"}})
	rep := run(t, scoped, map[string]string{"a.txt": "clean\n"}, "feat: met AcmeCorp today\n")
	if len(rep.Findings) != 1 || rep.Findings[0].Path != "commit" || rep.Findings[0].Line != 1 {
		t.Fatalf("expected a finding on the commit message, got %+v", rep.Findings)
	}
	unscoped := mechanical("U", aspis.Check{Type: "regex-forbid", Patterns: []string{`AcmeCorp`}}, aspis.Scope{Paths: []string{"**/*.md"}})
	rep = run(t, unscoped, map[string]string{"a.txt": "clean\n"}, "feat: met AcmeCorp today\n")
	if len(rep.Findings) != 0 {
		t.Fatalf("expected a rule without commit scope to leave the message alone, got %+v", rep.Findings)
	}
}

// TestRegexForbidMessageScanIgnoresTheAllowMarker: the author of the message is the author
// the rule guards against, so a marker in the body waives nothing there, while a marker in a
// file still does.
func TestRegexForbidMessageScanIgnoresTheAllowMarker(t *testing.T) {
	t.Parallel()

	rule := mechanical("T", aspis.Check{Type: "regex-forbid", Patterns: []string{`AcmeCorp`}, AllowMarker: "aspis:allow T"}, aspis.Scope{Commit: true, Paths: []string{"**/*.md"}})
	rep := run(t, rule, map[string]string{"a.md": "AcmeCorp aspis:allow T\n"}, "feat: x\n\nAcmeCorp aspis:allow T\n")
	if len(rep.Findings) != 1 || rep.Findings[0].Path != "commit" || rep.Findings[0].Line != 3 {
		t.Fatalf("expected the marked file to pass and the marked message line to be found, got %+v", rep.Findings)
	}
}

func TestTermFrequencyCountsWholeWords(t *testing.T) {
	t.Parallel()

	rule := mechanical("C", aspis.Check{Type: "term-frequency", Terms: []aspis.TermLimit{{Term: "seam", Max: 1}}}, aspis.Scope{Paths: []string{"**/*.md"}})
	rep := run(t, rule, map[string]string{"post.md": "A seam. Seamless, seams, and seamed do not count.\n"}, "")
	if len(rep.Findings) != 0 {
		t.Fatalf("expected substrings not to count, got %+v", rep.Findings)
	}
	rep = run(t, rule, map[string]string{"post.md": "A seam. Another Seam.\n"}, "")
	if len(rep.Findings) != 1 {
		t.Fatalf("expected two whole-word uses to exceed the limit, got %+v", rep.Findings)
	}
}

// TestTermFrequencyCountsTermsWithNonWordEdges: a term whose first or last character is not a
// word character, such as "C++" or ".NET", must still be counted, or its limit is dead.
func TestTermFrequencyCountsTermsWithNonWordEdges(t *testing.T) {
	t.Parallel()

	cases := []struct {
		term  string
		text  string
		count int
	}{
		{term: "C++", text: "C++ here, c++ there, and C++11 glued to a digit.\n", count: 2},
		{term: ".NET", text: ".NET and .net; dot.NET is glued.\n", count: 2},
		{term: "load-bearing", text: "Load-bearing. load-bearing, load-bearingly\n", count: 2},
	}
	for _, tc := range cases {
		got := countWord(tc.text, tc.term)
		if got != tc.count {
			t.Errorf("countWord(%q, %q) = %d, want %d", tc.text, tc.term, got, tc.count)
		}
	}
	rule := mechanical("C", aspis.Check{Type: "term-frequency", Terms: []aspis.TermLimit{{Term: "C++", Max: 1}}}, aspis.Scope{Paths: []string{"**/*.md"}})
	rep := run(t, rule, map[string]string{"post.md": "C++ once. C++ twice.\n"}, "")
	if len(rep.Findings) != 1 {
		t.Fatalf("expected a term with non-word edges to be counted, got %+v", rep.Findings)
	}
}

// TestRepoChecksRefuseAWorkTreeThatDiffersFromTheIndex: the oracle runs in the work tree and
// the commit lands the index, so they must agree before the oracle's verdict means anything.
func TestRepoChecksRefuseAWorkTreeThatDiffersFromTheIndex(t *testing.T) {
	t.Parallel()

	rule := mechanical("O", aspis.Check{Type: "repo-checks"}, aspis.Scope{})
	root := repo.StageFiles(t, map[string]string{"x.go": "package x // staged, malicious\n"})
	repo.CommitConfig(t, root, repo.ConfigFile, "checks:\n  - name: ok\n    run: \"true\"\n")
	repo.WriteUnstaged(t, root, "x.go", "package x // innocent copy the tests would see\n")
	chg := repo.MustLoad(t, root, "")
	rep, err := DefaultRegistry().Run(context.Background(), aspis.RuleSet{Version: 1, Rules: []aspis.Rule{rule}}, &chg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Findings) != 1 || !strings.Contains(rep.Findings[0].Message, "differs from the index") {
		t.Fatalf("expected the drift to be refused before the oracle ran, got %+v", rep.Findings)
	}
}

// TestRegexForbidScansBinaryContent: a NUL byte does not take a file out of the pattern scan. A
// secret behind a leading NUL, or inside bytes no text tool would call text, is still a finding.
func TestRegexForbidScansBinaryContent(t *testing.T) {
	t.Parallel()

	// The key is assembled at run time so this file does not itself carry one for INV-006 to find.
	key := "AKIA" + "ABCDEFGHIJKLMNOP"
	cases := []struct {
		name    string
		content string
		line    int
	}{
		{name: "leading NUL in a dotenv", content: "\x00AWS_KEY=" + key + "\n", line: 1},
		{name: "NUL on an earlier line", content: "a: 1\n\x00\x00\x00\nkey: " + key + "\n", line: 3},
		{name: "secret among binary bytes", content: "\x89PNG\r\n\x1a\n\x00\x00\xff\xfe" + key + "\x00\x01", line: 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rule := mechanical("T", aspis.Check{Type: "regex-forbid", Patterns: []string{`AKIA[0-9A-Z]{16}`}}, aspis.Scope{Paths: []string{"**"}})
			rep := run(t, rule, map[string]string{"secrets.env": tc.content, "clean.txt": "clean\n"}, "")
			if len(rep.Findings) != 1 || rep.Findings[0].Path != "secrets.env" || rep.Findings[0].Line != tc.line {
				t.Fatalf("expected one finding at secrets.env:%d, got %+v", tc.line, rep.Findings)
			}
			if len(rep.Notes) != 0 {
				t.Fatalf("expected no note in place of a finding, got %+v", rep.Notes)
			}
		})
	}
}

// TestPairedChangeCreditsADeletion: removing an obsolete test beside a change to its code is the
// paired change, not the absence of one.
func TestPairedChangeCreditsADeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	rule := mechanical("T", aspis.Check{Type: "paired-change", Requires: []string{"**/*_test.go"}},
		aspis.Scope{Paths: []string{"**/*.go"}, Exclude: []string{"**/*_test.go"}})
	root := repo.StageFiles(t, map[string]string{"a.go": "package a\n", "a_test.go": "package a\n"})
	_, err := repo.Git(ctx, root, "commit", "-q", "-m", "base")
	if err != nil {
		t.Fatal(err)
	}
	repo.WriteUnstaged(t, root, "a.go", "package a\n\nvar changed = true\n")
	_, err = repo.Git(ctx, root, "add", "a.go")
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Git(ctx, root, "rm", "-q", "a_test.go")
	if err != nil {
		t.Fatal(err)
	}
	chg := repo.MustLoad(t, root, "")
	rep, err := DefaultRegistry().Run(ctx, aspis.RuleSet{Version: 1, Rules: []aspis.Rule{rule}}, &chg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Findings) != 0 {
		t.Fatalf("expected the deleted test to count as the paired change, got %+v", rep.Findings)
	}
}

// TestMarkdownHeadingsTrackFencesAsCommonMarkDoes: tilde fences, a backtick fence inside a tilde
// fence, a longer closing run, and indented code are all skipped; a heading after them is seen.
func TestMarkdownHeadingsTrackFencesAsCommonMarkDoes(t *testing.T) {
	t.Parallel()

	rule := mechanical("M", aspis.Check{Type: "markdown-headings-title-case"}, aspis.Scope{Paths: []string{"**/*.md"}})
	content := strings.Join([]string{
		"# Good Title",
		"~~~sh",
		"# not a heading in a tilde fence",
		"```",
		"# still inside: a backtick run does not close a tilde fence",
		"~~~",
		"````go",
		"# inside a four-backtick fence",
		"```",
		"# still inside: a shorter run does not close it",
		"````",
		"    # indented code is not a heading",
		"\t# nor is tab-indented code",
		"    ```",
		"    # an indented fence-shaped line is code, and opens nothing",
		"```",
		"    ```",
		"# still inside: an indented fence-shaped line closes nothing either",
		"```",
		"## bad heading after the fences",
		"",
	}, "\n")
	rep := run(t, rule, map[string]string{"doc.md": content}, "")
	if len(rep.Findings) != 1 || rep.Findings[0].Line != 20 {
		t.Fatalf("expected exactly one finding on line 20, got %+v", rep.Findings)
	}
}

// encodeUTF16 encodes text as UTF-16 in the given byte order, with or without a byte-order mark.
func encodeUTF16(text string, bigEndian bool, mark bool) (encoded string) {
	var out []byte
	if mark && bigEndian {
		out = append(out, 0xfe, 0xff)
	}
	if mark && !bigEndian {
		out = append(out, 0xff, 0xfe)
	}
	for _, r := range text {
		if bigEndian {
			out = append(out, 0, byte(r))
			continue
		}
		out = append(out, byte(r), 0)
	}
	encoded = string(out)
	return encoded
}

// TestRegexForbidDecodesUTF16Text: text in UTF-16, as Windows tools write it, puts a NUL beside
// every ASCII character, so its raw bytes match nothing; it is decoded and scanned as the text
// it is, with or without a byte-order mark, in either byte order.
func TestRegexForbidDecodesUTF16Text(t *testing.T) {
	t.Parallel()

	key := "AKIA" + "ABCDEFGHIJKLMNOP"
	text := "# credentials\r\nAWS_KEY=" + key + "\r\n"
	cases := []struct {
		name      string
		bigEndian bool
		mark      bool
	}{
		{name: "little-endian with mark", mark: true},
		{name: "big-endian with mark", bigEndian: true, mark: true},
		{name: "little-endian without mark"},
		{name: "big-endian without mark", bigEndian: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rule := mechanical("T", aspis.Check{Type: "regex-forbid", Patterns: []string{`AKIA[0-9A-Z]{16}`}}, aspis.Scope{Paths: []string{"**"}})
			rep := run(t, rule, map[string]string{"creds.env": encodeUTF16(text, tc.bigEndian, tc.mark)}, "")
			if len(rep.Findings) != 1 || rep.Findings[0].Line != 2 || !strings.Contains(rep.Findings[0].Message, "UTF-16") || !strings.Contains(rep.Findings[0].Reproduction, "iconv") {
				t.Fatalf("expected one finding on line 2 of the decoded text, got %+v", rep.Findings)
			}
		})
	}
}

// TestRegexForbidScansLinesOfAnyLength: content with no newline for more than the old 10 MiB
// cap, such as a zero-padded image or a large single-line source map, is scanned rather than
// refusing the judgement with an error no waiver can answer, and a secret at its end is found.
func TestRegexForbidScansLinesOfAnyLength(t *testing.T) {
	t.Parallel()

	key := "AKIA" + "ABCDEFGHIJKLMNOP"
	long := strings.Repeat("\x00", 11<<20)
	rule := mechanical("T", aspis.Check{Type: "regex-forbid", Patterns: []string{`AKIA[0-9A-Z]{16}`}}, aspis.Scope{Paths: []string{"**"}})
	rep := run(t, rule, map[string]string{"solid.bin": long, "app.js.map": strings.Repeat("a", 11<<20) + key}, "")
	if len(rep.Findings) != 1 || rep.Findings[0].Path != "app.js.map" || rep.Findings[0].Line != 1 {
		t.Fatalf("expected the long files scanned and the key found, got %+v", rep.Findings)
	}
}
