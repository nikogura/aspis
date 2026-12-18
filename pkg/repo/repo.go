// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

// Package repo reads the change a gate is asked to judge: the staged files, their contents as
// they will be committed, the commit message, the repository's ecosystems, and the operator's
// configuration and recorded exceptions. It consumes a git repository and emits a Change.
package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// ConfigFile is the per-repository configuration, relative to the root.
const ConfigFile = ".aspis.yaml"

// ExceptionsFile records waived rules, relative to the root.
const ExceptionsFile = ".aspis/exceptions.yaml"

// Config is the operator's per-repository configuration.
type Config struct {
	// Enabled lists the optional rule gates this repository turns on, such as "dco" or "public".
	Enabled []string `yaml:"enabled"`
	// Ecosystems adds to or overrides the detected ecosystems.
	Ecosystems []string `yaml:"ecosystems"`
	// Checks are the repository's own oracle: commands that must exit zero before a change may
	// land. Each runs through sh -c at the repository root.
	Checks []Command `yaml:"checks"`
}

// Command is one named shell command in the repository's oracle.
type Command struct {
	Name string `yaml:"name"`
	Run  string `yaml:"run"`
}

// Exception is one recorded waiver of a rule.
type Exception struct {
	Rule    string `yaml:"rule"`
	Path    string `yaml:"path"`
	Reason  string `yaml:"reason"`
	By      string `yaml:"by"`
	Date    string `yaml:"date"`
	Expires string `yaml:"expires"`
}

// Exceptions is the recorded set of waivers.
type Exceptions struct {
	Exceptions []Exception `yaml:"exceptions"`
}

// Change is the staged change under judgement.
type Change struct {
	Root       string
	Files      []string
	Message    string
	Ecosystems map[string]bool
	Enabled    map[string]bool
	Exceptions []Exception
	Checks     []Command
	// Deleted lists the paths the change removes. They have no content to read, but a path rule
	// sees them, and a change that only deletes is still a change.
	Deleted []string
	// Tree is the hash of the index as it was when the change was loaded. Commit refuses to
	// record an index that no longer hashes to it: what is judged is what lands.
	Tree string
	// Head is the commit HEAD pointed at when the change was loaded, or empty on an unborn
	// branch. The judged tree is a snapshot of the whole index against that HEAD; committed
	// onto any other parent it would also undo whatever that parent changed, which is a
	// difference no rule saw. Commit refuses a HEAD that has moved.
	Head string
	// StandingGates are the gates the human's standing configuration enabled, so that a
	// refusal caused by one of them can name where it came from.
	StandingGates []string
	contents      map[string][]byte
	// blobs maps each path with content to the object id the index records for it, read in
	// the same listing as the paths. Content is read by that id and never by name, so what a
	// rule judges is the object that lands under the path it was told it is judging.
	blobs map[string]string
}

// ErrNotRepository is returned, wrapped, when root is not inside a git work tree.
var ErrNotRepository = errors.New("not a git repository")

// gitPath is the git binary every operation runs. Advice may use whatever git PATH finds; a
// commit may not, since PATH belongs to the author of the change and a shim named git could
// answer every question this package asks. The commit path pins it from the installed system
// configuration, by absolute path, after that path has passed the ownership test.
//
//nolint:gochecknoglobals // one process-wide path, pinned once from the system configuration
var gitPath = "git"

// SetGitPath names the git binary every later operation runs.
func SetGitPath(path string) {
	gitPath = path
}

// ErrGateConfigDrift is returned, wrapped, when the gate's configuration in the work tree
// differs from the last committed version. The gate reads its configuration from HEAD, the
// version a human committed, never from the work tree, where the author of the change could
// have written anything. A changed configuration is committed by a human first.
var ErrGateConfigDrift = errors.New("gate configuration differs from HEAD")

