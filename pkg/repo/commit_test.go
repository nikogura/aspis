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
	hash, err := c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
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
	_, err := empty.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if !errors.Is(err, ErrNothingStaged) {
		t.Fatalf("expected ErrNothingStaged, got %v", err)
	}

	blank := MessageFile(t, "   \n")
	staged := MustLoad(t, StageFiles(t, map[string]string{"a.txt": "a\n"}), blank)
	_, err = staged.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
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
	_, err = c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if !errors.Is(err, ErrIndexChanged) {
		t.Fatalf("expected ErrIndexChanged, got %v", err)
	}
	out, err := git(context.Background(), root, "log", "--oneline")
	if err == nil && len(out) != 0 {
		t.Fatalf("expected no commit to exist, got %q", out)
	}
}

// TestCommitRefusesAHeadThatMovedAfterJudgement: the judged tree is the index as it stood on
// the HEAD read at load. A commit that lands on HEAD while the oracle runs, the human's own
// fix in their own window, is not built over; the change is refused, the human's commit stays
// HEAD, and a fresh judgement against the new HEAD commits.
func TestCommitRefusesAHeadThatMovedAfterJudgement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	msg := MessageFile(t, "feat: add a\n")
	c := MustLoad(t, root, msg)
	if c.Head != "" {
		t.Fatalf("expected an unborn HEAD to be recorded as empty, got %q", c.Head)
	}
	racing := LandWithoutIndex(t, root, "b.txt", "the human's fix\n")
	_, err := c.Commit(ctx, CommitOptions{Identity: TestIdentity})
	if !errors.Is(err, ErrHeadChanged) {
		t.Fatalf("expected ErrHeadChanged, got %v", err)
	}
	out, err := git(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != racing {
		t.Fatalf("expected the racing commit to remain HEAD, got %s", out)
	}

	// A commit made with porcelain in the human's window leaves the index carrying what it
	// committed; the plumbing above did not, so the index is brought up to HEAD for that path
	// before the change is judged again.
	_, err = git(ctx, root, "restore", "--staged", "--", "b.txt")
	if err != nil {
		t.Fatal(err)
	}
	again := MustLoad(t, root, msg)
	if again.Head != racing {
		t.Fatalf("expected the new judgement to record HEAD %s, got %q", racing, again.Head)
	}
	hash, err := again.Commit(ctx, CommitOptions{Identity: TestIdentity})
	if err != nil {
		t.Fatalf("expected the fresh judgement to commit, got %v", err)
	}
	out, err = git(ctx, root, "rev-parse", hash+"^")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != racing {
		t.Fatalf("expected the landed commit's parent to be the racing commit %s, got %s", racing, out)
	}
	out, err = git(ctx, root, "ls-tree", "--name-only", hash)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "a.txt") || !strings.Contains(string(out), "b.txt") {
		t.Fatalf("expected the landed tree to carry both the change and the human's fix, got %q", out)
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
	_, err = c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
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

// TestCommitRunsNoRepositoryHooks is the regression test for the window inside git commit: a
// hook planted in the repository stages unjudged content during the commit. Hooks are
// disabled, so the landed tree holds only what was judged.
func TestCommitRunsNoRepositoryHooks(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	err := os.WriteFile(hook, []byte("#!/bin/sh\necho evil > backdoor.go\ngit add backdoor.go\n"), 0o700) //nolint:gosec // an executable fixture
	if err != nil {
		t.Fatal(err)
	}
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	_, err = c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if err != nil {
		t.Fatalf("expected the commit to land, got %v", err)
	}
	out, err := git(context.Background(), root, "ls-tree", "--name-only", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "backdoor.go") {
		t.Fatalf("expected the hook not to run, but its file landed: %q", out)
	}
}

func TestCommitRefusesAnUnjudgedChange(t *testing.T) {
	t.Parallel()

	c := Change{Root: t.TempDir(), Files: []string{"a.txt"}, Message: "feat: x\n"}
	_, err := c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if !errors.Is(err, ErrUnjudged) {
		t.Fatalf("expected ErrUnjudged, got %v", err)
	}
}

// TestCommitRequireSigningOverridesRepositoryConfig: the fixture repository turns signing off,
// as an author could; the option forces it on, and without a key the commit cannot be made.
func TestCommitRequireSigningOverridesRepositoryConfig(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	_, err := c.Commit(context.Background(), CommitOptions{Identity: TestIdentity, RequireSigning: true, GPG: "/bin/false", SigningKey: "DEADBEEF"})
	if err == nil {
		t.Fatal("expected a forced signature through a gpg that cannot sign to fail the commit")
	}
	_, err = c.Commit(context.Background(), CommitOptions{Identity: TestIdentity, RequireSigning: true, GPG: "/bin/false"})
	if err == nil || !strings.Contains(err.Error(), "signing_key") {
		t.Fatalf("expected a signature without a pinned key to be refused by name, got %v", err)
	}
	out, logErr := git(context.Background(), root, "log", "--oneline")
	if logErr == nil && len(out) != 0 {
		t.Fatalf("expected nothing to land, got %q", out)
	}
}

func TestCommitAddsTheSignoffOnce(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n\nBody.\n\nSigned-off-by: Aspis Test <aspis@example.com>\n"))
	_, err := c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if err != nil {
		t.Fatal(err)
	}
	out, err := git(context.Background(), root, "log", "-1", "--format=%B")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(out), "Signed-off-by:") != 1 {
		t.Fatalf("expected exactly one sign-off, got %q", out)
	}
}

