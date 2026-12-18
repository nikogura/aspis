// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

// Package verify checks an artifact before it is trusted to run: its checksum, its detached
// signature against a truststore, and its attestation. Each leg is switchable by policy. The
// shape follows dbt, which verifies the tools it fetches the same way.
package verify

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Mode is the policy for one verification leg.
type Mode string

const (
	// ModeOff never looks for the sidecar.
	ModeOff Mode = "off"
	// ModeOptional verifies the sidecar when present and refuses when it is present and broken.
	// Absence passes. This is the default.
	ModeOptional Mode = "optional"
	// ModeRequired refuses when the sidecar is absent.
	ModeRequired Mode = "required"
)

// Policy says which legs run and where the trusted keys live.
type Policy struct {
	// Truststore is an armored file of PGP public key blocks. Only identities in it may sign.
	Truststore  string `yaml:"truststore"`
	Checksum    Mode   `yaml:"checksum"`
	Signature   Mode   `yaml:"signature"`
	Attestation Mode   `yaml:"attestation"`
	// SourceRepository names, per kind of artifact, the repository an attestation's provenance
	// must record as the source of the build, as GitHub writes it:
	// https://github.com/<owner>/<repo>. The binary and a house rule set are built in different
	// repositories by nature, so one setting cannot serve both. An empty entry leaves that kind's
	// source unchecked.
	SourceRepository SourceRepositories `yaml:"source_repository"`
}

// SourceRepositories is the expected build source per kind of artifact.
type SourceRepositories struct {
	Binary string `yaml:"binary"`
	Rules  string `yaml:"rules"`
}

// For returns the expected source for a kind, or an empty string when none is set.
func (s SourceRepositories) For(kind Kind) (source string) {
	switch kind {
	case KindBinary:
		source = s.Binary
	case KindRules:
		source = s.Rules
	}
	return source
}

// Config is the system configuration file, of which verification is one section.
type Config struct {
	Verify Policy       `yaml:"verify"`
	Commit CommitPolicy `yaml:"commit"`
	Tools  Tools        `yaml:"tools"`
}

// Tools are the programs the gate runs, by absolute path. A name looked up on PATH is a name
// the author of a change can shadow; these are held to the same ownership test as the rules.
type Tools struct {
	Git string `yaml:"git"`
	GPG string `yaml:"gpg"`
	// GH reads CI status for the ci-status check. Optional on the host; a missing binary makes
	// CI unreadable, which that check reports.
	GH string `yaml:"gh"`
	// GNUPGHome is the keyring directory signatures are made from, by absolute path. Empty
	// means .gnupg under the invoking user's home directory as the password database records
	// it; the GNUPGHOME and HOME variables of the invoking environment are never consulted.
	GNUPGHome string `yaml:"gnupg_home"`
}

// DefaultTools are where the programs live on the systems this tool is installed on.
func DefaultTools() (t Tools) {
	t = Tools{Git: "/usr/bin/git", GPG: "/usr/bin/gpg", GH: "/usr/bin/gh"}
	return t
}

// CommitPolicy governs how commits are recorded.
type CommitPolicy struct {
	// RequireSigning forces commit.gpgsign on for every commit the proctor records. The
	// repository's own git configuration is writable by the author of a change, so a signing
	// requirement that matters lives here, in the root-owned system configuration.
	RequireSigning bool `yaml:"require_signing"`
	// Identity, when set, is the author, committer, and sign-off of every commit the proctor
	// records, regardless of what any git configuration says. Unset, the identity comes from
	// git's system configuration; neither the global file nor the repository's own is read.
	Identity Identity `yaml:"identity"`
	// SigningKey is the key every signature is made with. A signature is refused without it.
	SigningKey string `yaml:"signing_key"`
}

// Identity is a name and address a commit is recorded under. Both fields are set, or neither.
type Identity struct {
	Name  string `yaml:"name"`
	Email string `yaml:"email"`
}

// validate refuses an identity with only one half.
func (id Identity) validate() (err error) {
	if (id.Name == "") != (id.Email == "") {
		err = fmt.Errorf("%w: commit.identity sets both name and email, or neither", ErrInvalidPolicy)
		return err
	}
	return err
}

// DefaultTruststore is where the trusted keys live on a machine the proctor is installed on.
const DefaultTruststore = "/etc/aspis/truststore.asc"

// ErrInvalidPolicy is returned, wrapped, when a mode is not in the vocabulary.
var ErrInvalidPolicy = errors.New("invalid verification policy")

