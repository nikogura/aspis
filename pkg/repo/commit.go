// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrNothingStaged is returned, wrapped, when a commit is asked for and the index is empty.
var ErrNothingStaged = errors.New("nothing is staged")

// Commit records the staged change under the operator's git identity with the message held in
// messagePath, always with a sign-off trailer. Signing follows the repository's git
// configuration. It returns the new commit's hash.
func (c *Change) Commit(ctx context.Context, messagePath string) (hash string, err error) {
	if len(c.Files) == 0 {
		err = ErrNothingStaged
		return hash, err
	}
	if strings.TrimSpace(c.Message) == "" {
		err = fmt.Errorf("commit message %s is empty", messagePath)
		return hash, err
	}
	_, err = git(ctx, c.Root, "commit", "--quiet", "--signoff", "--file", messagePath)
	if err != nil {
		err = fmt.Errorf("failed to commit: %w", err)
		return hash, err
	}
	var out []byte
	out, err = git(ctx, c.Root, "rev-parse", "HEAD")
	if err != nil {
		err = fmt.Errorf("committed, but failed to read the new hash: %w", err)
		return hash, err
	}
	hash = strings.TrimSpace(string(out))
	return hash, err
}
