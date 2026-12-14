// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCommitRecordsStagedChange(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	msg := MessageFile(t, "feat: add a\n\nBody.\n")
	c := MustLoad(t, root, msg)
	hash, err := c.Commit(context.Background(), msg)
	if err != nil {
		t.Fatalf("expected the commit to land, got %v", err)
	}
	if len(hash) != 40 {
		t.Fatalf("expected a full hash, got %q", hash)
	}
	out, err := git(context.Background(), root, "log", "-1", "--format=%s%n%(trailers)")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "feat: add a\n") || !strings.Contains(string(out), "Signed-off-by: Aspis Test <aspis@example.com>") {
		t.Fatalf("expected the message with a sign-off, got %q", out)
	}
	after := MustLoad(t, root, "")
	if len(after.Files) != 0 {
		t.Fatalf("expected a clean index after the commit, got %v", after.Files)
	}
}

func TestCommitRefusesEmptyIndexAndEmptyMessage(t *testing.T) {
	t.Parallel()

	empty := MustLoad(t, StageFiles(t, map[string]string{}), MessageFile(t, "feat: x\n"))
	_, err := empty.Commit(context.Background(), "unused")
	if !errors.Is(err, ErrNothingStaged) {
		t.Fatalf("expected ErrNothingStaged, got %v", err)
	}

	blank := MessageFile(t, "   \n")
	staged := MustLoad(t, StageFiles(t, map[string]string{"a.txt": "a\n"}), blank)
	_, err = staged.Commit(context.Background(), blank)
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected an empty-message error, got %v", err)
	}
}
