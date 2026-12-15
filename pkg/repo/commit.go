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
// content no rule saw, and the commit is refused rather than quietly recording less.
var ErrIndexChanged = errors.New("the index changed after it was judged")

// ErrUnjudged is returned when a Change without a recorded index tree is asked to commit.
var ErrUnjudged = errors.New("the change was not loaded by Load and cannot be committed")

// ErrCommitMismatch is returned, wrapped, when the commit that landed does not carry the judged
// tree and message. It cannot happen by construction; it is checked anyway.
var ErrCommitMismatch = errors.New("the landed commit is not what was judged")

// CommitOptions govern how the commit is recorded.
type CommitOptions struct {
	// RequireSigning signs the commit regardless of the repository's own configuration, which
	// the author of the change can write. Without it, signing follows commit.gpgsign.
	RequireSigning bool
	// GPG is the absolute path of the gpg program to sign with. Empty leaves it to git's
	// configuration, which the author can also write; the installed system configuration sets it.
	GPG string
}

// Commit records the judged tree as a commit on HEAD, under the operator's git identity, with
// a sign-off trailer, using the judged message bytes. It is built from plumbing: the tree
// object written when the change was loaded is committed directly with commit-tree, and HEAD
// is advanced with update-ref against the HEAD that was read, which is atomic. No porcelain
// runs, so no hook runs, and the index is never consulted at the moment of commit: a process
// racing to stage more cannot change what lands. The landed commit is read back and compared
// to what was judged before success is reported. It returns the new commit's hash.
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
	var message string
	message, err = c.signedOff(ctx)
	if err != nil {
		return hash, err
	}
	var parent string
	parent, err = headCommit(ctx, c.Root)
	if err != nil {
		return hash, err
	}
	args := c.configArgs(ctx, opts)
	args = append(args, "commit-tree", c.Tree)
	if parent != "" {
		args = append(args, "-p", parent)
	}
	if c.shouldSign(ctx, opts) {
		args = append(args, "-S")
	}
	var out []byte
	out, err = gitInput(ctx, c.Root, []byte(message), args...)
	if err != nil {
		err = fmt.Errorf("failed to build the commit: %w", err)
		return hash, err
	}
	hash = strings.TrimSpace(string(out))
	refArgs := []string{"update-ref", "-m", "aspis commit", "HEAD", hash}
	if parent != "" {
		refArgs = append(refArgs, parent)
	}
	_, err = git(ctx, c.Root, refArgs...)
	if err != nil {
		err = fmt.Errorf("failed to advance HEAD: %w", err)
		return hash, err
	}
	err = c.verifyLanded(ctx, hash, message)
	return hash, err
}

// signedOff returns the judged message with the committer's Signed-off-by trailer, added only
// when it is not already the last trailer, as git's own --signoff behaves.
func (c *Change) signedOff(ctx context.Context) (message string, err error) {
	var ident string
	ident, err = committerIdent(ctx, c.Root)
	if err != nil {
		return message, err
	}
	trailer := "Signed-off-by: " + ident
	message = strings.TrimRight(c.Message, "\n") + "\n"
	lines := strings.Split(strings.TrimRight(message, "\n"), "\n")
	if strings.TrimSpace(lines[len(lines)-1]) == trailer {
		return message, err
	}
	if !strings.HasPrefix(lines[len(lines)-1], "Signed-off-by: ") {
		message += "\n"
	}
	message += trailer + "\n"
	return message, err
}

// configArgs are the -c overrides that put signing under the operator's control rather than
// the repository's: the gpg program, and signing itself when required.
func (c *Change) configArgs(_ context.Context, opts CommitOptions) (args []string) {
	if opts.GPG != "" {
		args = append(args, "-c", "gpg.program="+opts.GPG)
	}
	if opts.RequireSigning {
		args = append(args, "-c", "commit.gpgsign=true")
	}
	return args
}

// shouldSign reports whether the commit is signed: always when required, otherwise when the
// repository's configuration asks for it, as porcelain would.
func (c *Change) shouldSign(ctx context.Context, opts CommitOptions) (sign bool) {
	if opts.RequireSigning {
		sign = true
		return sign
	}
	out, err := git(ctx, c.Root, "config", "--bool", "--get", "commit.gpgsign")
	sign = err == nil && strings.TrimSpace(string(out)) == "true"
	return sign
}

// verifyLanded reads the commit back and confirms it carries the judged tree and message.
func (c *Change) verifyLanded(ctx context.Context, hash string, message string) (err error) {
	var out []byte
	out, err = git(ctx, c.Root, "rev-parse", hash+"^{tree}")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(out)) != c.Tree {
		err = fmt.Errorf("%w: tree %.12s, judged %.12s", ErrCommitMismatch, strings.TrimSpace(string(out)), c.Tree)
		return err
	}
	out, err = git(ctx, c.Root, "log", "-1", "--format=%B", hash)
	if err != nil {
		return err
	}
	if strings.TrimRight(string(out), "\n") != strings.TrimRight(message, "\n") {
		err = fmt.Errorf("%w: the message differs from the one judged", ErrCommitMismatch)
		return err
	}
	return err
}

// headCommit returns the hash HEAD points at, or an empty string on an unborn branch.
func headCommit(ctx context.Context, root string) (hash string, err error) {
	var born bool
	born, err = gitQuiet(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil || !born {
		return hash, err
	}
	var out []byte
	out, err = git(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return hash, err
	}
	hash = strings.TrimSpace(string(out))
	return hash, err
}

// committerIdent returns "Name <email>" for the committer git would use.
func committerIdent(ctx context.Context, root string) (ident string, err error) {
	var out []byte
	out, err = git(ctx, root, "var", "GIT_COMMITTER_IDENT")
	if err != nil {
		err = fmt.Errorf("failed to read the committer identity: %w", err)
		return ident, err
	}
	raw := strings.TrimSpace(string(out))
	end := strings.LastIndex(raw, ">")
	if end < 0 {
		err = fmt.Errorf("unexpected committer identity %q", raw)
		return ident, err
	}
	ident = raw[:end+1]
	return ident, err
}