// Load reads the staged change at root. messagePath, when not empty, names a file holding the
// commit message to be judged.
func Load(ctx context.Context, root string, messagePath string) (c Change, err error) {
	c.Root, err = topLevel(ctx, root)
	if err != nil {
		return c, err
	}
	err = noOperationInProgress(ctx, c.Root)
	if err != nil {
		return c, err
	}
	err = noIntentToAdd(ctx, c.Root)
	if err != nil {
		return c, err
	}
	c.Files, c.Deleted, c.blobs, err = stagedPaths(ctx, c.Root)
	if err != nil {
		return c, err
	}
	c.Tree, err = indexTree(ctx, c.Root)
	if err != nil {
		return c, err
	}
	c.Head, err = headCommit(ctx, c.Root)
	if err != nil {
		return c, err
	}
	c.contents = make(map[string][]byte, len(c.Files))
	if messagePath != "" {
		var msg []byte
		msg, err = os.ReadFile(messagePath) //nolint:gosec // the message path is operator-supplied by design
		if err != nil {
			err = fmt.Errorf("failed to read commit message %s: %w", messagePath, err)
			return c, err
		}
		c.Message = CleanMessage(string(msg))
	}
	err = c.configure(ctx)
	return c, err
}

// configure reads the gate's configuration and waivers from both scopes, the repository's from
// HEAD and the human's from their home, and lays the repository's over the standing one.
func (c *Change) configure(ctx context.Context) (err error) {
	var cfg Config
	cfg, err = loadConfig(ctx, c.Root)
	if err != nil {
		return err
	}
	var home Config
	home, err = loadUserConfig()
	if err != nil {
		return err
	}
	cfg = cfg.merge(home)
	c.Checks = cfg.Checks
	c.Enabled = make(map[string]bool, len(cfg.Enabled))
	for _, e := range cfg.Enabled {
		c.Enabled[e] = true
	}
	c.StandingGates = home.Enabled
	c.Ecosystems = detectEcosystems(c.Root)
	for _, e := range cfg.Ecosystems {
		c.Ecosystems[e] = true
	}
	c.Exceptions, err = loadExceptions(ctx, c.Root)
	if err != nil {
		return err
	}
	err = refuseUserExceptions()
	return err
}

// merge lays the repository's configuration over the user's standing one. The standing scope
// may strengthen a judgement and never weaken one, because the author of a change can write
// it, and only one thing in the configuration can do nothing but strengthen: an enabled gate
// brings rules into force. An ecosystem does not, since a rule may be scoped out of an
// ecosystem as well as into one, so ecosystems come from the repository alone, and the oracle
// likewise. A standing ecosystem or oracle is refused when it is read, not ignored here.
func (c Config) merge(user Config) (merged Config) {
	merged = c
	merged.Enabled = union(user.Enabled, c.Enabled)
	return merged
}

func union(first []string, second []string) (all []string) {
	seen := make(map[string]bool, len(first)+len(second))
	for _, list := range [][]string{first, second} {
		for _, s := range list {
			if seen[s] {
				continue
			}
			seen[s] = true
			all = append(all, s)
		}
	}
	return all
}

// ErrNotStaged is returned, wrapped, when content is asked for a path the change does not stage.
var ErrNotStaged = errors.New("path is not staged with content")

// Read returns the staged content of path, as it will be committed. The content is the object
// the index records for the path, read by its id. A path is never handed to git's revision
// parser, where a name such as "0:README.md" would mean the stage-zero entry of another file.
func (c *Change) Read(ctx context.Context, path string) (data []byte, err error) {
	var cached bool
	data, cached = c.contents[path]
	if cached {
		return data, err
	}
	id, staged := c.blobs[path]
	if !staged {
		err = fmt.Errorf("failed to read staged content of %s: %w", path, ErrNotStaged)
		return data, err
	}
	data, err = git(ctx, c.Root, "cat-file", "blob", id)
	if err != nil {
		err = fmt.Errorf("failed to read staged content of %s: %w", path, err)
		return data, err
	}
	c.contents[path] = data
	return data, err
}

// HasFile reports whether name exists in the work tree at the root.
func (c *Change) HasFile(name string) (present bool) {
	_, err := os.Stat(filepath.Join(c.Root, name))
	present = err == nil
	return present
}

