// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadStagedChange(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{
		"go.mod":   "module example.com/x\n\ngo 1.27\n",
		"pkg/a.go": "package a\n",
	})
	CommitConfig(t, root, ConfigFile, "enabled: [dco]\necosystems: [extra]\n")
	CommitConfig(t, root, ExceptionsFile, "exceptions:\n  - rule: X-1\n    reason: because\n")
	WriteUnstaged(t, root, "PROJECT", "layout: go.kubebuilder.io/v4\n")
	msg := MessageFile(t, "feat: add a\n\nbody\n")

	c := MustLoad(t, root, msg)
	if len(c.Files) != 2 {
		t.Fatalf("expected 2 staged files, got %s", describe(c))
	}
	if len(c.Tree) != 40 {
		t.Fatalf("expected the index tree to be recorded, got %q", c.Tree)
	}
	if !c.Ecosystems["go"] || !c.Ecosystems["kubebuilder"] || !c.Ecosystems["extra"] {
		t.Fatalf("expected go, kubebuilder and extra ecosystems, got %s", describe(c))
	}
	if !c.Enabled["dco"] {
		t.Fatalf("expected dco enabled, got %s", describe(c))
	}
	if !strings.HasPrefix(c.Message, "feat: add a") {
		t.Fatalf("expected the commit message to be loaded, got %q", c.Message)
	}
	if len(c.Exceptions) != 1 {
		t.Fatalf("expected one exception, got %d", len(c.Exceptions))
	}
	if !c.HasFile("PROJECT") || c.HasFile("absent") {
		t.Fatal("HasFile should see work-tree files and nothing else")
	}

	data, err := c.Read(context.Background(), "pkg/a.go")
	if err != nil {
		t.Fatalf("expected to read staged content, got: %v", err)
	}
	if string(data) != "package a\n" {
		t.Fatalf("unexpected staged content %q", data)
	}
	_, err = c.Read(context.Background(), "nope.go")
	if err == nil {
		t.Fatal("expected an error reading an unstaged path")
	}
}

func TestLoadReadsIndexNotWorkTree(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"f.txt": "staged\n"})
	WriteUnstaged(t, root, "f.txt", "modified after staging\n")
	c := MustLoad(t, root, "")
	data, err := c.Read(context.Background(), "f.txt")
	if err != nil {
		t.Fatalf("expected to read staged content, got: %v", err)
	}
	if string(data) != "staged\n" {
		t.Fatalf("expected the staged content, got %q", data)
	}
}

func TestLoadOutsideRepository(t *testing.T) {
	t.Parallel()

	_, err := Load(context.Background(), t.TempDir(), "")
	if !errors.Is(err, ErrNotRepository) {
		t.Fatalf("expected ErrNotRepository, got: %v", err)
	}
}

// TestGateConfigIsReadFromHEAD is the regression test for the open back door: the gate's own
// files are read from the last human commit, and a work tree that disagrees is refused.
func TestGateConfigIsReadFromHEAD(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		set  func(t *testing.T, root string)
		want error
	}{
		{"unstaged exceptions file waives nothing", func(t *testing.T, root string) {
			t.Helper()
			WriteUnstaged(t, root, ExceptionsFile, "exceptions:\n  - rule: X\n    reason: sneaky\n")
		}, ErrGateConfigDrift},
		{"staged but uncommitted config", func(t *testing.T, root string) {
			t.Helper()
			WriteUnstaged(t, root, ConfigFile, "enabled: [dco]\n")
			_, err := git(context.Background(), root, "add", ConfigFile)
			if err != nil {
				t.Fatal(err)
			}
		}, ErrGateConfigDrift},
		{"committed config edited in the work tree", func(t *testing.T, root string) {
			t.Helper()
			CommitConfig(t, root, ConfigFile, "enabled: [dco]\n")
			WriteUnstaged(t, root, ConfigFile, "enabled: [dco, public]\n")
		}, ErrGateConfigDrift},
		{"committed config deleted from the work tree", func(t *testing.T, root string) {
			t.Helper()
			CommitConfig(t, root, ConfigFile, "enabled: [dco]\n")
			_, err := git(context.Background(), root, "rm", "-q", "--cached", ConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			WriteUnstaged(t, root, ".keep", "")
			removeFile(t, root, ConfigFile)
		}, ErrGateConfigDrift},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := StageFiles(t, map[string]string{"a.txt": "a\n"})
			tc.set(t, root)
			_, err := Load(context.Background(), root, "")
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}

	t.Run("committed config is honoured", func(t *testing.T) {
		t.Parallel()
		root := StageFiles(t, map[string]string{"a.txt": "a\n"})
		CommitConfig(t, root, ConfigFile, "enabled: [dco]\n")
		c := MustLoad(t, root, "")
		if !c.Enabled["dco"] {
			t.Fatalf("expected the committed configuration to apply, got %s", describe(c))
		}
	})
}

func TestLoadRejectsMalformedConfigAndExceptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		file    string
		content string
	}{
		{"malformed config", ConfigFile, "enabled: [\n"},
		{"malformed exceptions", ExceptionsFile, "exceptions: [\n"},
		{"exception without reason", ExceptionsFile, "exceptions:\n  - rule: X\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := StageFiles(t, map[string]string{"a.txt": "a\n"})
			CommitConfig(t, root, tc.file, tc.content)
			_, err := Load(context.Background(), root, "")
			if err == nil {
				t.Fatal("expected an error")
			}
		})
	}

	t.Run("missing message file", func(t *testing.T) {
		t.Parallel()
		root := StageFiles(t, map[string]string{"a.txt": "a\n"})
		_, err := Load(context.Background(), root, root+"/absent-message.txt")
		if err == nil {
			t.Fatal("expected an error")
		}
	})
}

func TestExempt(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	c := Change{Exceptions: []Exception{
		{Rule: "A", Reason: "whole repo"},
		{Rule: "B", Path: "docs/**", Reason: "docs only"},
		{Rule: "C", Reason: "expired", Expires: "2026-01-01"},
		{Rule: "D", Reason: "still valid", Expires: "2027-01-01"},
	}}

	tests := []struct {
		rule, path string
		want       bool
	}{
		{"A", "anything.go", true},
		{"B", "docs/x.md", true},
		{"B", "pkg/x.go", false},
		{"C", "x", false},
		{"D", "x", true},
		{"E", "x", false},
	}
	for _, tc := range tests {
		got, _ := c.Exempt(tc.rule, tc.path, now)
		if got != tc.want {
			t.Errorf("Exempt(%s, %s) = %v, want %v", tc.rule, tc.path, got, tc.want)
		}
	}
}

func TestPathMatches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		glob, path string
		want       bool
	}{
		{"**/*.go", "pkg/a/b.go", true},
		{"**/*.go", "b.go", true},
		{"hack/**", "hack/tools.sh", true},
		{"hack/**", "scripts/tools.sh", false},
		{"[", "x", false},
	}
	for _, tc := range tests {
		if got := PathMatches(tc.glob, tc.path); got != tc.want {
			t.Errorf("PathMatches(%q, %q) = %v, want %v", tc.glob, tc.path, got, tc.want)
		}
	}
}

// describe renders a change for test failure messages.
func describe(c Change) (s string) {
	s = fmt.Sprintf("root=%s files=%v ecosystems=%v enabled=%v", c.Root, c.Files, c.Ecosystems, c.Enabled)
	return s
}

