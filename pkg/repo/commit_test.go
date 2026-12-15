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

func TestCommitRecordsStagedChange(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	msg := MessageFile(t, "feat: add a\n\nBody.\n")
	c := MustLoad(t, root, msg)
	hash, err := c.Commit(context.Background())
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
	_, err := empty.Commit(context.Background())
	if !errors.Is(err, ErrNothingStaged) {
		t.Fatalf("expected ErrNothingStaged, got %v", err)
	}

	blank := MessageFile(t, "   \n")
	staged := MustLoad(t, StageFiles(t, map[string]string{"a.txt": "a\n"}), blank)
	_, err = staged.Commit(context.Background())
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected an empty-message error, got %v", err)
	}
}

// TestCommitRefusesAnIndexChangedAfterJudgement is the regression test for the window between
// judgement and commit: anything staged after the change was loaded does not land.
func TestCommitRefusesAnIndexChangedAfterJudgement(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	WriteUnstaged(t, root, "unjudged.go", "package sneaky\n")
	_, err := git(context.Background(), root, "add", "unjudged.go")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Commit(context.Background())
	if !errors.Is(err, ErrIndexChanged) {
		t.Fatalf("expected ErrIndexChanged, got %v", err)
	}
	out, err := git(context.Background(), root, "log", "--oneline")
	if err == nil && len(out) != 0 {
		t.Fatalf("expected no commit to exist, got %q", out)
	}
}

// TestCommitUsesTheJudgedMessage proves the message that lands is the one that was judged,
// not whatever the message file holds by the time git runs.
func TestCommitUsesTheJudgedMessage(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	msg := MessageFile(t, "feat: judged subject\n")
	c := MustLoad(t, root, msg)
	WriteUnstaged(t, root, "../"+filepath.Base(filepath.Dir(msg))+"/message.txt", "feat: rewritten after judgement\n")
	err := os.WriteFile(msg, []byte("feat: rewritten after judgement\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Commit(context.Background())
	if err != nil {
		t.Fatalf("expected the commit to land, got %v", err)
	}
	out, err := git(context.Background(), root, "log", "-1", "--format=%s")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "feat: judged subject" {
		t.Fatalf("expected the judged subject, got %q", out)
	}
}