// Exempt reports whether rule is waived for path by a recorded, unexpired exception. A waiver
// with no path covers the whole repository.
func (c *Change) Exempt(rule string, path string, now time.Time) (exempt bool, reason string) {
	for _, e := range c.Exceptions {
		if e.Rule != rule {
			continue
		}
		if e.Expires != "" {
			expiry, parseErr := time.Parse("2006-01-02", e.Expires)
			if parseErr == nil && now.After(expiry) {
				continue
			}
		}
		if e.Path != "" && !pathMatches(e.Path, path) {
			continue
		}
		exempt = true
		reason = e.Reason
		return exempt, reason
	}
	return exempt, reason
}

func topLevel(ctx context.Context, root string) (top string, err error) {
	var out []byte
	out, err = git(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		err = fmt.Errorf("%w: %s", ErrNotRepository, root)
		return top, err
	}
	top = strings.TrimSpace(string(out))
	return top, err
}

// indexTree hashes the index as a tree object. The same staged content always hashes the
// same, so the hash taken at load and the hash taken at commit either agree or the index was
// touched in between.
func indexTree(ctx context.Context, root string) (tree string, err error) {
	var out []byte
	out, err = git(ctx, root, "write-tree")
	if err != nil {
		err = fmt.Errorf("failed to hash the index: %w", err)
		return tree, err
	}
	tree = strings.TrimSpace(string(out))
	return tree, err
}

func git(ctx context.Context, dir string, args ...string) (out []byte, err error) {
	out, err = gitRun(ctx, dir, nil, nil, args...)
	return out, err
}

func gitInput(ctx context.Context, dir string, input []byte, args ...string) (out []byte, err error) {
	out, err = gitRun(ctx, dir, nil, input, args...)
	return out, err
}

// globalGitConfig is the file git reads as the global configuration on every call this
// package makes. The global file belongs to the invoking user, who is the author of the change,
// and the environment that selects it, HOME and XDG_CONFIG_HOME, is the author's too, so no
// global file is read at all: the scopes left are the system file, which root owns, and the
// repository's own, which is never trusted with anything that matters. Package tests point
// this at a fixture to stand in for a trusted scope.
//
//nolint:gochecknoglobals // one process-wide path; a seam for in-process tests only
var globalGitConfig = os.DevNull

// gitEnv is the environment every git call runs with. The invoking environment belongs to the
// author of the change, and git reads it before any configuration, so it is not passed through
// but set: every GIT_* variable is removed, since GIT_DIR and GIT_INDEX_FILE would redirect the
// repository, GIT_CONFIG_PARAMETERS would inject configuration, and GIT_AUTHOR_* and
// GIT_COMMITTER_* would name the identity; GNUPGHOME is removed, since it would point the
// signing program at a planted keyring; and GIT_CONFIG_GLOBAL is set so that HOME chooses no
// configuration file. What this package wants set, it sets itself, after these.
func gitEnv(extra []string) (env []string) {
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") || strings.HasPrefix(kv, "GNUPGHOME=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "GIT_CONFIG_GLOBAL="+globalGitConfig)
	env = append(env, extra...)
	return env
}

