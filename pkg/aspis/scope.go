// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package aspis

import (
	"github.com/nikogura/aspis/pkg/repo"
)

// Applies reports whether a rule is in force for a change: its required files exist, its
// optional gate is enabled, and the change's ecosystems are neither excluded nor absent from a
// required set.
func (r Rule) Applies(c repo.Change) (applies bool) {
	for _, required := range r.Scope.Requires {
		if !c.HasFile(required) {
			return applies
		}
	}
	if r.Scope.EnabledBy != "" && !c.Enabled[r.Scope.EnabledBy] {
		return applies
	}
	for _, excluded := range r.Scope.ExcludeEcosystems {
		if c.Ecosystems[excluded] {
			return applies
		}
	}
	if len(r.Scope.Ecosystems) > 0 {
		found := false
		for _, wanted := range r.Scope.Ecosystems {
			if c.Ecosystems[wanted] {
				found = true
			}
		}
		if !found {
			return applies
		}
	}
	applies = true
	return applies
}

// Files returns the changed files a rule's path scope selects. A rule with no path scope
// selects every changed file.
func (r Rule) Files(c repo.Change) (files []string) {
	for _, f := range c.Files {
		if r.Scope.Selects(f) {
			files = append(files, f)
		}
	}
	return files
}

// Selects reports whether a path is inside the scope: matched by at least one include glob
// (or any path when there are none) and by no exclude glob.
func (s Scope) Selects(path string) (selected bool) {
	for _, ex := range s.Exclude {
		if repo.PathMatches(ex, path) {
			return selected
		}
	}
	if len(s.Paths) == 0 {
		selected = true
		return selected
	}
	for _, in := range s.Paths {
		if repo.PathMatches(in, path) {
			selected = true
			return selected
		}
	}
	return selected
}

// Paths returns every changed path a rule's scope selects, including paths the change deletes.
// Rules that judge a path rather than its content use it, so a deletion is seen.
func (r Rule) Paths(c repo.Change) (paths []string) {
	for _, f := range c.Paths() {
		if r.Scope.Selects(f) {
			paths = append(paths, f)
		}
	}
	return paths
}
