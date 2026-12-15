// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// ErrMessageRewritten is returned, wrapped, when adding the sign-off changed the message by
// anything other than the one sign-off line. The trailer step runs git, and git reads the
// repository's configuration, where trailer.*.cmd can substitute the output of any command
// into a trailer after the message was judged. Whatever the configuration does, the result
// must be the judged message plus exactly the expected line, or nothing lands.
var ErrMessageRewritten = errors.New("adding the sign-off changed the message")

// ErrNoIdentity is returned, wrapped, when no committer identity is available from a scope the
// author of the change does not write.
var ErrNoIdentity = errors.New("no committer identity in a trusted scope")

// Identity is the name and address a commit is recorded under, and signed off by.
type Identity struct {
	Name  string
	Email string
}

// String renders the identity as git writes it.
func (id Identity) String() (s string) {
	s = id.Name + " <" + id.Email + ">"
	return s
}

// CommitOptions govern how the commit is recorded.
type CommitOptions struct {
	// RequireSigning signs the commit regardless of the repository's own configuration, which
	// the author of the change can write. Without it, signing follows commit.gpgsign.
	RequireSigning bool
	// GPG is the absolute path of the gpg program to sign with. It is consulted, and held to the
	// ownership test, only when a signature will be made; a host without gpg commits unsigned
	// changes as before. Empty leaves the program to git's configuration.
	GPG string
	// Identity, when set, is the author, committer, and sign-off of every commit, pinned from
	// the system configuration. When empty the identity is read from git's system
	// configuration only; neither the global file, which the invoking user owns, nor the
	// repository's own, which the author of the change writes, names who certified a change.
	Identity Identity
	// SigningKey is the key every signature is made with, pinned from the system configuration.
	// A signature is refused without it: the repository's user.signingkey is the author's to
	// write, and a keyring the author can write holds whatever keys the author imports.
	SigningKey string
	// GNUPGHome is the keyring directory the signing program uses. Empty means .gnupg under the
	// invoking user's home directory as the password database records it, never as HOME says.
	GNUPGHome string
}

// Commit records the judged tree as a commit on HEAD, under the pinned or trusted identity,
// with a sign-off trailer, using the judged message bytes. It is built from plumbing: the tree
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
	var id Identity
	id, _, err = c.Identity(ctx, opts)
	if err != nil {
		return hash, err
	}
	var message string
	message, err = c.signedOff(ctx, id)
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
	var env []string
	if sign {
		env, err = signingEnv(c.Root, opts)
		if err != nil {
			return hash, err
		}
	}
	hash, err = c.record(ctx, message, parent, id, env, signingArgs(opts, sign), sign)
	return hash, err
}

// signingEnv checks everything a signature depends on and returns the environment it is made
// in. The program must be pinned and pass the ownership test; the key must be pinned, since
// user.signingkey in the repository is the author's to write and a keyring the author can write
// holds whatever keys the author imports; and the keyring directory is the pinned one, or
// .gnupg under the home directory the password database records, never the one HOME names.
func signingEnv(root string, opts CommitOptions) (env []string, err error) {
	if opts.GPG == "" {
		err = errors.New("cannot sign: no signing program is pinned in the system configuration (tools.gpg)")
		return env, err
	}
	err = TrustedPath(opts.GPG, root, os.Getuid())
	if err != nil {
		err = fmt.Errorf("cannot sign: %w", err)
		return env, err
	}
	if opts.SigningKey == "" {
		err = errors.New("cannot sign: no signing key is pinned in the system configuration (commit.signing_key)")
		return env, err
	}
	home := opts.GNUPGHome
	if home == "" {
		var userHome string
		userHome, err = HomeDir()
		if err != nil {
			err = fmt.Errorf("cannot sign: failed to locate the keyring, and HOME is not consulted; pin tools.gnupg_home in the system configuration: %w", err)
			return env, err
		}
		home = filepath.Join(userHome, ".gnupg")
	}
	env = append(env, "GNUPGHOME="+home)
	return env, err
}