func gitRun(ctx context.Context, dir string, extraEnv []string, input []byte, args ...string) (out []byte, err error) {
	cmd := exec.CommandContext(ctx, gitPath, args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(extraEnv)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err = cmd.Output()
	if err != nil {
		err = fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		return out, err
	}
	return out, err
}

// committedGateFile reads one of the gate's own files from HEAD and refuses a work tree or an
// index that disagrees with it. HEAD is the last version a human committed; the work tree is
// whatever the author of the change wrote. The comparison goes through git, so content filters
// such as autocrlf do not make an honestly committed file look changed. A repository with no
// HEAD, or no committed copy, has no configuration, and a copy in the work tree alone is drift
// until it is committed.
func committedGateFile(ctx context.Context, root string, name string) (data []byte, present bool, err error) {
	var inHead bool
	data, inHead, err = headFile(ctx, root, name)
	if err != nil {
		return data, present, err
	}
	var onDisk bool
	onDisk, err = fileExists(filepath.Join(root, name))
	if err != nil {
		err = fmt.Errorf("failed to read %s: %w", name, err)
		return data, present, err
	}
	if !inHead {
		var staged bool
		staged, err = inIndex(ctx, root, name)
		if err != nil {
			return data, present, err
		}
		if staged {
			err = fmt.Errorf("%w: %s is staged but not in HEAD; a human commits it first", ErrGateConfigDrift, name)
			return data, present, err
		}
	}
	switch {
	case !inHead && !onDisk:
		return data, present, err
	case !inHead:
		err = fmt.Errorf("%w: %s exists in the work tree but not in HEAD; a human commits it first", ErrGateConfigDrift, name)
		return data, present, err
	case !onDisk:
		err = fmt.Errorf("%w: %s is committed but missing from the work tree", ErrGateConfigDrift, name)
		return data, present, err
	}
	var same bool
	same, err = gitQuiet(ctx, root, "diff", "--quiet", "HEAD", "--", name)
	if err != nil {
		return data, present, err
	}
	if !same {
		err = fmt.Errorf("%w: %s in the work tree differs from HEAD; a human commits it first", ErrGateConfigDrift, name)
		return data, present, err
	}
	same, err = gitQuiet(ctx, root, "diff", "--quiet", "--cached", "HEAD", "--", name)
	if err != nil {
		return data, present, err
	}
	if !same {
		err = fmt.Errorf("%w: %s is staged with changes; a human commits it first", ErrGateConfigDrift, name)
		return data, present, err
	}
	present = true
	return data, present, err
}

// headFile returns the content of name at HEAD, and whether it exists there. A repository
// with no commits has nothing at HEAD. Only git's "no" is taken as absence; any other failure
// is an error, so a broken repository never reads as one with no configuration.
func headFile(ctx context.Context, root string, name string) (data []byte, present bool, err error) {
	var hasHead bool
	hasHead, err = gitQuiet(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil || !hasHead {
		return data, present, err
	}
	var exists bool
	exists, err = gitQuiet(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD:"+name)
	if err != nil || !exists {
		return data, present, err
	}
	data, err = git(ctx, root, "show", "HEAD:"+name)
	if err != nil {
		err = fmt.Errorf("failed to read %s from HEAD: %w", name, err)
		return data, present, err
	}
	present = true
	return data, present, err
}

func loadConfig(ctx context.Context, root string) (cfg Config, err error) {
	var data []byte
	var present bool
	data, present, err = committedGateFile(ctx, root, ConfigFile)
	if err != nil || !present {
		return cfg, err
	}
	err = decodeStrict(data, &cfg)
	if err != nil {
		err = fmt.Errorf("failed to decode %s: %w", ConfigFile, err)
		return cfg, err
	}
	return cfg, err
}

func loadExceptions(ctx context.Context, root string) (list []Exception, err error) {
	var data []byte
	var present bool
	data, present, err = committedGateFile(ctx, root, ExceptionsFile)
	if err != nil || !present {
		return list, err
	}
	list, err = parseExceptions(ExceptionsFile, data)
	return list, err
}

// parseExceptions decodes a waivers file strictly and refuses any waiver without a rule and a
// reason, or with an expiry that cannot be read, since a waiver that cannot expire is refused.
func parseExceptions(name string, data []byte) (list []Exception, err error) {
	var file Exceptions
	err = decodeStrict(data, &file)
	if err != nil {
		err = fmt.Errorf("failed to decode %s: %w", name, err)
		return list, err
	}
	for i, e := range file.Exceptions {
		if e.Rule == "" || e.Reason == "" {
			err = fmt.Errorf("%s: exception %d needs a rule and a reason", name, i)
			return list, err
		}
		if e.Expires != "" {
			_, parseErr := time.Parse("2006-01-02", e.Expires)
			if parseErr != nil {
				err = fmt.Errorf("%s: exception %d for %s has an unreadable expiry %q; a waiver that cannot expire is refused", name, i, e.Rule, e.Expires)
				return list, err
			}
		}
	}
	list = file.Exceptions
	return list, err
}

// UserConfigFile is the human's standing configuration, relative to their home directory,
// read on every repository beneath the repository's own. There is no HEAD to read it from, and
// a root-owned file inside a home directory the user can write would still fail the ownership
// walk, rightly, since it could be renamed aside. So the standing scope is trusted with
// nothing that could weaken a judgement: it may enable gates, which only bring rules into
// force, and nothing else. It may not name ecosystems, since a rule can be scoped out of one;
// it may not choose the oracle; it may not waive a rule. Those come from the repository's
// committed files. Standing waivers across every repository would belong in a root-owned file
// under /etc/aspis held to the ownership test; that is not built, and the home file is refused
// the role.
const UserConfigFile = ".aspis.yaml"

// UserExceptionsFile is where a standing waivers file would sit. Its presence is refused by
// name, so that a waiver written there is never silently ignored either.
const UserExceptionsFile = ".aspis/exceptions.yaml"

// userHome is the directory the standing configuration is read under. Empty means the invoking
// user's home as the password database records it, never as HOME says, since the environment is
// the author's. Package tests, and consumers' tests, point it at a fixture.
//
//nolint:gochecknoglobals // one process-wide path; a seam for tests only
var userHome string

// SetUserHome names the directory the standing configuration is read under, for tests.
func SetUserHome(path string) {
	userHome = path
}

// ErrNoHome is returned, wrapped, when the invoking user has no entry in the password database
// this binary can read. It is built without cgo, so the lookup reads /etc/passwd and not the
// name service, and a user known only to a directory service is absent from it.
var ErrNoHome = errors.New("the invoking user is not in the password database")

// HomeDir is the invoking user's home directory as the password database records it. The
// lookup is by uid and has no fallback: user.Current would read HOME when the uid is absent,
// and HOME is the author's to set.
func HomeDir() (home string, err error) {
	home = userHome
	if home != "" {
		return home, err
	}
	var u *user.User
	u, err = user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrNoHome, err)
		return home, err
	}
	home = u.HomeDir
	return home, err
}

// userFile reads one standing-configuration file. Absence is an answer, not an error. A
// symbolic link is refused: a link planted once would hand the scope to whatever it points at
// for good, and the file is read without an ownership test, so it is read as itself or not at
// all. Anything but a regular file is refused for the same reason, and because a named pipe
// in its place would hold every judgement open forever.
func userFile(name string) (data []byte, present bool, err error) {
	var home string
	home, err = HomeDir()
	if err != nil {
		return data, present, err
	}
	path := filepath.Join(home, name)
	var info os.FileInfo
	info, err = os.Lstat(path)
	// A parent that is not a directory holds nothing, so a file beneath it is absent.
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		err = nil
		return data, present, err
	}
	if err != nil {
		err = fmt.Errorf("failed to read ~/%s: %w", name, err)
		return data, present, err
	}
	if !info.Mode().IsRegular() {
		err = fmt.Errorf("~/%s is not a regular file and is refused; the standing configuration is read as itself or not at all", name)
		return data, present, err
	}
	data, err = os.ReadFile(path) //nolint:gosec // the home directory is the invoking user's by construction
	if err != nil {
		err = fmt.Errorf("failed to read ~/%s: %w", name, err)
		return data, present, err
	}
	present = true
	return data, present, err
}

