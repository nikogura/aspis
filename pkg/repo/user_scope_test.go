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
func withUserHome(t *testing.T, files map[string]string) {
	t.Helper()
	previous := userHome
	home := t.TempDir()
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
}

// TestUserScopeEnablesGatesBeneathTheRepository: the human's standing configuration turns a
// gate on for every repository; the repository's own adds to it and never removes from it.
func TestUserScopeEnablesGatesBeneathTheRepository(t *testing.T) {
	withUserHome(t, map[string]string{UserConfigFile: "enabled: [dco]\necosystems: [standing]\n"})

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, "")
	if !c.Enabled["dco"] || !c.Ecosystems["standing"] {
		t.Fatalf("expected the standing gate and ecosystem, got %+v %+v", c.Enabled, c.Ecosystems)
	}

	CommitConfig(t, root, ConfigFile, "enabled: [public]\n")
	c = MustLoad(t, root, "")
	if !c.Enabled["dco"] || !c.Enabled["public"] {
		t.Fatalf("expected the union of both scopes' gates, got %+v", c.Enabled)
	}
}

// TestUserScopeOracleYieldsToTheRepository: a standing oracle applies where the repository
// names none, and the repository's own replaces it entirely where it does.
func TestUserScopeOracleYieldsToTheRepository(t *testing.T) {
	withUserHome(t, map[string]string{UserConfigFile: "checks:\n  - name: standing\n    run: true\n"})

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	c := MustLoad(t, root, "")
	if len(c.Checks) != 1 || c.Checks[0].Name != "standing" {
		t.Fatalf("expected the standing oracle where the repository names none, got %+v", c.Checks)
	}

	CommitConfig(t, root, ConfigFile, "checks:\n  - name: own\n    run: true\n")
	c = MustLoad(t, root, "")
	if len(c.Checks) != 1 || c.Checks[0].Name != "own" {
		t.Fatalf("expected the repository's oracle alone, got %+v", c.Checks)
	}
}

// TestUserScopeExceptionsJoinTheRepositorys: standing waivers are read with the same strictness
// as committed ones, and the two lists are joined.
func TestUserScopeExceptionsJoinTheRepositorys(t *testing.T) {
	withUserHome(t, map[string]string{UserExceptionsFile: "exceptions:\n  - rule: S-1\n    reason: standing\n"})

	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	CommitConfig(t, root, ExceptionsFile, "exceptions:\n  - rule: R-1\n    reason: committed\n")
	c := MustLoad(t, root, "")
	if len(c.Exceptions) != 2 || c.Exceptions[0].Rule != "R-1" || c.Exceptions[1].Rule != "S-1" {
		t.Fatalf("expected the committed waiver then the standing one, got %+v", c.Exceptions)
	}

	withUserHome(t, map[string]string{UserExceptionsFile: "exceptions:\n  - rule: S-2\n    reason: standing\n    expires: someday\n"})
	_, err := Load(context.Background(), root, "")
	if err == nil || !strings.Contains(err.Error(), "~/"+UserExceptionsFile) || !strings.Contains(err.Error(), "cannot expire") {
		t.Fatalf("expected the standing waiver's bad expiry to be refused by name, got %v", err)
	}
}

// TestUserScopeIsStrictAndOptional: an unknown key in the standing configuration is refused by
// name, and an absent file is simply no configuration.
func TestUserScopeIsStrictAndOptional(t *testing.T) {
	withUserHome(t, map[string]string{UserConfigFile: "enabeld: [dco]\n"})
	root := StageFiles(t, map[string]string{"a.txt": "a\n"})
	_, err := Load(context.Background(), root, "")
	if err == nil || !strings.Contains(err.Error(), "enabeld") || !strings.Contains(err.Error(), "~/"+UserConfigFile) {
		t.Fatalf("expected the misspelled key to be refused by name, got %v", err)
	}

	withUserHome(t, map[string]string{})
	c := MustLoad(t, root, "")
	if len(c.Enabled) != 0 || len(c.Checks) != 0 || len(c.Exceptions) != 0 {
		t.Fatalf("expected no standing configuration to mean none, got %+v", c)
	}
}
