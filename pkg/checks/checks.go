// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

// Package checks runs the mechanical half of a rule set against a change and emits findings.
// A finding is a location, a rule, and a reproduction. Nothing else is a finding.
package checks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/repo"
)

// Finding is one defect a check can prove.
type Finding struct {
	Rule         string `json:"rule"`
	Title        string `json:"title"`
	Path         string `json:"path,omitempty"`
	Line         int    `json:"line,omitempty"`
	Message      string `json:"message"`
	Reproduction string `json:"reproduction"`
	// Note marks a read that is reported but does not block: a fact the author and the reader
	// need, with the command that produced it, that is not by itself a defect.
	Note bool `json:"note,omitempty"`
}

// String renders a finding in the one shape the gate accepts.
func (f Finding) String() (s string) {
	location := f.Path
	if f.Line > 0 {
		location = fmt.Sprintf("%s:%d", f.Path, f.Line)
	}
	if location == "" {
		location = "commit"
	}
	s = fmt.Sprintf("%s: %s (%s): %s\n  reproduce: %s", location, f.Rule, f.Title, f.Message, f.Reproduction)
	return s
}

// Checker runs one check type.
type Checker interface {
	Run(ctx context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error)
}

// Report is the outcome of running a rule set against a change.
type Report struct {
	Findings []Finding
	Notes    []Finding
	Waived   []Finding
	Skipped  []string
}

// ErrUnknownCheck is returned, wrapped, when a rule names a check type no checker implements.
var ErrUnknownCheck = errors.New("unknown check type")

// Registry maps check types to their implementations.
type Registry map[string]Checker

// DefaultRegistry returns every checker this binary implements.
func DefaultRegistry() (reg Registry) {
	reg = Registry{
		"regex-forbid":                 regexForbid{},
		"path-forbid":                  pathForbid{},
		"file-header":                  fileHeader{},
		"commit-subject":               commitSubject{},
		"commit-trailer-forbidden":     commitTrailerForbidden{},
		"commit-trailer-required":      commitTrailerRequired{},
		"repo-checks":                  repoChecks{},
		"paired-change":                pairedChange{},
		"term-frequency":               termFrequency{},
		"markdown-headings-title-case": markdownHeadings{},
		"tree-requires":                treeRequires{},
		"ci-status":                    ciStatus{},
		"delegated":                    noop{},
		"scope-only":                   noop{},
	}
	return reg
}

// Run evaluates every mechanical rule in force for the change and sorts the findings by
// location. Rules waived by a recorded exception are reported separately; reader rules and
// rules outside scope are listed as skipped.
func (reg Registry) Run(ctx context.Context, set aspis.RuleSet, chg *repo.Change, now time.Time) (rep Report, err error) {
	for _, rule := range set.Rules {
		rule.Scope.Exclude = append(append([]string{}, set.Exclude...), rule.Scope.Exclude...)
		if rule.Kind != aspis.KindMechanical {
			rep.Skipped = append(rep.Skipped, rule.ID+" (reader)")
			continue
		}
		if !rule.Applies(*chg) {
			rep.Skipped = append(rep.Skipped, rule.ID+" (out of scope)")
			continue
		}
		checker, known := reg[rule.Check.Type]
		if !known {
			err = fmt.Errorf("%w: %s in rule %s", ErrUnknownCheck, rule.Check.Type, rule.ID)
			return rep, err
		}
		var found []Finding
		found, err = checker.Run(ctx, rule, chg)
		if err != nil {
			err = fmt.Errorf("rule %s failed to run: %w", rule.ID, err)
			return rep, err
		}
		for _, f := range found {
			f.Rule = rule.ID
			f.Title = rule.Title
			if f.Note {
				rep.Notes = append(rep.Notes, f)
				continue
			}
			exempt, reason := chg.Exempt(rule.ID, f.Path, now)
			if exempt {
				f.Message = f.Message + " [waived: " + reason + "]"
				rep.Waived = append(rep.Waived, f)
				continue
			}
			rep.Findings = append(rep.Findings, f)
		}
	}
	slices.SortStableFunc(rep.Findings, compareFindings)
	return rep, err
}

type noop struct{}

func (noop) Run(_ context.Context, _ aspis.Rule, _ *repo.Change) (findings []Finding, err error) {
	return findings, err
}

// compareFindings orders findings by path, then line.
func compareFindings(a Finding, b Finding) (order int) {
	order = strings.Compare(a.Path, b.Path)
	if order == 0 {
		order = a.Line - b.Line
	}
	return order
}