// loadUserConfig reads the standing configuration and refuses every part of it that could
// weaken a judgement: an oracle, and ecosystems, since a rule may be scoped out of one. Only
// enabled gates remain, and a gate can only bring rules into force. A user absent from the
// password database has no standing configuration: the scope can only strengthen, so reading
// none loses nothing a judgement rests on, and the absence is reported to the human rather
// than guessed around through HOME.
func loadUserConfig() (cfg Config, err error) {
	var data []byte
	var present bool
	data, present, err = userFile(UserConfigFile)
	if errors.Is(err, ErrNoHome) {
		err = nil
		return cfg, err
	}
	if err != nil || !present {
		return cfg, err
	}
	err = decodeStrict(data, &cfg)
	if err != nil {
		err = fmt.Errorf("failed to decode ~/%s: %w", UserConfigFile, err)
		return cfg, err
	}
	if len(cfg.Checks) > 0 {
		err = fmt.Errorf("~/%s names an oracle; the standing configuration may only enable gates, and the oracle comes from the repository's committed %s", UserConfigFile, ConfigFile)
		return cfg, err
	}
	if len(cfg.Ecosystems) > 0 {
		err = fmt.Errorf("~/%s names ecosystems; the standing configuration may only enable gates, since a rule can be scoped out of an ecosystem, and ecosystems come from the repository's committed %s", UserConfigFile, ConfigFile)
		return cfg, err
	}
	return cfg, err
}

