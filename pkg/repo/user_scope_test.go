// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestMain keeps every test in this package off the invoking user's real standing
// configuration: the home the proctor reads is an empty directory unless a test says otherwise.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "aspis-repo-tests-home-")
	if err != nil {
		os.Exit(1)
	}
	SetUserHome(dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// withUserHome points the standing configuration at a fresh directory for one test and writes
// the given files into it. Tests that use it do not run in parallel, since the seam is shared.
func withUserHome(t *testing.T, files map[string]string) (home string) {
	t.Helper()
	previous := userHome
	home = t.TempDir()
	for name, content := range files {
		full := filepath.Join(home, name)
		err := os.MkdirAll(filepath.Dir(full), 0o750)
		if err != nil {
			t.Fatal(err)
		}
		err = os.WriteFile(full, []byte(content), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
	SetUserHome(home)
	t.Cleanup(func() { SetUserHome(previous) })
	return home
}

// TestUserScopeEnablesGatesBeneathTheRepository: the human's standing configuration turns a
// gate on for every repository; the repository's own adds to it and never removes from it, and
// the change records which gates the standing scope brought in.
func TestUserScopeEnablesGatesBeneathTheRepository(t *testing.T) {
	withUserHome(t, map[string]string{UserConfigFile: "enabled: [dco]\n"})

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, "")
	if !c.Enabled["dco"] || len(c.StandingGates) != 1 || c.StandingGates[0] != "dco" {
		t.Fatalf("expected the standing gate, recorded as standing, got %+v %+v", c.Enabled, c.StandingGates)
	}

	CommitConfig(t, root, ConfigFile, "enabled: [public]\n")
	c = MustLoad(t, root, "")
	if !c.Enabled["dco"] || !c.Enabled["public"] {
		t.Fatalf("expected the union of both scopes' gates, got %+v", c.Enabled)
	}
	if StandingSource() != "~/"+UserConfigFile {
		t.Fatalf("expected the preview to name the standing file, got %q", StandingSource())
	}
}

// TestUserScopeMayOnlyEnable: an oracle or an ecosystem in the standing file is refused by
// name, since either could take a rule out of force; the repository's committed ones stand.
func TestUserScopeMayOnlyEnable(t *testing.T) {
	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	cases := []struct {
		name string
		body string
		want string
	}{
		{"oracle", "checks:\n  - name: standing\n    run: true\n", "names an oracle"},
		{"ecosystem", "ecosystems: [kubebuilder]\n", "names ecosystems"},
	}
	for _, tc := range cases {
		withUserHome(t, map[string]string{UserConfigFile: tc.body})
		_, err := Load(context.Background(), root, "")
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "~/"+UserConfigFile) {
			t.Fatalf("%s: expected refusal by name, got %v", tc.name, err)
		}
	}

	withUserHome(t, map[string]string{UserConfigFile: "enabled: [dco]\n"})
	CommitConfig(t, root, ConfigFile, "checks:\n  - name: own\n    run: true\necosystems: [extra]\n")
	c := MustLoad(t, root, "")
	if len(c.Checks) != 1 || c.Checks[0].Name != "own" || !c.Enabled["dco"] || !c.Ecosystems["extra"] {
		t.Fatalf("expected the repository's oracle and ecosystem with the standing gate, got %+v %+v %+v", c.Checks, c.Enabled, c.Ecosystems)
	}
}

// TestUserScopeMayNotWaive: a standing waivers file is refused by name rather than ignored,
// and the repository's committed waivers are the only ones that apply.
func TestUserScopeMayNotWaive(t *testing.T) {
	withUserHome(t, map[string]string{UserExceptionsFile: "exceptions:\n  - rule: S-1\n    reason: standing\n"})

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	CommitConfig(t, root, ExceptionsFile, "exceptions:\n  - rule: R-1\n    reason: committed\n")
	_, err := Load(context.Background(), root, "")
	if err == nil || !strings.Contains(err.Error(), "~/"+UserExceptionsFile) || !strings.Contains(err.Error(), "not honoured") {
		t.Fatalf("expected the standing waivers to be refused by name, got %v", err)
	}

	withUserHome(t, map[string]string{})
	c := MustLoad(t, root, "")
	if len(c.Exceptions) != 1 || c.Exceptions[0].Rule != "R-1" {
		t.Fatalf("expected the committed waiver alone, got %+v", c.Exceptions)
	}
}

// TestUserScopeReadsOnlyARegularFile: a linked standing file would hand the scope to whatever
// it points at, and a named pipe would hold every judgement open; both are refused.
func TestUserScopeReadsOnlyARegularFile(t *testing.T) {
	home := withUserHome(t, map[string]string{"elsewhere.yaml": "enabled: [dco]\n"})
	err := os.Symlink(filepath.Join(home, "elsewhere.yaml"), filepath.Join(home, UserConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	_, err = Load(context.Background(), root, "")
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("expected a linked standing file to be refused, got %v", err)
	}

	home = withUserHome(t, map[string]string{})
	err = syscall.Mkfifo(filepath.Join(home, UserConfigFile), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Load(context.Background(), root, "")
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("expected a named pipe to be refused rather than read, got %v", err)
	}
}

// TestUserScopeIsStrictAndOptional: an unknown key in the standing configuration is refused by
// name, and an absent file is simply no configuration, which the preview says.
func TestUserScopeIsStrictAndOptional(t *testing.T) {
	withUserHome(t, map[string]string{UserConfigFile: "enabeld: [dco]\n"})
	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	_, err := Load(context.Background(), root, "")
	if err == nil || !strings.Contains(err.Error(), "enabeld") || !strings.Contains(err.Error(), "~/"+UserConfigFile) {
		t.Fatalf("expected the misspelled key to be refused by name, got %v", err)
	}

	withUserHome(t, map[string]string{})
	c := MustLoad(t, root, "")
	if len(c.Enabled) != 0 || len(c.Checks) != 0 || len(c.Exceptions) != 0 || len(c.StandingGates) != 0 {
		t.Fatalf("expected no standing configuration to mean none, got %+v", c)
	}
	if !strings.HasPrefix(StandingSource(), "none") {
		t.Fatalf("expected the preview to report no standing configuration, got %q", StandingSource())
	}
}

// TestHomeDirComesFromThePasswordDatabase: the seam aside, the home is the password database's
// entry for the uid, never HOME; the lookup is by id and has no fallback to the environment.
func TestHomeDirComesFromThePasswordDatabase(t *testing.T) {
	previous := userHome
	SetUserHome("")
	t.Cleanup(func() { SetUserHome(previous) })
	t.Setenv("HOME", "/tmp/planted-home")

	home, err := HomeDir()
	if errors.Is(err, ErrNoHome) {
		t.Skip("the invoking user is not in /etc/passwd on this host")
	}
	if err != nil || home == "/tmp/planted-home" || home == "" {
		t.Fatalf("expected the password database's home, not HOME, got %q %v", home, err)
	}
}

// TestUserScopeIsOneDocument: a second document in the standing file is refused, not ignored.
func TestUserScopeIsOneDocument(t *testing.T) {
	withUserHome(t, map[string]string{UserConfigFile: "enabled: [dco]\n---\nchecks:\n  - name: x\n    run: true\n"})
	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	_, err := Load(context.Background(), root, "")
	if !errors.Is(err, ErrMultipleDocuments) {
		t.Fatalf("expected a second standing document to be refused, got %v", err)
	}
}

// TestUserScopeBeneathAFileIsAbsent: a regular file where the ~/.aspis directory would be holds
// nothing beneath it, so there are no standing waivers to refuse, and the load proceeds.
func TestUserScopeBeneathAFileIsAbsent(t *testing.T) {
	withUserHome(t, map[string]string{".aspis": "not a directory\n"})
	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	_, err := Load(context.Background(), root, "")
	if err != nil {
		t.Fatalf("expected a file at ~/.aspis to mean no standing waivers, got %v", err)
	}
}
