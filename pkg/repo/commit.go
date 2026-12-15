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

// ErrIndexChanged is returned, wrapped, when the index no longer hashes to what was judged.
// The oracle runs arbitrary commands between judgement and commit; anything they stage is
// content no rule saw, and it does not land.
var ErrIndexChanged = errors.New("the index changed after it was judged")

// Commit records the staged change under the operator's git identity, always with a sign-off
// trailer, using the message bytes that were judged rather than re-reading the message file.
// It first confirms the index still hashes to the tree judged at load. Signing follows the
// repository's git configuration. It returns the new commit's hash.
func (c *Change) Commit(ctx context.Context) (hash string, err error) {
	if len(c.Files) == 0 {
		err = ErrNothingStaged
		return hash, err
	}
	if strings.TrimSpace(c.Message) == "" {
		err = errors.New("commit message is empty")
		return hash, err
	}
	var tree string
	tree, err = indexTree(ctx, c.Root)
	if err != nil {
		return hash, err
	}
	if tree != c.Tree {
		err = fmt.Errorf("%w: judged %s, found %s", ErrIndexChanged, c.Tree[:12], tree[:12])
		return hash, err
	}
	_, err = gitInput(ctx, c.Root, []byte(c.Message), "commit", "--quiet", "--signoff", "--file", "-")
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