// StandingSource names where the standing configuration was read from, for the commit preview:
// the file, its absence, or the reason it could not be looked for.
func StandingSource() (source string) {
	home, err := HomeDir()
	if err != nil {
		source = "not read: " + err.Error()
		return source
	}
	path := filepath.Join(home, UserConfigFile)
	_, statErr := os.Lstat(path)
	if statErr != nil {
		source = "none (~/" + UserConfigFile + " absent)"
		return source
	}
	source = "~/" + UserConfigFile
	return source
}

// refuseUserExceptions refuses a standing waivers file by name rather than ignoring it, so a
// waiver written where it has no force is never mistaken for one that has.
func refuseUserExceptions() (err error) {
	var present bool
	_, present, err = userFile(UserExceptionsFile)
	if errors.Is(err, ErrNoHome) {
		err = nil
		return err
	}
	if err != nil || !present {
		return err
	}
	err = fmt.Errorf("~/%s is not honoured; a waiver comes only from the repository's committed %s, where a human recorded it", UserExceptionsFile, ExceptionsFile)
	return err
}

// detectEcosystems reads the markers each ecosystem leaves at the root of a repository.
func detectEcosystems(root string) (eco map[string]bool) {
	eco = map[string]bool{}
	markers := map[string]string{
		"go.mod":           "go",
		"package.json":     "node",
		"Cargo.toml":       "rust",
		"pyproject.toml":   "python",
		"requirements.txt": "python",
		"PROJECT":          "kubebuilder",
	}
	for file, name := range markers {
		_, err := os.Stat(filepath.Join(root, file))
		if err == nil {
			eco[name] = true
		}
	}
	return eco
}

// Git runs a git command in dir and returns its standard output. Checks that need the
// repository's history, rather than its index, go through it.
func Git(ctx context.Context, dir string, args ...string) (out []byte, err error) {
	out, err = git(ctx, dir, args...)
	return out, err
}

// gitQuiet asks git a yes-or-no question answered by exit status: zero is yes, one is no, and
// anything else is a failure that propagates rather than passing for an answer.
func gitQuiet(ctx context.Context, dir string, args ...string) (yes bool, err error) {
	_, yes, err = gitMaybe(ctx, dir, args...)
	return yes, err
}

// gitMaybe runs a git command whose exit status 1 is an answer, not a failure: found reports
// success, and out carries the output when found. Any other failure is an error.
func gitMaybe(ctx context.Context, dir string, args ...string) (out []byte, found bool, err error) {
	cmd := exec.CommandContext(ctx, gitPath, args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(nil)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	var runErr error
	out, runErr = cmd.Output()
	if runErr == nil {
		found = true
		return out, found, err
	}
	var exit *exec.ExitError
	if errors.As(runErr, &exit) && exit.ExitCode() == 1 {
		return out, found, err
	}
	err = fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), runErr, strings.TrimSpace(stderr.String()))
	return out, found, err
}

// fileExists reports whether path exists; absence is an answer, any other failure an error.
func fileExists(path string) (exists bool, err error) {
	_, statErr := os.Stat(path)
	switch {
	case statErr == nil:
		exists = true
	case errors.Is(statErr, os.ErrNotExist):
	default:
		err = statErr
	}
	return exists, err
}

