// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nikogura/aspis/pkg/repo"
)

// TestMain keeps the command tests off the host: the installed system configuration is pointed
// at a path inside a directory private to this run, where nothing exists, so advice and
// commits in tests see the defaults, whatever the machine running them has in /etc/aspis. A
// fixed name in the shared temporary directory would let any other process on the host stand
// in as the system configuration.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "aspis-cmd-tests-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot create a private directory for the tests:", err)
		os.Exit(1)
	}
	installedConfig = filepath.Join(dir, "no-system-config.yaml")
	// The standing configuration is likewise kept off the host: an empty home.
	repo.SetUserHome(filepath.Join(dir, "home"))
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
