// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nikogura/aspis/pkg/repo"
	"github.com/nikogura/aspis/pkg/verify"
)

const apacheHeader = "// Copyright 2026 Example. Licensed under the Apache License, Version 2.0.\n"

func gitLog(t *testing.T, root string) (log string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", "log", "--format=%s%n%(trailers)")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		log = ""
		return log
	}
	log = string(out)
	return log
}

func runCommitCommand(t *testing.T, args ...string) (out string, err error) {
	t.Helper()
	var buf bytes.Buffer
	rootCmd.SetOut(&buf)
	rootCmd.SetErr(&buf)
	rootCmd.SetArgs(append([]string{"commit"}, args...))
	err = rootCmd.Execute()
	out = buf.String()
	return out, err
}

func TestCommitRefusesAndLeavesNothingBehind(t *testing.T) {
	trustProctor(t)
	root := repo.StageFiles(t, map[string]string{
		"go.mod":   "module example.com/x\n\ngo 1.27\n",
		"pkg/a.go": "package a\n",
	})
	inDir(t, root)
	declareOracle(t, root)
	out, err := runCommitCommand(t, "-F", repo.MessageFile(t, "feat: add a\n"))
	if !errors.Is(err, ErrFindings) {
		t.Fatalf("expected the commit to be refused, got %v\n%s", err, out)
	}
	if !strings.Contains(out, "CONV-GO-002") {
		t.Fatalf("expected the findings to be printed, got:\n%s", out)
	}
	if log := gitLog(t, root); strings.Contains(log, "feat: add a") {
		t.Fatalf("expected the refused change not to be committed, got log:\n%s", log)
	}
}

func TestCommitRecordsGreenChangeWithSignoff(t *testing.T) {
	trustProctor(t)
	root := repo.StageFiles(t, map[string]string{
		"go.mod":        "module example.com/x\n\ngo 1.27\n",
		"pkg/a.go":      apacheHeader + "package a\n",
		"pkg/a_test.go": apacheHeader + "package a\n",
	})
	inDir(t, root)
	declareOracle(t, root)
	out, err := runCommitCommand(t, "-F", repo.MessageFile(t, "feat(a): add the a package\n\nBody.\n"))
	if err != nil {
		t.Fatalf("expected the commit to land, got %v\n%s", err, out)
	}
	if !strings.Contains(out, "aspis: committed ") {
		t.Fatalf("expected the new hash to be reported, got:\n%s", out)
	}
	log := gitLog(t, root)
	if !strings.HasPrefix(log, "feat(a): add the a package\n") || !strings.Contains(log, "Signed-off-by: Aspis Test <aspis@example.com>") {
		t.Fatalf("expected the judged message with a sign-off, got log:\n%s", log)
	}
	if strings.Count(log, "Signed-off-by") != 1 {
		t.Fatalf("expected exactly one sign-off, got log:\n%s", log)
	}
}

func TestCommitRequiresMessageAndStagedFiles(t *testing.T) {
	trustProctor(t)
	root := repo.StageFiles(t, map[string]string{"README.md": "# Title\n"})
	inDir(t, root)
	declareOracle(t, root)
	commitMessageFile = ""
	_, err := runCommitCommand(t)
	if !errors.Is(err, ErrNoMessage) {
		t.Fatalf("expected ErrNoMessage, got %v", err)
	}

	empty := repo.StageFiles(t, map[string]string{})
	inDir(t, empty)
	var out string
	out, err = runCommitCommand(t, "-F", repo.MessageFile(t, "feat: nothing\n"))
	if !errors.Is(err, repo.ErrNothingStaged) {
		t.Fatalf("expected ErrNothingStaged, got %v", err)
	}
	if strings.Contains(out, "pass") {
		t.Fatalf("expected no pass line for an empty index, got:\n%s", out)
	}
}