// ErrMultipleDocuments is returned, wrapped, when the system configuration holds more than one
// YAML document. Only the first would be read, so the rest would be ignored without a word.
var ErrMultipleDocuments = errors.New("holds more than one YAML document; the system configuration is one document")

// DefaultPolicy verifies whatever sidecars are present and requires none.
func DefaultPolicy() (p Policy) {
	p = Policy{Truststore: DefaultTruststore, Checksum: ModeOptional, Signature: ModeOptional, Attestation: ModeOptional}
	return p
}

// LoadPolicy reads the verification policy from the system configuration at path. A missing
// file yields the default policy; a malformed one is an error.
func LoadPolicy(path string) (p Policy, err error) {
	var cfg Config
	cfg, err = LoadConfig(path)
	p = cfg.Verify
	return p, err
}

// LoadConfig reads the system configuration at path. A missing file yields the defaults; a
// malformed one is an error.
func LoadConfig(path string) (cfg Config, err error) {
	cfg.Verify = DefaultPolicy()
	cfg.Tools = DefaultTools()
	var data []byte
	data, err = os.ReadFile(path) //nolint:gosec // the configuration path is operator-supplied by design
	if errors.Is(err, os.ErrNotExist) {
		err = nil
		return cfg, err
	}
	if err != nil {
		err = fmt.Errorf("failed to read %s: %w", path, err)
		return cfg, err
	}
	var read Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err = dec.Decode(&read)
	if errors.Is(err, io.EOF) {
		// A file with no document, empty or comments only, means the defaults.
		err = nil
		return cfg, err
	}
	if err != nil {
		err = fmt.Errorf("failed to decode %s: %w", path, err)
		return cfg, err
	}
	// A second document would be dropped along with every setting in it, require_signing
	// among them, so it is refused.
	var extra yaml.Node
	err = dec.Decode(&extra)
	if !errors.Is(err, io.EOF) {
		err = fmt.Errorf("failed to decode %s: %w", path, errors.Join(ErrMultipleDocuments, err))
		return cfg, err
	}
	cfg.Verify = cfg.Verify.merge(read.Verify)
	cfg.Commit = read.Commit
	err = cfg.Commit.Identity.validate()
	if err != nil {
		err = fmt.Errorf("%s: %w", path, err)
		return cfg, err
	}
	if read.Tools.Git != "" {
		cfg.Tools.Git = read.Tools.Git
	}
	if read.Tools.GPG != "" {
		cfg.Tools.GPG = read.Tools.GPG
	}
	if read.Tools.GH != "" {
		cfg.Tools.GH = read.Tools.GH
	}
	cfg.Tools.GNUPGHome = read.Tools.GNUPGHome
	if !filepath.IsAbs(cfg.Tools.Git) || !filepath.IsAbs(cfg.Tools.GPG) || !filepath.IsAbs(cfg.Tools.GH) {
		err = fmt.Errorf("%w: tools.git, tools.gpg, and tools.gh are absolute paths", ErrInvalidPolicy)
		return cfg, err
	}
	if cfg.Tools.GNUPGHome != "" && !filepath.IsAbs(cfg.Tools.GNUPGHome) {
		err = fmt.Errorf("%w: tools.gnupg_home is an absolute path", ErrInvalidPolicy)
		return cfg, err
	}
	err = cfg.Verify.Validate()
	if err != nil {
		err = fmt.Errorf("%s: %w", path, err)
		return cfg, err
	}
	return cfg, err
}

// merge overlays the fields set in other onto p.
func (p Policy) merge(other Policy) (merged Policy) {
	merged = p
	if other.Truststore != "" {
		merged.Truststore = other.Truststore
	}
	if other.Checksum != "" {
		merged.Checksum = other.Checksum
	}
	if other.Signature != "" {
		merged.Signature = other.Signature
	}
	if other.Attestation != "" {
		merged.Attestation = other.Attestation
	}
	if other.SourceRepository.Binary != "" {
		merged.SourceRepository.Binary = other.SourceRepository.Binary
	}
	if other.SourceRepository.Rules != "" {
		merged.SourceRepository.Rules = other.SourceRepository.Rules
	}
	return merged
}

// Validate refuses any mode outside the vocabulary. A typo never relaxes a policy.
func (p Policy) Validate() (err error) {
	for name, mode := range map[string]Mode{"checksum": p.Checksum, "signature": p.Signature, "attestation": p.Attestation} {
		switch mode {
		case ModeOff, ModeOptional, ModeRequired:
		default:
			err = fmt.Errorf("%w: %s is %q, want off, optional, or required", ErrInvalidPolicy, name, mode)
			return err
		}
	}
	return err
}
