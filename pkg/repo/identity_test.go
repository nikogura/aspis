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

// TestCommitIgnoresTheRepositoryAndHomeIdentity: with no pinned identity, neither the
// repository's own user.name and user.email nor a global file planted under HOME is consulted,
// so there is no trusted answer and the commit is refused. With a trusted scope naming one,
// the commit carries it and never the impostor's.
func TestCommitIgnoresTheRepositoryAndHomeIdentity(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Planted Human\n\temail = planted@example.com\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	setLocalIdentity(t, root, "Impostor", "impostor@example.com")
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	_, err = c.Commit(ctx, CommitOptions{})
	if !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("expected ErrNoIdentity when only the repository and HOME name one, got %v", err)
	}

	trusted := filepath.Join(t.TempDir(), "trusted.gitconfig")
	err = os.WriteFile(trusted, []byte("[user]\n\tname = Trusted Human\n\temail = trusted@example.com\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	previous := globalGitConfig
	globalGitConfig = trusted
	t.Cleanup(func() { globalGitConfig = previous })
	id, pinned, err := c.Identity(ctx, CommitOptions{})
	if err != nil || pinned || id.String() != "Trusted Human <trusted@example.com>" {
		t.Fatalf("expected the trusted identity, unpinned, got %q pinned=%v err=%v", id, pinned, err)
	}
	hash, err := c.Commit(ctx, CommitOptions{})
	if err != nil {
		t.Fatalf("expected the commit to land under the trusted identity, got %v", err)
	}
	out, err := git(ctx, root, "log", "-1", "--format=%an <%ae>%n%cn <%ce>", hash)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "Impostor") || strings.Contains(string(out), "Planted") || !strings.Contains(string(out), "Trusted Human <trusted@example.com>") {
		t.Fatalf("expected the trusted identity and never the repository's or HOME's, got %q", out)
	}
}

// TestSigningEnvPinsTheKeyring: GNUPGHOME from the invoking environment never reaches the
// signing program; the pinned directory does, or the password database's home when none is
// pinned.
func TestSigningEnvPinsTheKeyring(t *testing.T) {
	t.Setenv("GNUPGHOME", "/tmp/planted-keyring")
	t.Setenv("HOME", "/tmp/planted-home")
	root := StageFiles(t, map[string]string{"a.txt": "a\n"})

	env, err := signingEnv(root, CommitOptions{GPG: "/bin/false", SigningKey: "DEADBEEF", GNUPGHome: "/etc/aspis/keyring"})
	if err != nil {
		t.Fatal(err)
	}
	full := gitEnv(env)
	joined := strings.Join(full, "\n")
	if strings.Count(joined, "GNUPGHOME=") != 1 || !strings.Contains(joined, "GNUPGHOME=/etc/aspis/keyring") {
		t.Fatalf("expected only the pinned keyring, got:\n%s", joined)
	}
	if !strings.Contains(joined, "GIT_CONFIG_GLOBAL="+globalGitConfig) {
		t.Fatalf("expected the global configuration to be pinned, got:\n%s", joined)
	}

	env, err = signingEnv(root, CommitOptions{GPG: "/bin/false", SigningKey: "DEADBEEF"})
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 1 || !strings.HasPrefix(env[0], "GNUPGHOME=") || strings.Contains(env[0], "planted") {
		t.Fatalf("expected the password database's keyring, not HOME's, got %v", env)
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
		{name: "only the trailer", judged: trailer + "\n", signed: trailer + "\n", ok: true},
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
	t.Setenv("GIT_CONFIG_GLOBAL", "/tmp/planted.gitconfig")
	t.Setenv("GNUPGHOME", "/tmp/planted-keyring")
	env := gitEnv([]string{"GIT_COMMITTER_NAME=Pinned"})
	for _, kv := range env {
		if strings.HasPrefix(kv, "GNUPGHOME=") {
			t.Fatalf("expected %q to be dropped", kv)
		}
		if strings.HasPrefix(kv, "GIT_") && kv != "GIT_COMMITTER_NAME=Pinned" && kv != "GIT_CONFIG_GLOBAL="+globalGitConfig {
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

// TestWillSignLetsTheRepositoryAskButNotRefuse: a trusted scope that requires a signature is
// not overridden by the repository's own commit.gpgsign=false, while a repository that asks
// for a signature on its own gets one.
func TestWillSignLetsTheRepositoryAskButNotRefuse(t *testing.T) {
	ctx := context.Background()

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, MessageFile(t, "feat: add a\n"))
	sign, err := c.WillSign(ctx, CommitOptions{})
	if err != nil || sign {
		t.Fatalf("expected no signature when only the repository says false, got sign=%v err=%v", sign, err)
	}

	trusted := filepath.Join(t.TempDir(), "trusted.gitconfig")
	err = os.WriteFile(trusted, []byte("[commit]\n\tgpgsign = true\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	previous := globalGitConfig
	globalGitConfig = trusted
	t.Cleanup(func() { globalGitConfig = previous })
	sign, err = c.WillSign(ctx, CommitOptions{})
	if err != nil || !sign {
		t.Fatalf("expected the trusted scope to win over the repository's false, got sign=%v err=%v", sign, err)
	}

	globalGitConfig = previous
	_, err = git(ctx, root, "config", "commit.gpgsign", "true")
	if err != nil {
		t.Fatal(err)
	}
	sign, err = c.WillSign(ctx, CommitOptions{})
	if err != nil || !sign {
		t.Fatalf("expected a repository that asks for a signature to get one, got sign=%v err=%v", sign, err)
	}
}