// trustProctor lets in-process tests, which run from a writable test binary, exercise commit
// against the shipped house rules. It restores the real check and paths afterwards.
func trustProctor(t *testing.T) {
	t.Helper()
	previousCheck := trustCheck
	previousRules := installedRules
	previousConfig := installedConfig
	trustCheck = func(_ context.Context, _ io.Writer) (rules []byte, cfg verify.Config, err error) {
		rules, err = os.ReadFile(installedRules) //nolint:gosec // test fixture
		cfg.Tools = verify.DefaultTools()
		cfg.Commit.Identity = verify.Identity{Name: "Aspis Test", Email: "aspis@example.com"}
		return rules, cfg, err
	}
	installedRules = shippedRules(t)
	installedConfig = filepath.Join(t.TempDir(), "absent.yaml")
	t.Cleanup(func() {
		trustCheck = previousCheck
		installedRules = previousRules
		installedConfig = previousConfig
	})
}

func TestCommitRefusesUntrustedProctor(t *testing.T) {
	previousRules := installedRules
	installedRules = shippedRules(t)
	t.Cleanup(func() { installedRules = previousRules })
	root := repo.StageFiles(t, map[string]string{"README.md": "# Title\n"})
	inDir(t, root)
	declareOracle(t, root)
	_, err := runCommitCommand(t, "-F", repo.MessageFile(t, "docs: add a readme\n"))
	if !errors.Is(err, repo.ErrUntrustedProctor) {
		t.Fatalf("expected the test binary to be refused as a proctor, got %v", err)
	}
	if log := gitLog(t, root); strings.Contains(log, "docs: add a readme") {
		t.Fatalf("expected no commit from an untrusted proctor, got log:\n%s", log)
	}
}

func TestCommitNamesWhatIsSigned(t *testing.T) {
	trustProctor(t)
	root := repo.StageFiles(t, map[string]string{
		"go.mod":        "module example.com/x\n\ngo 1.27\n",
		"pkg/a.go":      apacheHeader + "package a\n",
		"pkg/a_test.go": apacheHeader + "package a\n",
	})
	inDir(t, root)
	declareOracle(t, root)
	out, err := runCommitCommand(t, "-F", repo.MessageFile(t, "feat(a): add the a package\n\nBody.\n"))
	if err != nil {
		t.Fatalf("expected the commit to land, got %v\n%s", err, out)
	}
	if !strings.Contains(out, `aspis: committing "feat(a): add the a package"`) || !strings.Contains(out, "  pkg/a.go\n") {
		t.Fatalf("expected the subject and files to be named before signing, got:\n%s", out)
	}
	if strings.Index(out, "aspis: committing") > strings.Index(out, "aspis: committed ") {
		t.Fatalf("expected the preview before the commit line, got:\n%s", out)
	}
}

// TestCommitHoldsRuleFilesToTheTrustTest: a verified rule set that reads an unverified file is
// verified in name only, so the file a rule in force reads must pass the same ownership test.
func TestCommitHoldsRuleFilesToTheTrustTest(t *testing.T) {
	trustProctor(t)
	dir := t.TempDir()
	terms := filepath.Join(dir, "terms.txt")
	err := os.WriteFile(terms, []byte("Secret\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(dir, "rules.yaml")
	err = os.WriteFile(rules, []byte("version: 1\nrules:\n  - id: T\n    title: t\n    tier: invariant\n    kind: mechanical\n    rationale: r\n    check:\n      type: regex-forbid\n      patterns_from: terms.txt\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	previous := installedRules
	installedRules = rules
	t.Cleanup(func() { installedRules = previous })
	root := repo.StageFiles(t, map[string]string{"README.md": "# Title\n"})
	inDir(t, root)
	declareOracle(t, root)
	_, err = runCommitCommand(t, "-F", repo.MessageFile(t, "docs: add a readme\n"))
	if !errors.Is(err, repo.ErrUntrustedProctor) {
		t.Fatalf("expected the user-owned terms file to be refused, got %v", err)
	}
}
