// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

// Package verify checks an artifact before it is trusted to run: its checksum, its detached
// signature against a truststore, and its attestation. Each leg is switchable by policy. The
// shape follows dbt, which verifies the tools it fetches the same way.
package verify

import (
	"errors"
	"fmt"
	"os"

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
}

// Config is the system configuration file, of which verification is one section.
type Config struct {
	Verify Policy `yaml:"verify"`
}

// DefaultTruststore is where the trusted keys live on a machine the proctor is installed on.
const DefaultTruststore = "/etc/aspis/truststore.asc"

// ErrInvalidPolicy is returned, wrapped, when a mode is not in the vocabulary.
var ErrInvalidPolicy = errors.New("invalid verification policy")

// DefaultPolicy verifies whatever sidecars are present and requires none.
func DefaultPolicy() (p Policy) {
	p = Policy{Truststore: DefaultTruststore, Checksum: ModeOptional, Signature: ModeOptional, Attestation: ModeOptional}
	return p
}

// LoadPolicy reads the verification policy from the system configuration at path. A missing
// file yields the default policy; a malformed one is an error.
func LoadPolicy(path string) (p Policy, err error) {
	p = DefaultPolicy()
	var data []byte
	data, err = os.ReadFile(path) //nolint:gosec // the configuration path is operator-supplied by design
	if errors.Is(err, os.ErrNotExist) {
		err = nil
		return p, err
	}
	if err != nil {
		err = fmt.Errorf("failed to read %s: %w", path, err)
		return p, err
	}
	var cfg Config
	err = yaml.Unmarshal(data, &cfg)
	if err != nil {
		err = fmt.Errorf("failed to decode %s: %w", path, err)
		return p, err
	}
	p = p.merge(cfg.Verify)
	err = p.Validate()
	if err != nil {
		err = fmt.Errorf("%s: %w", path, err)
		return p, err
	}
	return p, err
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
