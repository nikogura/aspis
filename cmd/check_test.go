// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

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

// declareOracle gives a test repository a trivial, passing oracle through an unstaged
// .aspis.yaml, so INV-001 has something to run and INV-009 never sees it staged.
func declareOracle(t *testing.T, root string) {
	t.Helper()
	repo.WriteUnstaged(t, root, ".aspis.yaml", "checks:\n  - name: ok\n    run: \"true\"\n")
}
