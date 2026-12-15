// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrustedPath(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	elsewhere := t.TempDir()
	inside := filepath.Join(root, "bin", "aspis")
	outside := filepath.Join(elsewhere, "aspis")
	loose := filepath.Join(elsewhere, "loose")
	for _, p := range []string{inside, outside, loose} {
		err := os.MkdirAll(filepath.Dir(p), 0o750)
		if err != nil {
			t.Fatal(err)
		}
		err = os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755) //nolint:gosec // an executable fixture
		if err != nil {
			t.Fatal(err)
		}
	}
	err := os.Chmod(loose, 0o777) //nolint:gosec // deliberately loose for the test
	if err != nil {
		t.Fatal(err)
	}
	me := os.Getuid()
	other := me + 1

	tests := []struct {
		name    string
		exe     string
		uid     int
		trusted bool
	}{
		{"inside the repository", inside, other, false},
		{"owned by the invoking user", outside, me, false},
		{"world writable", loose, other, false},
		{"outside, other owner, tight mode", outside, other, true},
		{"missing", filepath.Join(elsewhere, "absent"), other, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			trustErr := TrustedPath(tc.exe, root, tc.uid)
			if tc.trusted && trustErr != nil {
				t.Fatalf("expected a trusted proctor, got %v", trustErr)
			}
			if !tc.trusted && !errors.Is(trustErr, ErrUntrustedProctor) {
				t.Fatalf("expected ErrUntrustedProctor, got %v", trustErr)
			}
		})
	}
}

func TestTrustedPathWalksAncestors(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	loose := filepath.Join(parent, "loose")
	err := os.MkdirAll(loose, 0o777) //nolint:gosec // deliberately loose for the test
	if err != nil {
		t.Fatal(err)
	}
	err = os.Chmod(loose, 0o777) //nolint:gosec // deliberately loose for the test
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(loose, "aspis")
	err = os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755) //nolint:gosec // an executable fixture
	if err != nil {
		t.Fatal(err)
	}
	other := os.Getuid() + 1
	err = TrustedPath(exe, t.TempDir(), other)
	if !errors.Is(err, ErrUntrustedProctor) || !strings.Contains(err.Error(), "ancestor") {
		t.Fatalf("expected a world-writable ancestor to be refused, got %v", err)
	}
}
