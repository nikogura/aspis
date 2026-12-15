// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadRefusesAnOperationInProgress: a merge left in place, resolved or not, is refused
// before anything is judged, since a plumbing commit would record one parent and leave the
// merge state behind.
func TestLoadRefusesAnOperationInProgress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	for _, state := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG", "rebase-merge", "rebase-apply"} {
		root := StageFiles(t, map[string]string{"a.txt": "a\n"})
		withCommit(t, root)
		WriteUnstaged(t, root, "b.txt", "b\n")
		_, err := git(ctx, root, "add", "b.txt")
		if err != nil {
			t.Fatal(err)
		}
		leaveState(t, root, state)
		_, err = Load(ctx, root, "")
		if !errors.Is(err, ErrOperationInProgress) || !strings.Contains(err.Error(), state) {
			t.Fatalf("%s: expected ErrOperationInProgress naming it, got %v", state, err)
		}
	}
}

// TestLoadRefusesIntentToAdd: an intent-to-add entry is a path no rule sees and no tree
// carries, so the change is refused with the path named.
func TestLoadRefusesIntentToAdd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	WriteUnstaged(t, root, "later.txt", "not yet\n")
	_, err := git(ctx, root, "add", "-N", "later.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Load(ctx, root, "")
	if !errors.Is(err, ErrUnjudgeableState) || !strings.Contains(err.Error(), "later.txt") {
		t.Fatalf("expected ErrUnjudgeableState naming later.txt, got %v", err)
	}
}

// leaveState places one of git's own sequencer markers, as git leaves it while an operation
// is unfinished.
func leaveState(t *testing.T, root string, name string) {
	t.Helper()
	out, err := git(context.Background(), root, "rev-parse", "--git-path", name)
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSpace(string(out))
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	if strings.HasPrefix(name, "rebase-") {
		err = os.MkdirAll(path, 0o750)
	} else {
		head, headErr := headCommit(context.Background(), root)
		if headErr != nil {
			t.Fatal(headErr)
		}
		err = os.WriteFile(path, []byte(head+"\n"), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}
