// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrNothingStaged is returned, wrapped, when a commit is asked for and the index is empty.
var ErrNothingStaged = errors.New("nothing is staged")

// ErrIndexChanged is returned, wrapped, when the index no longer hashes to what was judged.
// The oracle runs arbitrary commands between judgement and commit; anything they stage is
// content no rule saw, and it does not land.
var ErrIndexChanged = errors.New("the index changed after it was judged")

// ErrUnjudged is returned when a Change without a recorded index tree is asked to commit.
var ErrUnjudged = errors.New("the change was not loaded by Load and cannot be committed")

// CommitOptions govern how the commit is recorded.
type CommitOptions struct {
	// RequireSigning forces commit.gpgsign on, overriding the repository's own configuration,
	// which the author of the change can write.
	RequireSigning bool
}

// Commit records the staged change under the operator's git identity, always with a sign-off
// trailer, using the message bytes that were judged rather than re-reading the message file.
// It first confirms the index still hashes to the tree judged at load. Git's own hooks are
// disabled for the commit: they live in the repository, where the author writes, and would run
// after the judgement. Signing follows the repository's git configuration unless the options
// require it. It returns the new commit's hash.
func (c *Change) Commit(ctx context.Context, opts CommitOptions) (hash string, err error) {
	if len(c.Files) == 0 {
		err = ErrNothingStaged
		return hash, err
	}
	if strings.TrimSpace(c.Message) == "" {
		err = errors.New("commit message is empty")
		return hash, err
	}
	if c.Tree == "" {
		err = ErrUnjudged
		return hash, err
	}
	var tree string
	tree, err = indexTree(ctx, c.Root)
	if err != nil {
		return hash, err
	}
	if tree != c.Tree {
		err = fmt.Errorf("%w: judged %.12s, found %.12s", ErrIndexChanged, c.Tree, tree)
		return hash, err
	}
	var noHooks string
	noHooks, err = os.MkdirTemp("", "aspis-no-hooks-")
	if err != nil {
		err = fmt.Errorf("failed to create the empty hooks directory: %w", err)
		return hash, err
	}
	defer os.RemoveAll(noHooks)
	args := []string{"-c", "core.hooksPath=" + noHooks}
	if opts.RequireSigning {
		args = append(args, "-c", "commit.gpgsign=true")
	}
	args = append(args, "commit", "--quiet", "--signoff", "--no-verify", "--file", "-")
	_, err = gitInput(ctx, c.Root, []byte(c.Message), args...)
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
