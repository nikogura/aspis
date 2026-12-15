// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package checks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/repo"
)

// treeRequires asserts a property of the repository rather than of the diff: at least one file
// in the work tree matches one of the rule's paths, and every one of the rule's patterns
// matches somewhere in those files, taken together. It reports a finding when the files are
// absent or a pattern is unmet. A repository whose oracle only runs by hand is the case it
// exists for.
type treeRequires struct{}

func (treeRequires) Run(_ context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	var matched []string
	for _, glob := range rule.Check.Paths {
		var found []string
		found, err = doublestar.FilepathGlob(filepath.Join(chg.Root, glob))
		if err != nil {
			err = fmt.Errorf("rule %s has an invalid glob %q: %w", rule.ID, glob, err)
			return findings, err
		}
		matched = append(matched, found...)
	}
	if len(matched) == 0 {
		findings = append(findings, Finding{
			Path:         strings.Join(rule.Check.Paths, ", "),
			Message:      "no file in the repository matches",
			Reproduction: "ls " + strings.Join(rule.Check.Paths, " "),
		})
		return findings, err
	}
	var corpus strings.Builder
	for _, path := range matched {
		var data []byte
		data, err = os.ReadFile(path) //nolint:gosec // paths come from globbing the repository root
		if err != nil {
			err = fmt.Errorf("failed to read %s: %w", path, err)
			return findings, err
		}
		corpus.Write(data)
		corpus.WriteString("\n")
	}
	for _, p := range rule.Check.Patterns {
		var re *regexp.Regexp
		re, err = regexp.Compile(p)
		if err != nil {
			err = fmt.Errorf("rule %s has an invalid pattern %q: %w", rule.ID, p, err)
			return findings, err
		}
		if !re.MatchString(corpus.String()) {
			findings = append(findings, Finding{
				Path:         relative(chg.Root, matched[0]),
				Message:      fmt.Sprintf("none of %d matching file(s) contains %q", len(matched), p),
				Reproduction: fmt.Sprintf("grep -lE %q %s", p, strings.Join(rule.Check.Paths, " ")),
			})
		}
	}
	return findings, err
}

func relative(root string, path string) (rel string) {
	var err error
	rel, err = filepath.Rel(root, path)
	if err != nil {
		rel = path
	}
	return rel
}