// record builds the commit object from the judged tree, confirms it is what was judged, and
// only then advances HEAD to it, atomically against the HEAD that was read. The author and
// committer are set in the environment of the one git call that records them, so neither the
// repository's configuration nor the invoking environment, which the author of the change
// controls, has a say in whose name the commit carries. The object is checked before the ref
// moves, so a mismatch refuses with nothing published rather than reporting failure over a
// branch tip that already carries it.
func (c *Change) record(ctx context.Context, message string, parent string, id Identity, env []string, args []string, sign bool) (hash string, err error) {
	args = append(args, "commit-tree", c.Tree)
	if parent != "" {
		args = append(args, "-p", parent)
	}
	if sign {
		args = append(args, "-S")
	} else {
		args = append(args, "--no-gpg-sign")
	}
	env = append(env,
		"GIT_AUTHOR_NAME="+id.Name, "GIT_AUTHOR_EMAIL="+id.Email,
		"GIT_COMMITTER_NAME="+id.Name, "GIT_COMMITTER_EMAIL="+id.Email,
	)
	var out []byte
	out, err = gitRun(ctx, c.Root, env, []byte(message), args...)
	if err != nil {
		err = fmt.Errorf("failed to build the commit: %w", err)
		return hash, err
	}
	hash = strings.TrimSpace(string(out))
	err = c.verifyBuilt(ctx, hash, message)
	if err != nil {
		return hash, err
	}
	// The old value is the HEAD that was read, or the empty string, which tells git the ref
	// must not exist yet. Either way a racing commit makes this fail instead of being lost.
	_, err = git(ctx, c.Root, "update-ref", "-m", "aspis commit", "HEAD", hash, parent)
	if err != nil {
		err = fmt.Errorf("failed to advance HEAD: %w", err)
		return hash, err
	}
	return hash, err
}

// signingArgs are the -c overrides that make the signing decision binding in both directions.
// When signing, the format is forced to OpenPGP, the program to the pinned one, and the key to
// the pinned one, so neither gpg.format, nor any program, nor any key the repository names can
// take part; signing itself is forced on so the decision is not re-read from the repository.
// When not signing, nothing is pinned and --no-gpg-sign on the command keeps the repository
// from signing anyway.
func signingArgs(opts CommitOptions, sign bool) (args []string) {
	if !sign {
		return args
	}
	args = append(args, "-c", "gpg.format=openpgp", "-c", "gpg.program="+opts.GPG, "-c", "user.signingkey="+opts.SigningKey, "-c", "commit.gpgsign=true")
	return args
}

// WillSign reports whether the commit will be signed: always when required, otherwise when a
// trusted scope of git's configuration asks for it, otherwise when the repository's own
// configuration asks for it. The repository may ask for a signature; it may not refuse one,
// since its configuration is the author's to write and a signature is what the human's
// identity on the commit rests on. An unset variable is a no; any other failure to read it is
// an error, never a silent no, since the decision is then enforced in both directions and a
// wrong no would let the repository sign with a program nobody tested.
func (c *Change) WillSign(ctx context.Context, opts CommitOptions) (sign bool, err error) {
	if opts.RequireSigning {
		sign = true
		return sign, err
	}
	var trusted string
	trusted, err = trustedConfig(ctx, c.Root, "commit.gpgsign", "--bool")
	if err != nil {
		err = fmt.Errorf("cannot decide whether to sign: %w", err)
		return sign, err
	}
	if trusted == "true" {
		sign = true
		return sign, err
	}
	// Only the repository itself may ask; the trusted scopes were read above with their own
	// meaning, and reading them again here would let a pinned no be outvoted by a system yes.
	var out []byte
	var set bool
	out, set, err = gitMaybe(ctx, c.Root, "config", "--local", "--bool", "--get-all", "commit.gpgsign")
	if err != nil {
		err = fmt.Errorf("cannot decide whether to sign: %w", err)
		return sign, err
	}
	if !set {
		return sign, err
	}
	for _, v := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if v == "true" {
			sign = true
			return sign, err
		}
	}
	return sign, err
}

