// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package checks

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
)

// runMake runs one make target in dir and returns its combined output.
func runMake(ctx context.Context, dir string, target string) (out string, err error) {
	cmd := exec.CommandContext(ctx, "make", target)
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	out = buf.String()
	if err != nil {
		err = fmt.Errorf("make %s: %w", target, err)
		return out, err
	}
	return out, err
}