// inIndex reports whether name has an entry in the index.
func inIndex(ctx context.Context, root string, name string) (staged bool, err error) {
	var out []byte
	out, err = git(ctx, root, "ls-files", "--cached", "--", name)
	if err != nil {
		err = fmt.Errorf("failed to read the index for %s: %w", name, err)
		return staged, err
	}
	staged = len(bytes.TrimSpace(out)) > 0
	return staged, err
}

// decodeStrict decodes YAML and refuses any field the target does not declare. A misspelled key
// in a file that governs the gate must fail loudly, never silently do nothing, and so must a
// second document, which a single decode would drop along with every gate it enables.
func decodeStrict(data []byte, target any) (err error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err = dec.Decode(target)
	if errors.Is(err, io.EOF) {
		err = nil
		return err
	}
	if err != nil {
		return err
	}
	var extra yaml.Node
	err = dec.Decode(&extra)
	if errors.Is(err, io.EOF) {
		err = nil
		return err
	}
	if err != nil {
		return err
	}
	err = ErrMultipleDocuments
	return err
}

// ErrMultipleDocuments is returned when a gate file holds more than one YAML document. Only the
// first would be read, so the rest would be ignored without a word.
var ErrMultipleDocuments = errors.New("holds more than one YAML document; a gate file is one document")

// TopLevel returns the root of the work tree containing dir.
func TopLevel(ctx context.Context, dir string) (root string, err error) {
	root, err = topLevel(ctx, dir)
	return root, err
}

// CleanMessage normalises a commit message the way git's whitespace cleanup does: trailing
// whitespace stripped from every line, runs of blank lines collapsed to one, leading and
// trailing blank lines removed, one final newline. It runs before judgement, so the form judged
// is the form committed.
func CleanMessage(raw string) (clean string) {
	var lines []string
	blank := true
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			if !blank {
				lines = append(lines, "")
			}
			blank = true
			continue
		}
		blank = false
		lines = append(lines, line)
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return clean
	}
	clean = strings.Join(lines, "\n") + "\n"
	return clean
}

// Paths lists every path the change touches: those with content and those it deletes.
func (c *Change) Paths() (paths []string) {
	paths = append(append(paths, c.Files...), c.Deleted...)
	return paths
}

// ErrUnjudgeableState is returned, wrapped, when the index holds a path in a state no rule knows
// how to judge, such as an unresolved merge. The enumeration fails closed: a state this code
// does not name is refused, not passed.
var ErrUnjudgeableState = errors.New("the index holds a path in a state the gate cannot judge")

// stagedPaths lists every path the index changes against HEAD, by state. Rename detection is
// off, so a renamed file is an addition and a deletion and the old path is seen; a type change,
// such as a file replaced by a symbolic link, is content to be read like any other. Any state not
// named here refuses the change. Each path with content is listed with the object id the index
// records for it, so the content judged is bound to the listing judged.
func stagedPaths(ctx context.Context, root string) (files []string, deleted []string, blobs map[string]string, err error) {
	var out []byte
	out, err = git(ctx, root, "diff", "--cached", "--raw", "--no-abbrev", "--no-renames", "-z")
	if err != nil {
		err = fmt.Errorf("failed to list staged paths: %w", err)
		return files, deleted, blobs, err
	}
	blobs = make(map[string]string)
	fields := bytes.Split(out, []byte{0})
	for i := 0; i+1 < len(fields); i += 2 {
		path := string(fields[i+1])
		var id, status string
		id, status, err = rawEntry(string(fields[i]), path)
		if err != nil {
			return files, deleted, blobs, err
		}
		switch status {
		case "A", "M", "T":
			files = append(files, path)
			blobs[path] = id
		case "D":
			deleted = append(deleted, path)
		default:
			err = fmt.Errorf("%w: %s is in state %q", ErrUnjudgeableState, path, status)
			return files, deleted, blobs, err
		}
	}
	return files, deleted, blobs, err
}