// Identity resolves who the commit is recorded under: the identity pinned in the system
// configuration when there is one, otherwise user.name and user.email from git's system
// configuration. The global file is not read on any call this package makes, since the
// invoking user owns it and the environment that selects it, and the repository's own is never
// consulted, since the author of the change writes it; a commit the proctor records is a claim
// about who certified the change. pinned reports which source answered.
func (c *Change) Identity(ctx context.Context, opts CommitOptions) (id Identity, pinned bool, err error) {
	if opts.Identity.Name != "" && opts.Identity.Email != "" {
		id = opts.Identity
		pinned = true
		return id, pinned, err
	}
	id.Name, err = trustedConfig(ctx, c.Root, "user.name")
	if err != nil {
		return id, pinned, err
	}
	id.Email, err = trustedConfig(ctx, c.Root, "user.email")
	if err != nil {
		return id, pinned, err
	}
	if id.Name == "" || id.Email == "" {
		err = fmt.Errorf("%w: set commit.identity in the system configuration, or user.name and user.email in git's system configuration; neither the global nor the repository's own configuration is consulted", ErrNoIdentity)
		return id, pinned, err
	}
	return id, pinned, err
}

// trustedConfig reads one key from the scopes above the repository, the last value set in any
// of them, and ignores the repository's own and any scope below it. The global scope is read
// from the file this package pins, which outside tests is no file at all. flags, such as
// --bool, are passed to git config ahead of the key.
func trustedConfig(ctx context.Context, root string, key string, flags ...string) (value string, err error) {
	args := append([]string{"config", "--show-scope"}, flags...)
	args = append(args, "--get-all", key)
	var out []byte
	var found bool
	out, found, err = gitMaybe(ctx, root, args...)
	if err != nil {
		err = fmt.Errorf("failed to read %s: %w", key, err)
		return value, err
	}
	if !found {
		return value, err
	}
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		scope, v, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if scope == "system" || scope == "global" {
			value = v
		}
	}
	return value, err
}

// verifyBuilt reads the commit object back, through plumbing immune to the repository's
// encoding configuration, and confirms it carries the judged tree and message, before any ref
// points at it.
func (c *Change) verifyBuilt(ctx context.Context, hash string, message string) (err error) {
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
		err = fmt.Errorf("failed to read HEAD: %w", err)
		return hash, err
	}
	hash = strings.TrimSpace(string(out))
	return hash, err
}

// signedOff returns the judged message with the identity's Signed-off-by trailer, placed by
// git itself through interpret-trailers, so where a trailer block begins and whether one
// already exists follow git's own rules rather than a copy of them. The call runs without the
// system or global configuration, and whatever configuration still reaches it, the result is
// held to one invariant: it is the judged message with exactly the expected line added, or
// unchanged because that line was already there. Anything else is refused.
func (c *Change) signedOff(ctx context.Context, id Identity) (message string, err error) {
	trailer := "Signed-off-by: " + id.String()
	env := []string{"GIT_CONFIG_NOSYSTEM=1"}
	var out []byte
	out, err = gitRun(ctx, c.Root, env, []byte(c.Message), "interpret-trailers", "--if-exists", "addIfDifferent", "--trailer", trailer)
	if err != nil {
		err = fmt.Errorf("failed to add the sign-off: %w", err)
		return message, err
	}
	message = string(out)
	err = checkSignOff(c.Message, message, trailer)
	return message, err
}

// checkSignOff admits exactly three results from the trailer step: the judged message with the
// trailer line appended to its trailer block, the judged message with a new trailer block
// holding only that line, or the judged message unchanged when it already carries the line.
func checkSignOff(judged string, signed string, trailer string) (err error) {
	base := strings.TrimRight(judged, "\n") + "\n"
	switch signed {
	case base + trailer + "\n", base + "\n" + trailer + "\n":
		return err
	case base:
		if strings.HasPrefix(base, trailer+"\n") || strings.Contains(base, "\n"+trailer+"\n") {
			return err
		}
		err = fmt.Errorf("%w: the sign-off %q was not added", ErrMessageRewritten, trailer)
		return err
	default:
		err = fmt.Errorf("%w: the result differs from the judged message by more than the line %q; the repository's trailer configuration is not trusted", ErrMessageRewritten, trailer)
		return err
	}
}
