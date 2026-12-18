// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/checks"
	"github.com/nikogura/aspis/pkg/repo"
)

func shippedRules(t *testing.T) (path string) {
	t.Helper()
	var err error
	path, err = filepath.Abs(filepath.Join("..", "rules", "nikogura.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func inDir(t *testing.T, dir string) {
	resetCommandState()
	t.Helper()
	t.Chdir(dir)
}

func TestCheckRefusesAndPasses(t *testing.T) {
	rules := shippedRules(t)

	refused := repo.StageFiles(t, map[string]string{
		"go.mod":   "module example.com/x\n\ngo 1.27\n",
		"pkg/a.go": "package a\n",
	})
	inDir(t, refused)
	declareOracle(t, refused)
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs([]string{"check", "--rules", rules, "--message", repo.MessageFile(t, "feat: add a\n\nSigned-off-by: A B <a@b.c>\n")})
	err := rootCmd.Execute()
	if !errors.Is(err, ErrFindings) {
		t.Fatalf("expected the change to be refused, got %v\n%s", err, out.String())
	}
	for _, want := range []string{"CONV-GO-002", "INV-007"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("expected a %s finding, got:\n%s", want, out.String())
		}
	}

	passing := repo.StageFiles(t, map[string]string{
		"go.mod":        "module example.com/x\n\ngo 1.27\n",
		"pkg/a.go":      "// Copyright 2026 Example. Licensed under the Apache License, Version 2.0.\npackage a\n",
		"pkg/a_test.go": "// Copyright 2026 Example. Licensed under the Apache License, Version 2.0.\npackage a\n",
	})
	inDir(t, passing)
	declareOracle(t, passing)
	out.Reset()
	rootCmd.SetArgs([]string{"check", "--rules", rules, "--verbose", "--message", repo.MessageFile(t, "feat: add a\n\nSigned-off-by: A B <a@b.c>\n")})
	err = rootCmd.Execute()
	if err != nil {
		t.Fatalf("expected the change to pass, got %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "pass") || !strings.Contains(out.String(), "skipped:") {
		t.Fatalf("expected a pass line and verbose skips, got:\n%s", out.String())
	}
}

func TestCheckOutsideRepository(t *testing.T) {
	rules := shippedRules(t)
	inDir(t, t.TempDir())
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs([]string{"check", "--rules", rules})
	err := rootCmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "staged change") {
		t.Fatalf("expected a staged-change error outside a repository, got %v", err)
	}
}

// TestCheckSecretsRule proves INV-006 against the shipped rules. The fixture is built at run
// time, so nothing secret-shaped sits in the tree: keys are cheap, and the secrets rule has no
// inline marker to waive it, by design.
func TestCheckSecretsRule(t *testing.T) {
	rules := shippedRules(t)
	fixture := "AKIA" + strings.Repeat("0", 16)
	root := repo.StageFiles(t, map[string]string{
		"config.txt": "key = " + fixture + "\n",
	})
	inDir(t, root)
	declareOracle(t, root)
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs([]string{"check", "--rules", rules})
	err := rootCmd.Execute()
	if !errors.Is(err, ErrFindings) {
		t.Fatalf("expected the generated key to be refused, got %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "config.txt:1: INV-006") || strings.Count(out.String(), "INV-006") != 1 {
		t.Fatalf("expected exactly one INV-006 finding, on config.txt, got:\n%s", out.String())
	}
}

// resetCommandState clears the flag values cobra keeps between Execute calls in one process,
// so each test starts from the command line it sets and nothing else.
func resetCommandState() {
	checkMessageFile = ""
	checkVerbose = false
	checkFormat = "text"
	commitMessageFile = ""
}

// declareOracle gives a test repository a trivial, passing oracle, committed the way a human
// would commit it, since the gate reads its configuration from HEAD.
func declareOracle(t *testing.T, root string) {
	t.Helper()
	repo.CommitConfig(t, root, repo.ConfigFile, "checks:\n  - name: ok\n    run: \"true\"\n")
}

// TestWriteJSONCountsFilesAndDeletionsApart: files is the paths with content and deleted the
// paths removed, each under its own key, so neither count changes meaning as the other grows.
func TestWriteJSONCountsFilesAndDeletionsApart(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	err := writeJSON(&buf, checks.Report{}, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	var doc jsonReport
	err = json.Unmarshal(buf.Bytes(), &doc)
	if err != nil {
		t.Fatal(err)
	}
	if !doc.Pass || doc.Files != 2 || doc.Deleted != 1 {
		t.Fatalf("expected pass with 2 files and 1 deletion, got %+v", doc)
	}
}

// TestUnknownGatesAreRefusedByName: a gate no rule is enabled by brings nothing into force, so a
// misspelling would leave the rule the human meant off in silence. It is refused, naming the
// file that enabled it.
func TestUnknownGatesAreRefusedByName(t *testing.T) {
	t.Parallel()

	set := aspis.RuleSet{Rules: []aspis.Rule{{ID: "INV-005", Scope: aspis.Scope{EnabledBy: "dco"}}, {ID: "X"}}}
	cases := []struct {
		name    string
		enabled map[string]bool
		home    []string
		want    string
	}{
		{name: "known", enabled: map[string]bool{"dco": true}},
		{name: "repository typo", enabled: map[string]bool{"dc0": true}, want: `"dc0" (.aspis.yaml)`},
		{name: "standing typo", enabled: map[string]bool{"DCO": true}, home: []string{"DCO"}, want: `"DCO" (~/.aspis.yaml)`},
		{name: "empty gate", enabled: map[string]bool{"": true}, want: `"" (.aspis.yaml)`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := unknownGates(set, repo.Change{Enabled: tc.enabled, StandingGates: tc.home})
			if tc.want == "" {
				if err != nil {
					t.Fatalf("expected a known gate to pass, got %v", err)
				}
				return
			}
			if !errors.Is(err, ErrUnknownGate) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s refused by name, got %v", tc.want, err)
			}
		})
	}
}

// TestCheckAdvisesOnUnknownGatesUnderANarrowerSet: a rule set named with --rules may not know a
// gate the installed set does, so there an unknown gate is advice, not a refusal.
func TestCheckAdvisesOnUnknownGatesUnderANarrowerSet(t *testing.T) {
	rules := shippedRules(t)
	root := repo.StageFiles(t, map[string]string{"notes.txt": "notes\n"})
	inDir(t, root)
	repo.CommitConfig(t, root, repo.ConfigFile, "enabled: [dc0]\nchecks:\n  - name: ok\n    run: \"true\"\n")
	var out, errOut bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errOut)
	rootCmd.SetArgs([]string{"check", "--rules", rules, "--message", repo.MessageFile(t, "docs: add notes\n\nSigned-off-by: A B <a@b.c>\n")})
	_ = rootCmd.Execute()
	if !strings.Contains(errOut.String(), `"dc0" (.aspis.yaml)`) {
		t.Fatalf("expected advice naming the unknown gate, got:\n%s\n%s", out.String(), errOut.String())
	}
}
