// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package checks

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/repo"
)

// commitSubject reports a commit message whose first line does not match the required form.
type commitSubject struct{}

func (commitSubject) Run(_ context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	if chg.Message == "" {
		return findings, err
	}
	var re *regexp.Regexp
	re, err = regexp.Compile(rule.Check.Pattern)
	if err != nil {
		err = fmt.Errorf("rule %s has an invalid subject pattern: %w", rule.ID, err)
		return findings, err
	}
	subject := firstLine(chg.Message)
	if !re.MatchString(subject) {
		findings = append(findings, Finding{
			Line:         1,
			Message:      fmt.Sprintf("subject %q does not match %q", subject, rule.Check.Pattern),
			Reproduction: fmt.Sprintf("head -1 <message> | grep -E %q", rule.Check.Pattern),
		})
	}
	return findings, err
}

// commitTrailerForbidden reports any message line matching a forbidden trailer pattern.
type commitTrailerForbidden struct{}

func (commitTrailerForbidden) Run(_ context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	if chg.Message == "" {
		return findings, err
	}
	for _, p := range rule.Check.Patterns {
		var re *regexp.Regexp
		re, err = regexp.Compile(p)
		if err != nil {
			err = fmt.Errorf("rule %s has an invalid trailer pattern %q: %w", rule.ID, p, err)
			return findings, err
		}
		for i, line := range strings.Split(chg.Message, "\n") {
			if re.MatchString(line) {
				findings = append(findings, Finding{
					Line:         i + 1,
					Message:      fmt.Sprintf("message carries forbidden trailer %q", strings.TrimSpace(line)),
					Reproduction: fmt.Sprintf("grep -nE %q <message>", p),
				})
			}
		}
	}
	return findings, err
}

// commitTrailerRequired reports a message with no line matching the required trailer.
type commitTrailerRequired struct{}

func (commitTrailerRequired) Run(_ context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	if chg.Message == "" {
		return findings, err
	}
	var re *regexp.Regexp
	re, err = regexp.Compile(rule.Check.Pattern)
	if err != nil {
		err = fmt.Errorf("rule %s has an invalid trailer pattern: %w", rule.ID, err)
		return findings, err
	}
	for _, line := range strings.Split(chg.Message, "\n") {
		if re.MatchString(line) {
			return findings, err
		}
	}
	findings = append(findings, Finding{
		Message:      fmt.Sprintf("message has no line matching %q", rule.Check.Pattern),
		Reproduction: fmt.Sprintf("grep -E %q <message>", rule.Check.Pattern),
	})
	return findings, err
}

func firstLine(s string) (line string) {
	line, _, _ = strings.Cut(s, "\n")
	line = strings.TrimSpace(line)
	return line
}
