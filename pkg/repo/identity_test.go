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

// TestCommitPinsTheIdentity: the repository's own configuration names an impostor, and the
// commit carries the pinned identity as author, committer, and sign-off regardless.
func TestCommitPinsTheIdentity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	setLocalIdentity(t, root, "Impostor", "impostor@example.com")
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	pinned := Identity{Name: "Pinned Human", Email: "human@example.com"}
	hash, err := c.Commit(ctx, CommitOptions{Identity: pinned})
	if err != nil {
		t.Fatalf("expected the commit to land, got %v", err)
	}
	out, err := git(ctx, root, "log", "-1", "--format=%an <%ae>%n%cn <%ce>%n%(trailers:key=Signed-off-by,valueonly)", hash)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line != pinned.String() {
			t.Fatalf("expected every identity line to be %q, got %q in:\n%s", pinned, line, out)
		}
	}
}

// TestCommitIgnoresTheRepositoryIdentity: with no pinned identity, the repository's own
// user.name and user.email are never consulted. With no global identity either there is no
// trusted answer and the commit is refused; with one, the commit carries it.
func TestCommitIgnoresTheRepositoryIdentity(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	setLocalIdentity(t, root, "Impostor", "impostor@example.com")
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	_, err := c.Commit(ctx, CommitOptions{})
	if !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("expected ErrNoIdentity when only the repository names one, got %v", err)
	}

	err = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Global Human\n\temail = global@example.com\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	id, pinned, err := c.Identity(ctx, CommitOptions{})
	if err != nil || pinned || id.String() != "Global Human <global@example.com>" {
		t.Fatalf("expected the global identity, unpinned, got %q pinned=%v err=%v", id, pinned, err)
	}
	hash, err := c.Commit(ctx, CommitOptions{})
	if err != nil {
		t.Fatalf("expected the commit to land under the global identity, got %v", err)
	}
	out, err := git(ctx, root, "log", "-1", "--format=%an <%ae>%n%cn <%ce>", hash)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "Impostor") || !strings.Contains(string(out), "Global Human <global@example.com>") {
		t.Fatalf("expected the global identity and never the repository's, got %q", out)
	}
}

// TestCommitRefusesARewrittenSignOff: the repository's trailer configuration substitutes a
// command's output into the sign-off after judgement. The result is not the judged message
// plus one expected line, so nothing lands.
func TestCommitRefusesARewrittenSignOff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	_, err := git(ctx, root, "config", "trailer.signed-off-by.cmd", "echo AcmeCorp")
	if err != nil {
		t.Fatal(err)
	}
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n\nBody.\n"))
	_, err = c.Commit(ctx, CommitOptions{Identity: TestIdentity})
	if !errors.Is(err, ErrMessageRewritten) {
		t.Fatalf("expected ErrMessageRewritten, got %v", err)
	}
	out, err := git(ctx, root, "log", "--oneline")
	if err == nil && len(out) != 0 {
		t.Fatalf("expected no commit to exist, got %q", out)
	}
}

// TestCheckSignOffAdmitsOnlyTheExpectedLine covers the three admitted shapes and the refusals.
func TestCheckSignOffAdmitsOnlyTheExpectedLine(t *testing.T) {
	t.Parallel()

	trailer := "Signed-off-by: A <a@example.com>"
	cases := []struct {
		name   string
		judged string
		signed string
		ok     bool
	}{
		{name: "new block", judged: "feat: x\n\nBody.\n", signed: "feat: x\n\nBody.\n\n" + trailer + "\n", ok: true},
		{name: "appended to block", judged: "feat: x\n\nReviewed-by: B <b@example.com>\n", signed: "feat: x\n\nReviewed-by: B <b@example.com>\n" + trailer + "\n", ok: true},
		{name: "already present", judged: "feat: x\n\n" + trailer + "\n", signed: "feat: x\n\n" + trailer + "\n", ok: true},
		{name: "unchanged without the line", judged: "feat: x\n\nBody.\n", signed: "feat: x\n\nBody.\n", ok: false},
		{name: "line altered", judged: "feat: x\n\nBody.\n", signed: "feat: x\n\nBody.\n\nSigned-off-by: Injected A <a@example.com>\n", ok: false},
		{name: "body altered", judged: "feat: x\n\nBody.\n", signed: "feat: x\n\nOther.\n\n" + trailer + "\n", ok: false},
		{name: "extra trailer", judged: "feat: x\n\nBody.\n", signed: "feat: x\n\nBody.\n\n" + trailer + "\nX: y\n", ok: false},
	}
	for _, tc := range cases {
		err := checkSignOff(tc.judged, tc.signed, trailer)
		if (err == nil) != tc.ok {
			t.Errorf("%s: ok=%v, got err=%v", tc.name, tc.ok, err)
		}
	}
}

// TestGitEnvDropsTheInvokingGitVariables: nothing starting with GIT_ passes from the process
// environment to git, and what the caller sets does.
func TestGitEnvDropsTheInvokingGitVariables(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "Impostor")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'user.name=Impostor'")
	env := gitEnv([]string{"GIT_COMMITTER_NAME=Pinned"})
	for _, kv := range env {
		if strings.HasPrefix(kv, "GIT_") && kv != "GIT_COMMITTER_NAME=Pinned" {
			t.Fatalf("expected %q to be dropped", kv)
		}
	}
	if !strings.Contains(strings.Join(env, "\n"), "GIT_COMMITTER_NAME=Pinned") {
		t.Fatal("expected the caller's variable to be set")
	}
}

func setLocalIdentity(t *testing.T, root string, name string, email string) {
	t.Helper()
	_, err := git(context.Background(), root, "config", "user.name", name)
	if err != nil {
		t.Fatal(err)
	}
	_, err = git(context.Background(), root, "config", "user.email", email)
	if err != nil {
		t.Fatal(err)
	}
}
