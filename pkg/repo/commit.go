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
// content no rule saw, and the commit is refused rather than quietly recording less.
var ErrIndexChanged = errors.New("the index changed after it was judged")

// ErrHeadChanged is returned, wrapped, when HEAD no longer points where it did at judgement.
// The judged tree is the whole index as it stood on that HEAD. Committed onto a HEAD that
// moved while the oracle ran, which can be minutes, it would also revert everything the
// intervening commit changed: a human's own fix, landed in their own window, silently
// undone by a commit that passed every rule. The change is judged again against the new HEAD.
var ErrHeadChanged = errors.New("HEAD moved after the change was judged")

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
	// GPG is the absolute path of the gpg program to sign with. It is consulted, and held to the
	// ownership test, only when a signature will be made; a host without gpg commits unsigned
	// changes as before. Empty leaves the program to git's configuration.
	GPG string
}

// Commit records the judged tree as a commit on HEAD, under the operator's git identity, with
// a sign-off trailer, using the judged message bytes. It is built from plumbing: the tree
// object written when the change was loaded is committed directly with commit-tree, onto the
// HEAD recorded at the same moment, and HEAD is advanced with update-ref against that recorded
// value, which is atomic, including on an unborn branch, where the ref must not yet exist. No
// porcelain runs, so no hook runs, and the index is never consulted at the moment of commit: a
// process racing to stage more cannot change what lands, and a commit that landed on HEAD
// since judgement is refused rather than built over. The landed commit is read back and
// compared to what was judged before success is reported. It returns the new commit's hash.
func (c *Change) Commit(ctx context.Context, opts CommitOptions) (hash string, err error) {
	if len(c.Files) == 0 && len(c.Deleted) == 0 {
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
	var head string
	head, err = headCommit(ctx, c.Root)
	if err != nil {
		return hash, err
	}
	if head != c.Head {
		err = fmt.Errorf("%w: judged on %.12s, found %.12s; run the judgement again", ErrHeadChanged, orUnborn(c.Head), orUnborn(head))
		return hash, err
	}
	parent := c.Head
	var sign bool
	sign, err = c.WillSign(ctx, opts)
	if err != nil {
		return hash, err
	}
	if sign {
		if opts.GPG == "" {
			err = errors.New("cannot sign: no signing program is pinned in the system configuration")
			return hash, err
		}
		err = TrustedPath(opts.GPG, c.Root, os.Getuid())
		if err != nil {
			err = fmt.Errorf("cannot sign: %w", err)
			return hash, err
		}
	}
	hash, err = c.record(ctx, message, parent, opts, sign)
	return hash, err
}

// record builds the commit object from the judged tree and advances HEAD to it, atomically
// against the HEAD that was read, then reads the result back.
func (c *Change) record(ctx context.Context, message string, parent string, opts CommitOptions, sign bool) (hash string, err error) {
	args := signingArgs(opts, sign)
	args = append(args, "commit-tree", c.Tree)
	if parent != "" {
		args = append(args, "-p", parent)
	}
	if sign {
		args = append(args, "-S")
	} else {
		args = append(args, "--no-gpg-sign")
	}
	var out []byte
	out, err = gitInput(ctx, c.Root, []byte(message), args...)
	if err != nil {
		err = fmt.Errorf("failed to build the commit: %w", err)
		return hash, err
	}
	hash = strings.TrimSpace(string(out))
	// The old value is the HEAD that was read, or the empty string, which tells git the ref
	// must not exist yet. Either way a racing commit makes this fail instead of being lost.
	_, err = git(ctx, c.Root, "update-ref", "-m", "aspis commit", "HEAD", hash, parent)
	if err != nil {
		err = fmt.Errorf("failed to advance HEAD: %w", err)
		return hash, err
	}
	err = c.verifyLanded(ctx, hash, message)
	return hash, err
}

// signingArgs are the -c overrides that make the signing decision binding in both directions.
// When signing, the format is forced to OpenPGP and the program to the pinned one, so neither
// gpg.format nor any program the repository names can take part; signing itself is forced on
// so the decision is not re-read from the repository. When not signing, nothing is pinned and
// --no-gpg-sign on the command keeps the repository from signing anyway.
func signingArgs(opts CommitOptions, sign bool) (args []string) {
	if !sign {
		return args
	}
	args = append(args, "-c", "gpg.format=openpgp", "-c", "gpg.program="+opts.GPG, "-c", "commit.gpgsign=true")
	return args
}

// WillSign reports whether the commit will be signed: always when required, otherwise when the
// repository's configuration asks for it. An unset variable is a no; any other failure to
// read it is an error, never a silent no, since the decision is then enforced in both
// directions and a wrong no would let the repository sign with a program nobody tested.
func (c *Change) WillSign(ctx context.Context, opts CommitOptions) (sign bool, err error) {
	if opts.RequireSigning {
		sign = true
		return sign, err
	}
	var set bool
	set, err = gitQuiet(ctx, c.Root, "config", "--bool", "--get", "commit.gpgsign")
	if err != nil || !set {
		return sign, err
	}
	var out []byte
	out, err = git(ctx, c.Root, "config", "--bool", "--get", "commit.gpgsign")
	if err != nil {
		err = fmt.Errorf("cannot decide whether to sign: %w", err)
		return sign, err
	}
	sign = strings.TrimSpace(string(out)) == "true"
	return sign, err
}

// verifyLanded reads the commit object back, through plumbing immune to the repository's
// encoding configuration, and confirms it carries the judged tree and message.
func (c *Change) verifyLanded(ctx context.Context, hash string, message string) (err error) {
	var out []byte
	out, err = git(ctx, c.Root, "cat-file", "commit", hash)
	if err != nil {
		return err
	}
	header, body, found := strings.Cut(string(out), "\n\n")
	if !found {
		err = fmt.Errorf("%w: commit object %.12s has no message", ErrCommitMismatch, hash)
		return err
	}
	if !strings.Contains(header, "\ntree "+c.Tree+"\n") && !strings.HasPrefix(header, "tree "+c.Tree+"\n") {
		err = fmt.Errorf("%w: tree is not %.12s", ErrCommitMismatch, c.Tree)
		return err
	}
	if strings.TrimRight(body, "\n") != strings.TrimRight(message, "\n") {
		err = fmt.Errorf("%w: the message differs from the one judged", ErrCommitMismatch)
		return err
	}
	return err
}

// orUnborn names an empty HEAD hash for an error message.
func orUnborn(hash string) (named string) {
	named = hash
	if named == "" {
		named = "an unborn branch"
	}
	return named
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

// signedOff returns the judged message with the committer's Signed-off-by trailer, placed by
// git itself through interpret-trailers, so where a trailer block begins and whether one
// already exists follow git's own rules rather than a copy of them.
func (c *Change) signedOff(ctx context.Context) (message string, err error) {
	var ident string
	ident, err = committerIdent(ctx, c.Root)
	if err != nil {
		return message, err
	}
	var out []byte
	out, err = gitInput(ctx, c.Root, []byte(c.Message), "interpret-trailers", "--if-exists", "addIfDifferent", "--trailer", "Signed-off-by: "+ident)
	if err != nil {
		err = fmt.Errorf("failed to add the sign-off: %w", err)
		return message, err
	}
	message = string(out)
	return message, err
}
