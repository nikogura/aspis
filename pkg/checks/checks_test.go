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

func run(t *testing.T, rule aspis.Rule, files map[string]string, message string) (rep Report) {
	t.Helper()
	root := repo.StageFiles(t, files)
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