// rawEntry parses one line of git's raw diff format, ":<old mode> <new mode> <old id> <new id>
// <status>", into the id the index records and the status. A line of any other shape refuses
// the change rather than being read as something it is not.
func rawEntry(line string, path string) (id string, status string, err error) {
	parts := strings.Fields(strings.TrimPrefix(line, ":"))
	if !strings.HasPrefix(line, ":") || len(parts) != 5 {
		err = fmt.Errorf("%w: %s is listed as %q", ErrUnjudgeableState, path, line)
		return id, status, err
	}
	id, status = parts[3], parts[4]
	return id, status, err
}

// ErrOperationInProgress is returned, wrapped, when the repository is in the middle of a merge,
// rebase, cherry-pick, revert, or bisect. A commit built from plumbing records one parent and
// clears no state, so a resolved merge would land as an ordinary commit with its second parent
// lost and MERGE_HEAD left behind. Those operations are human work; the gate refuses to
// commit in the middle of one.
var ErrOperationInProgress = errors.New("a git operation is in progress")

// sequencerStates are the files and directories git leaves in place while an operation that
// records history is unfinished.
//
//nolint:gochecknoglobals // a fixed list of git's own state files
var sequencerStates = []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG", "rebase-merge", "rebase-apply"}

// noOperationInProgress refuses a repository that holds any sequencer state.
func noOperationInProgress(ctx context.Context, root string) (err error) {
	for _, name := range sequencerStates {
		var out []byte
		out, err = git(ctx, root, "rev-parse", "--git-path", name)
		if err != nil {
			err = fmt.Errorf("failed to locate %s: %w", name, err)
			return err
		}
		path := strings.TrimSpace(string(out))
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		var exists bool
		exists, err = fileExists(path)
		if err != nil {
			return err
		}
		if exists {
			err = fmt.Errorf("%w: %s exists; finish or abort it first, by hand", ErrOperationInProgress, name)
			return err
		}
	}
	return err
}

// noIntentToAdd refuses an index holding intent-to-add entries. Such an entry names a path the
// author means to add without its content: the staged diff does not list it, so no rule sees
// it, and write-tree leaves it out of the tree, so it would not land either. It is neither
// in the change nor out of it, and the gate names that rather than guessing. Against the
// index, the work tree shows an intent-to-add entry as an addition, which nothing else can be.
func noIntentToAdd(ctx context.Context, root string) (err error) {
	var out []byte
	out, err = git(ctx, root, "diff", "--name-only", "--no-renames", "--diff-filter=A", "-z")
	if err != nil {
		err = fmt.Errorf("failed to look for intent-to-add entries: %w", err)
		return err
	}
	paths := splitNul(out)
	if len(paths) > 0 {
		err = fmt.Errorf("%w: %s is intent-to-add; stage its content, or remove it from the index", ErrUnjudgeableState, strings.Join(paths, ", "))
		return err
	}
	return err
}

// WorkTreeDrift lists the paths where the work tree disagrees with the index: tracked files
// with unstaged modifications, and untracked files that are not ignored. The oracle runs in the
// work tree, and the commit lands the index, so any such path means the oracle would judge code
// that is not what lands. Materialising the index into a temporary work tree would remove the
// dependency instead of refusing it; it would also hide every ignored build input a repository
// relies on, so the refusal is the honest form for now.
func WorkTreeDrift(ctx context.Context, root string) (paths []string, err error) {
	var out []byte
	out, err = git(ctx, root, "diff", "--name-only", "-z")
	if err != nil {
		err = fmt.Errorf("failed to compare the work tree with the index: %w", err)
		return paths, err
	}
	paths = append(paths, splitNul(out)...)
	out, err = git(ctx, root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		err = fmt.Errorf("failed to list untracked files: %w", err)
		return paths, err
	}
	paths = append(paths, splitNul(out)...)
	return paths, err
}

func splitNul(out []byte) (parts []string) {
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) == 0 {
			continue
		}
		parts = append(parts, string(p))
	}
	return parts
}
