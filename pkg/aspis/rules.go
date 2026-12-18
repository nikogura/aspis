// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

// Package aspis is the model behind the aspis command: rule sets, their scopes, and the
// checks and guidance they carry. It consumes data and emits data; the command is one view.
package aspis

import (
	"bytes"
	"github.com/nikogura/aspis/pkg/repo"

	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Tier places a rule on the ladder from universal to local.
type Tier string

// Kind says whether a rule is checked by the binary or by a reader.
type Kind string

const (
	// TierInvariant holds in any language or ecosystem.
	TierInvariant Tier = "invariant"
	// TierConvention is scoped to an ecosystem.
	TierConvention Tier = "convention"
	// TierTaste belongs to the owning organisation and is replaceable.
	TierTaste Tier = "taste"

	// KindMechanical rules carry a check the binary runs.
	KindMechanical Kind = "mechanical"
	// KindReader rules carry guidance a second reader applies.
	KindReader Kind = "reader"
)

// Scope limits where a rule applies.
type Scope struct {
	Paths             []string `yaml:"paths"`
	Exclude           []string `yaml:"exclude"`
	Ecosystems        []string `yaml:"ecosystems"`
	ExcludeEcosystems []string `yaml:"exclude_ecosystems"`
	Requires          []string `yaml:"requires"`
	Commit            bool     `yaml:"commit"`
	EnabledBy         string   `yaml:"enabled_by"`
}

// Check is the mechanical half of a rule. The fields present depend on Type.
type Check struct {
	Type string `yaml:"type"`
	// Default is the oracle a repo-checks rule runs when the repository configures none.
	Default      []repo.Command `yaml:"default"`
	Patterns     []string       `yaml:"patterns"`
	PatternsFrom string         `yaml:"patterns_from"`
	Pattern      string         `yaml:"pattern"`
	Paths        []string       `yaml:"paths"`
	To           string         `yaml:"to"`
	AllowMarker  string         `yaml:"allow_marker"`
	Requires     []string       `yaml:"requires_change_matching"`
	Terms        []TermLimit    `yaml:"terms"`
}

// TermLimit caps how often a term may appear in one document.
type TermLimit struct {
	Term string `yaml:"term"`
	Max  int    `yaml:"max"`
}

// Rule is one entry in a rule set.
type Rule struct {
	ID        string `yaml:"id"`
	Title     string `yaml:"title"`
	Tier      Tier   `yaml:"tier"`
	Kind      Kind   `yaml:"kind"`
	Scope     Scope  `yaml:"scope"`
	Rationale string `yaml:"rationale"`
	Source    string `yaml:"source"`
	Check     *Check `yaml:"check"`
	Guidance  string `yaml:"guidance"`
}

// RuleSet is a versioned collection of rules.
type RuleSet struct {
	Version int `yaml:"version"`
	// Exclude lists path globs no rule in the set ever selects, such as vendored code: it is
	// judged where it came from, not here.
	Exclude []string `yaml:"exclude"`
	Rules   []Rule   `yaml:"rules"`
}

// ErrInvalidRuleSet is returned, wrapped, for any structural defect in a rule set.
var ErrInvalidRuleSet = errors.New("invalid rule set")

// LoadRules reads and validates a rule set from path.
func LoadRules(path string) (set RuleSet, err error) {
	var data []byte
	data, err = os.ReadFile(path) //nolint:gosec // the rules path is operator-supplied by design
	if err != nil {
		err = fmt.Errorf("failed to read rule set %s: %w", path, err)
		return set, err
	}
	set, err = ParseRulesIn(data, filepath.Dir(path))
	if err != nil {
		err = fmt.Errorf("failed to parse rule set %s: %w", path, err)
		return set, err
	}
	return set, err
}

// ParseRules decodes and validates a rule set from YAML.
func ParseRules(data []byte) (set RuleSet, err error) {
	set, err = ParseRulesIn(data, "")
	return set, err
}

// ParseRulesIn decodes and validates a rule set whose file lives in dir. Any file a rule
// refers to, such as a patterns list, is resolved inside dir and nowhere else: never absolute,
// never through a parent, never through the environment. The rule set is trusted by where it
// is installed, and what it reads must be trusted the same way.
func ParseRulesIn(data []byte, dir string) (set RuleSet, err error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err = dec.Decode(&set)
	if err != nil {
		err = fmt.Errorf("failed to decode rule set: %w", err)
		return set, err
	}
	// A second document would be dropped along with every rule in it, so it is refused.
	var extra yaml.Node
	err = dec.Decode(&extra)
	if !errors.Is(err, io.EOF) {
		err = fmt.Errorf("failed to decode rule set: %w", errors.Join(repo.ErrMultipleDocuments, err))
		return set, err
	}
	err = set.Validate()
	if err != nil {
		return set, err
	}
	for i := range set.Rules {
		r := &set.Rules[i]
		if r.Check == nil || r.Check.PatternsFrom == "" {
			continue
		}
		err = checkRuleFileName(r.ID, r.Check.PatternsFrom)
		if err != nil {
			return set, err
		}
		if dir == "" {
			err = fmt.Errorf("%w: rule %s reads %s but the rule set was not loaded from a directory", ErrInvalidRuleSet, r.ID, r.Check.PatternsFrom)
			return set, err
		}
		r.Check.PatternsFrom = filepath.Join(dir, r.Check.PatternsFrom)
	}
	return set, err
}

// checkRuleFileName admits only a plain relative name inside the rules directory.
func checkRuleFileName(id string, name string) (err error) {
	switch {
	case filepath.IsAbs(name):
		err = fmt.Errorf("%w: rule %s refers to an absolute path %q; rule files live beside the rule set", ErrInvalidRuleSet, id, name)
	case name != filepath.Base(name) || name == "." || name == "..":
		err = fmt.Errorf("%w: rule %s refers to %q; a rule file is a plain name inside the rules directory", ErrInvalidRuleSet, id, name)
	case strings.ContainsAny(name, "$\\"):
		err = fmt.Errorf("%w: rule %s refers to %q; the environment never chooses a rule file", ErrInvalidRuleSet, id, name)
	}
	return err
}

// Validate checks the structural invariants of a rule set: a supported version, unique
// identifiers, known tiers and kinds, and that each rule carries the half its kind requires.
func (s RuleSet) Validate() (err error) {
	if s.Version != 1 {
		err = fmt.Errorf("%w: unsupported version %d", ErrInvalidRuleSet, s.Version)
		return err
	}
	if len(s.Rules) == 0 {
		err = fmt.Errorf("%w: no rules", ErrInvalidRuleSet)
		return err
	}
	seen := make(map[string]struct{}, len(s.Rules))
	for i, r := range s.Rules {
		err = r.validate(i)
		if err != nil {
			return err
		}
		_, dup := seen[r.ID]
		if dup {
			err = fmt.Errorf("%w: duplicate rule id %s", ErrInvalidRuleSet, r.ID)
			return err
		}
		seen[r.ID] = struct{}{}
	}
	return err
}

func (r Rule) validate(index int) (err error) {
	if r.ID == "" {
		err = fmt.Errorf("%w: rule %d has no id", ErrInvalidRuleSet, index)
		return err
	}
	if r.Title == "" {
		err = fmt.Errorf("%w: rule %s has no title", ErrInvalidRuleSet, r.ID)
		return err
	}
	switch r.Tier {
	case TierInvariant, TierConvention, TierTaste:
	default:
		err = fmt.Errorf("%w: rule %s has unknown tier %q", ErrInvalidRuleSet, r.ID, r.Tier)
		return err
	}
	switch r.Kind {
	case KindMechanical:
		if r.Check == nil || r.Check.Type == "" {
			err = fmt.Errorf("%w: mechanical rule %s has no check type", ErrInvalidRuleSet, r.ID)
			return err
		}
	case KindReader:
		if r.Guidance == "" {
			err = fmt.Errorf("%w: reader rule %s has no guidance", ErrInvalidRuleSet, r.ID)
			return err
		}
	default:
		err = fmt.Errorf("%w: rule %s has unknown kind %q", ErrInvalidRuleSet, r.ID, r.Kind)
		return err
	}
	if r.Rationale == "" {
		err = fmt.Errorf("%w: rule %s has no rationale", ErrInvalidRuleSet, r.ID)
		return err
	}
	return err
}
