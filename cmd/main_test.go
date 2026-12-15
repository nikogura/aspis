// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps the command tests off the host: the installed system configuration is pointed
// at a path that does not exist, so advice and commits in tests see the defaults, whatever the
// machine running them has in /etc/aspis.
func TestMain(m *testing.M) {
	installedConfig = filepath.Join(os.TempDir(), "aspis-tests-have-no-system-config.yaml")
	os.Exit(m.Run())
}
