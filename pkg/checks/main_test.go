// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package checks

import (
	"os"
	"testing"

	"github.com/nikogura/aspis/pkg/repo"
)

// TestMain keeps the check tests off the invoking user's standing configuration: the home the
// proctor reads is an empty directory private to this run.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "aspis-checks-tests-home-")
	if err != nil {
		os.Exit(1)
	}
	repo.SetUserHome(dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
