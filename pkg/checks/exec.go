// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package checks

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
)

// runCommand runs one oracle command through sh -c in dir and returns its combined output.
// The shell is the contract: a check is whatever the repository would type to run it.
func runCommand(ctx context.Context, dir string, command string) (out string, err error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	out = buf.String()
	if err != nil {
		err = fmt.Errorf("%s: %w", command, err)
		return out, err
	}
	return out, err
}