// TestGateConfigSurvivesContentFilters is the regression test for a bricked repository: with
// core.autocrlf on, the work-tree copy of a committed configuration differs from the HEAD blob
// byte for byte and yet is the same file. The comparison goes through git and must agree.
func TestGateConfigSurvivesContentFilters(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	CommitConfig(t, root, ConfigFile, "enabled: [dco]\nchecks:\n  - name: ok\n    run: \"true\"\n")
	ctx := context.Background()
	_, err := git(ctx, root, "config", "core.autocrlf", "true")
	if err != nil {
		t.Fatal(err)
	}
	removeFile(t, root, ConfigFile)
	_, err = git(ctx, root, "checkout", "--", ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	onDisk, err := readFile(root, ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(onDisk, "\r\n") {
		t.Skip("git did not smudge line endings on this platform; nothing to prove")
	}
	c := MustLoad(t, root, "")
	if !c.Enabled["dco"] || len(c.Checks) != 1 {
		t.Fatalf("expected the committed configuration to be read through the filter, got %s", describe(c))
	}
}

// TestGateConfigStagedChangeIsDrift covers the index: a staged change to the configuration with
// the work tree restored to HEAD's content is still drift.
func TestGateConfigStagedChangeIsDrift(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	CommitConfig(t, root, ConfigFile, "enabled: [dco]\n")
	WriteUnstaged(t, root, ConfigFile, "enabled: [dco, public]\n")
	ctx := context.Background()
	_, err := git(ctx, root, "add", ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	WriteUnstaged(t, root, ConfigFile, "enabled: [dco]\n")
	_, err = Load(ctx, root, "")
	if !errors.Is(err, ErrGateConfigDrift) {
		t.Fatalf("expected the staged change to be drift, got %v", err)
	}
}

// TestGateConfigOnlyInTheIndexIsDrift: a gate file staged for the first time, with no work-tree
// copy left behind, has no committed counterpart and must not govern the judgement.
func TestGateConfigOnlyInTheIndexIsDrift(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	WriteUnstaged(t, root, ConfigFile, "checks:\n  - name: nothing\n    run: \"true\"\n")
	_, err := git(context.Background(), root, "add", ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	removeFile(t, root, ConfigFile)
	_, err = Load(context.Background(), root, "")
	if !errors.Is(err, ErrGateConfigDrift) {
		t.Fatalf("expected an index-only gate file to be drift, got %v", err)
	}
}

func TestGateConfigRefusesUnknownFields(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	CommitConfig(t, root, ConfigFile, "enabled: [dco]\ncheks:\n  - name: typo\n    run: \"true\"\n")
	_, err := Load(context.Background(), root, "")
	if err == nil || !strings.Contains(err.Error(), "cheks") {
		t.Fatalf("expected the misspelled key to be refused by name, got %v", err)
	}
}

func TestLoadSeesDeletions(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"keep.txt": "k\n", "gone.txt": "g\n"})
	withCommit(t, root)
	_, err := git(context.Background(), root, "rm", "-q", "gone.txt")
	if err != nil {
		t.Fatal(err)
	}
	WriteUnstaged(t, root, "keep.txt", "changed\n")
	_, err = git(context.Background(), root, "add", "keep.txt")
	if err != nil {
		t.Fatal(err)
	}
	c := MustLoad(t, root, "")
	if len(c.Files) != 1 || c.Files[0] != "keep.txt" || len(c.Deleted) != 1 || c.Deleted[0] != "gone.txt" {
		t.Fatalf("expected one changed and one deleted path, got files %v deleted %v", c.Files, c.Deleted)
	}
	if len(c.Paths()) != 2 {
		t.Fatalf("expected two paths, got %v", c.Paths())
	}
}

func TestCleanMessage(t *testing.T) {
	t.Parallel()

	got := CleanMessage("\n\nfeat: x  \r\n\n\n\nBody line.\t\n\n\n")
	want := "feat: x\n\nBody line.\n"
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
	if CleanMessage("  \n\n") != "" {
		t.Fatal("expected a blank message to clean to nothing")
	}
}

func TestExceptionWithUnreadableExpiryIsRefused(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	CommitConfig(t, root, ExceptionsFile, "exceptions:\n  - rule: X\n    reason: typo\n    expires: 2026-13-45\n")
	_, err := Load(context.Background(), root, "")
	if err == nil || !strings.Contains(err.Error(), "unreadable expiry") {
		t.Fatalf("expected the malformed expiry to be refused, got %v", err)
	}
}

// TestLoadSeesRenamesAndTypeChanges: a rename is an addition and a deletion, so the old path is
// seen by path rules; a file replaced by a symbolic link is content to be read.
func TestLoadSeesRenamesAndTypeChanges(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"rules/base.yaml": "version: 1\n", "config.go": "package x\n"})
	withCommit(t, root)
	ctx := context.Background()
	_, err := git(ctx, root, "mv", "rules/base.yaml", "docs-notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	removeFile(t, root, "config.go")
	err = os.Symlink("/outside/evil.go", filepath.Join(root, "config.go"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = git(ctx, root, "add", "config.go")
	if err != nil {
		t.Fatal(err)
	}
	c := MustLoad(t, root, "")
	if len(c.Deleted) != 1 || c.Deleted[0] != "rules/base.yaml" {
		t.Fatalf("expected the renamed-away rule file among deletions, got %v", c.Deleted)
	}
	files := strings.Join(c.Files, ",")
	if !strings.Contains(files, "docs-notes.txt") || !strings.Contains(files, "config.go") {
		t.Fatalf("expected the new name and the type change among files, got %v", c.Files)
	}
	data, err := c.Read(ctx, "config.go")
	if err != nil || string(data) != "/outside/evil.go" {
		t.Fatalf("expected the link target as content, got %q %v", data, err)
	}
}

func TestWorkTreeDrift(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	ctx := context.Background()
	paths, err := WorkTreeDrift(ctx, root)
	if err != nil || len(paths) != 0 {
		t.Fatalf("expected a clean tree, got %v %v", paths, err)
	}
	WriteUnstaged(t, root, "a.txt", "innocent copy restored after staging\n")
	WriteUnstaged(t, root, "scratch.go", "package scratch\n")
	paths, err = WorkTreeDrift(ctx, root)
	if err != nil || len(paths) != 2 {
		t.Fatalf("expected the modified and the untracked path, got %v %v", paths, err)
	}
}

// TestReadIsBoundToTheStagedObject: content is read by the object id the index records, never by
// handing the path to git's revision parser. A file named "0:README.md" is its own content, not
// stage zero of README.md, and a file named ":README.md" beside README.md is not ambiguous.
func TestReadIsBoundToTheStagedObject(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		path  string
		other string
	}{
		{name: "stage prefix", path: "0:README.md", other: "README.md"},
		{name: "leading colon", path: ":README.md", other: "README.md"},
		{name: "revision suffix", path: "README.md@{0}", other: "README.md"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root := StageFiles(t, map[string]string{tc.other: "clean\n", tc.path: "hidden\n"})
			c := MustLoad(t, root, "")
			data, err := c.Read(context.Background(), tc.path)
			if err != nil {
				t.Fatalf("expected %s to be read as itself, got: %v", tc.path, err)
			}
			if string(data) != "hidden\n" {
				t.Fatalf("expected the content staged under %s, got %q", tc.path, data)
			}
		})
	}
}

// TestReadRefusesAPathNotStaged: a path the change does not stage has no content to judge.
func TestReadRefusesAPathNotStaged(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, "")
	_, err := c.Read(context.Background(), "b.txt")
	if !errors.Is(err, ErrNotStaged) {
		t.Fatalf("expected ErrNotStaged, got %v", err)
	}
}

// TestGateFilesAreOneDocument: a second YAML document would be dropped with every gate in it,
// so a repository's configuration holding one is refused rather than read in part.
func TestGateFilesAreOneDocument(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	CommitConfig(t, root, ConfigFile, "checks:\n  - name: own\n    run: true\n---\nenabled: [dco]\n")
	_, err := Load(context.Background(), root, "")
	if !errors.Is(err, ErrMultipleDocuments) {
		t.Fatalf("expected a second document to be refused, got %v", err)
	}
}
