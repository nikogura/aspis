// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"github.com/bmatcuk/doublestar/v4"
)

// pathMatches reports whether path matches a doublestar glob. A malformed glob matches nothing.
func pathMatches(glob string, path string) (matched bool) {
	var err error
	matched, err = doublestar.Match(glob, path)
	if err != nil {
		matched = false
	}
	return matched
}

// PathMatches reports whether path matches a doublestar glob.
func PathMatches(glob string, path string) (matched bool) {
	matched = pathMatches(glob, path)
	return matched
}