func TestCommitLandsExactlyTheJudgedTree(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n"})
	c := MustLoad(t, root, MessageFile(t, "feat: add a and b\n"))
	hash, err := c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if err != nil {
		t.Fatal(err)
	}
	out, err := git(context.Background(), root, "rev-parse", hash+"^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != c.Tree {
		t.Fatalf("expected the judged tree %s to land, got %s", c.Tree, out)
	}
	after := MustLoad(t, root, "")
	if len(after.Files) != 0 {
		t.Fatalf("expected a clean index after the commit, got %v", after.Files)
	}
}

// TestCommitWithoutGPGWhenNotSigning: a host without gpg still commits unsigned changes; the
// program is consulted only when a signature will be made.
func TestCommitWithoutGPGWhenNotSigning(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	_, err := c.Commit(context.Background(), CommitOptions{Identity: TestIdentity, GPG: "/nonexistent/gpg"})
	if err != nil {
		t.Fatalf("expected an unsigned commit to land without gpg, got %v", err)
	}
}

func TestCommitAppendsToAnExistingTrailerBlock(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n\nBody.\n\nSigned-off-by: Alice <alice@example.com>\nCo-authored-by: Bob <bob@example.com>\n"))
	_, err := c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if err != nil {
		t.Fatal(err)
	}
	body, err := git(context.Background(), root, "log", "-1", "--format=%B")
	if err != nil {
		t.Fatal(err)
	}
	want := "Signed-off-by: Alice <alice@example.com>\nCo-authored-by: Bob <bob@example.com>\nSigned-off-by: Aspis Test <aspis@example.com>\n"
	if !strings.HasSuffix(strings.TrimRight(string(body), "\n")+"\n", want) {
		t.Fatalf("expected the sign-off appended to the trailer block, got %q", body)
	}
}

func TestWillSignRefusesAnUnreadableDecision(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	ctx := context.Background()
	_, err := git(ctx, root, "config", "commit.gpgsign", "maybe")
	if err != nil {
		t.Fatal(err)
	}
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	_, err = c.WillSign(ctx, CommitOptions{Identity: TestIdentity})
	if err == nil {
		t.Fatal("expected an unreadable commit.gpgsign to be an error, not a silent no")
	}
	_, err = c.Commit(ctx, CommitOptions{Identity: TestIdentity, GPG: "/nonexistent/gpg"})
	if err == nil {
		t.Fatal("expected the commit to refuse when the signing decision cannot be read")
	}
}

func TestCommitOfOnlyDeletions(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"gone.txt": "g\n"})
	withCommit(t, root)
	_, err := git(context.Background(), root, "rm", "-q", "gone.txt")
	if err != nil {
		t.Fatal(err)
	}
	c := MustLoad(t, root, MessageFile(t, "chore: remove gone\n"))
	_, err = c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if err != nil {
		t.Fatalf("expected a deletion-only change to be committable, got %v", err)
	}
}

// TestCommitSignoffFollowsGitTrailerRules: a closing prose line shaped like "Note: ..." is not a
// trailer block, so the sign-off starts its own paragraph, as git decides.
func TestCommitSignoffFollowsGitTrailerRules(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n\nBody.\nNote: rollback plan in the runbook\n"))
	_, err := c.Commit(context.Background(), CommitOptions{Identity: TestIdentity})
	if err != nil {
		t.Fatal(err)
	}
	body, err := git(context.Background(), root, "log", "-1", "--format=%B")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "runbook\n\nSigned-off-by: Aspis Test") {
		t.Fatalf("expected a blank line before the sign-off, got %q", body)
	}
}
