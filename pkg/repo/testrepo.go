// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// StageFiles creates a git repository in a temporary directory, writes and stages the given
// files, and returns its root. It exists for tests in this module and in consumers.
func StageFiles(t *testing.T, files map[string]string) (root string) {
	t.Helper()
	root = t.TempDir()
	ctx := context.Background()
	_, err := git(ctx, root, "init", "-q")
	if err != nil {
		t.Fatalf("failed to init test repository: %v", err)
	}
	_, err = git(ctx, root, "config", "user.email", "aspis@example.com")
	if err != nil {
		t.Fatalf("failed to configure test repository: %v", err)
	}
	_, err = git(ctx, root, "config", "user.name", "Aspis Test")
	if err != nil {
		t.Fatalf("failed to configure test repository: %v", err)
	}
	_, err = git(ctx, root, "config", "commit.gpgsign", "false")
	if err != nil {
		t.Fatalf("failed to configure test repository: %v", err)
	}
	for name, content := range files {
		full := filepath.Join(root, name)
		err = os.MkdirAll(filepath.Dir(full), 0o750)
		if err != nil {
			t.Fatalf("failed to create directory for %s: %v", name, err)
		}
		err = os.WriteFile(full, []byte(content), 0o600)
		if err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}
	_, err = git(ctx, root, "add", "-A")
	if err != nil {
		t.Fatalf("failed to stage files: %v", err)
	}
	return root
}

// WriteUnstaged writes a file into the work tree without staging it, for tests of scope that
// depend on files present but not part of the change.
func WriteUnstaged(t *testing.T, root string, name string, content string) {
	t.Helper()
	full := filepath.Join(root, name)
	err := os.MkdirAll(filepath.Dir(full), 0o750)
	if err != nil {
		t.Fatalf("failed to create directory for %s: %v", name, err)
	}
	err = os.WriteFile(full, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("failed to write %s: %v", name, err)
	}
}

// MessageFile writes a commit message to a temporary file and returns its path.
func MessageFile(t *testing.T, message string) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "message.txt")
	err := os.WriteFile(path, []byte(message), 0o600)
	if err != nil {
		t.Fatalf("failed to write message file: %v", err)
	}
	return path
}

// MustLoad loads the staged change at root or fails the test.
func MustLoad(t *testing.T, root string, messagePath string) (c Change) {
	t.Helper()
	var err error
	c, err = Load(context.Background(), root, messagePath)
	if err != nil {
		t.Fatalf("failed to load change: %v", err)
	}
	return c
}

// CommitConfig writes one of the gate's own files and commits it on its own, as a human
// would, leaving anything else staged as it was. The gate reads its configuration from HEAD,
// so a test that wants a configuration commits it first.
func CommitConfig(t *testing.T, root string, name string, content string) {
	t.Helper()
	WriteUnstaged(t, root, name, content)
	ctx := context.Background()
	_, err := git(ctx, root, "add", "--", name)
	if err != nil {
		t.Fatalf("failed to stage %s: %v", name, err)
	}
	_, err = git(ctx, root, "commit", "-q", "-m", "gate configuration", "--", name)
	if err != nil {
		t.Fatalf("failed to commit %s: %v", name, err)
	}
}

// removeFile deletes a file from the work tree.
func removeFile(t *testing.T, root string, name string) {
	t.Helper()
	err := os.Remove(filepath.Join(root, name))
	if err != nil {
		t.Fatalf("failed to remove %s: %v", name, err)
	}
}

// readFile returns a work-tree file's content as a string.
func readFile(root string, name string) (content string, err error) {
	var data []byte
	data, err = os.ReadFile(filepath.Join(root, name)) //nolint:gosec // test fixture
	content = string(data)
	return content, err
}

// withCommit commits everything staged so later tests have a HEAD to change against.
func withCommit(t *testing.T, root string) {
	t.Helper()
	_, err := git(context.Background(), root, "commit", "-q", "-m", "base")
	if err != nil {
		t.Fatalf("failed to commit the base: %v", err)
	}
}

// LandWithoutIndex lands a commit on HEAD that adds one file, built from plumbing without
// touching the index, the way a commit made in another window or another clone arrives: HEAD
// moves and the staged change under judgement is untouched. It returns the new commit's hash.
func LandWithoutIndex(t *testing.T, root string, name string, content string) (hash string) {
	t.Helper()
	ctx := context.Background()
	blob, err := gitInput(ctx, root, []byte(content), "hash-object", "-w", "--stdin")
	if err != nil {
		t.Fatalf("failed to write the blob: %v", err)
	}
	entry := "100644 blob " + strings.TrimSpace(string(blob)) + "\t" + name + "\n"
	tree, err := gitInput(ctx, root, []byte(entry), "mktree")
	if err != nil {
		t.Fatalf("failed to write the tree: %v", err)
	}
	parent, err := headCommit(ctx, root)
	if err != nil {
		t.Fatalf("failed to read HEAD: %v", err)
	}
	args := []string{"commit-tree", strings.TrimSpace(string(tree)), "--no-gpg-sign"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	commit, err := gitInput(ctx, root, []byte("fix: landed in another window\n"), args...)
	if err != nil {
		t.Fatalf("failed to build the racing commit: %v", err)
	}
	hash = strings.TrimSpace(string(commit))
	_, err = git(ctx, root, "update-ref", "HEAD", hash, parent)
	if err != nil {
		t.Fatalf("failed to move HEAD: %v", err)
	}
	return hash
}

// TestIdentity is the identity tests commit under, matching the user configured by StageFiles.
//
//nolint:gochecknoglobals // a test fixture shared with consumers' tests
var TestIdentity = Identity{Name: "Aspis Test", Email: "aspis@example.com"}
