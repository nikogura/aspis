// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package aspis

import (
	"testing"

	"github.com/nikogura/aspis/pkg/repo"
)

func TestRuleApplies(t *testing.T) {
	t.Parallel()

	root := repo.StageFiles(t, map[string]string{"go.mod": "module x\n", "a.go": "package a\n"})
	chg := repo.MustLoad(t, root, "")
	chg.Enabled = map[string]bool{"dco": true}

	tests := []struct {
		name  string
		scope Scope
		want  bool
	}{
		{"no scope", Scope{}, true},
		{"requires present file", Scope{Requires: []string{"go.mod"}}, true},
		{"requires absent file", Scope{Requires: []string{"Makefile"}}, false},
		{"enabled gate on", Scope{EnabledBy: "dco"}, true},
		{"enabled gate off", Scope{EnabledBy: "public"}, false},
		{"ecosystem present", Scope{Ecosystems: []string{"go"}}, true},
		{"ecosystem absent", Scope{Ecosystems: []string{"rust"}}, false},
		{"ecosystem excluded", Scope{ExcludeEcosystems: []string{"go"}}, false},
		{"other ecosystem excluded", Scope{ExcludeEcosystems: []string{"kubebuilder"}}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := Rule{ID: "T", Scope: tc.scope}
			if got := r.Applies(chg); got != tc.want {
				t.Fatalf("Applies = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestScopeSelectsAndFiles(t *testing.T) {
	t.Parallel()

	s := Scope{Paths: []string{"**/*.go"}, Exclude: []string{"**/*_test.go"}}
	if !s.Selects("pkg/a.go") {
		t.Error("expected pkg/a.go to be selected")
	}
	if s.Selects("pkg/a_test.go") {
		t.Error("expected pkg/a_test.go to be excluded")
	}
	if s.Selects("README.md") {
		t.Error("expected README.md to be outside the include globs")
	}
	if !(Scope{}).Selects("anything") {
		t.Error("expected an empty scope to select everything")
	}

	chg := repo.Change{Files: []string{"pkg/a.go", "pkg/a_test.go", "README.md"}}
	got := Rule{Scope: s}.Files(chg)
	if len(got) != 1 || got[0] != "pkg/a.go" {
		t.Fatalf("expected only pkg/a.go, got %v", got)
	}
}
