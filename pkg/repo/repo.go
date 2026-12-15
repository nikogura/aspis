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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	contents   map[string][]byte
}

// ErrNotRepository is returned, wrapped, when root is not inside a git work tree.
var ErrNotRepository = errors.New("not a git repository")

// Load reads the staged change at root. messagePath, when not empty, names a file holding the
// commit message to be judged.
func Load(ctx context.Context, root string, messagePath string) (c Change, err error) {
	c.Root, err = topLevel(ctx, root)
	if err != nil {
		return c, err
	}
	c.Files, err = stagedFiles(ctx, c.Root)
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
		c.Message = string(msg)
	}
	var cfg Config
	cfg, err = loadConfig(c.Root)
	if err != nil {
		return c, err
	}
	c.Checks = cfg.Checks
	c.Enabled = make(map[string]bool, len(cfg.Enabled))
	for _, e := range cfg.Enabled {
		c.Enabled[e] = true
	}
	c.Ecosystems = detectEcosystems(c.Root)
	for _, e := range cfg.Ecosystems {
		c.Ecosystems[e] = true
	}
	c.Exceptions, err = loadExceptions(c.Root)
	if err != nil {
		return c, err
	}
	return c, err
}

// Read returns the staged content of path, as it will be committed.
func (c *Change) Read(ctx context.Context, path string) (data []byte, err error) {
	var cached bool
	data, cached = c.contents[path]
	if cached {
		return data, err
	}
	data, err = git(ctx, c.Root, "show", ":"+path)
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

func stagedFiles(ctx context.Context, root string) (files []string, err error) {
	var out []byte
	out, err = git(ctx, root, "diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z")
	if err != nil {
		err = fmt.Errorf("failed to list staged files: %w", err)
		return files, err
	}
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) == 0 {
			continue
		}
		files = append(files, string(f))
	}
	return files, err
}

func git(ctx context.Context, dir string, args ...string) (out []byte, err error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err = cmd.Output()
	if err != nil {
		err = fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		return out, err
	}
	return out, err
}

func loadConfig(root string) (cfg Config, err error) {
	var data []byte
	data, err = os.ReadFile(filepath.Join(root, ConfigFile)) //nolint:gosec // path is rooted in the repository
	if errors.Is(err, os.ErrNotExist) {
		err = nil
		return cfg, err
	}
	if err != nil {
		err = fmt.Errorf("failed to read %s: %w", ConfigFile, err)
		return cfg, err
	}
	err = yaml.Unmarshal(data, &cfg)
	if err != nil {
		err = fmt.Errorf("failed to decode %s: %w", ConfigFile, err)
		return cfg, err
	}
	return cfg, err
}

func loadExceptions(root string) (list []Exception, err error) {
	var data []byte
	data, err = os.ReadFile(filepath.Join(root, ExceptionsFile)) //nolint:gosec // path is rooted in the repository
	if errors.Is(err, os.ErrNotExist) {
		err = nil
		return list, err
	}
	if err != nil {
		err = fmt.Errorf("failed to read %s: %w", ExceptionsFile, err)
		return list, err
	}
	var file Exceptions
	err = yaml.Unmarshal(data, &file)
	if err != nil {
		err = fmt.Errorf("failed to decode %s: %w", ExceptionsFile, err)
		return list, err
	}
	for i, e := range file.Exceptions {
		if e.Rule == "" || e.Reason == "" {
			err = fmt.Errorf("%s: exception %d needs a rule and a reason", ExceptionsFile, i)
			return list, err
		}
	}
	list = file.Exceptions
	return list, err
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
