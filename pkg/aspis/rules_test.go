// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package aspis

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nikogura/aspis/pkg/repo"
)

func TestLoadRulesShippedSet(t *testing.T) {
	t.Parallel()

	set, err := LoadRules(filepath.Join("..", "..", "rules", "nikogura.yaml"))
	if err != nil {
		t.Fatalf("expected the shipped rule set to load, got: %v", err)
	}
	if set.Version != 1 {
		t.Fatalf("expected version 1, got %d", set.Version)
	}
	if len(set.Rules) < 10 {
		t.Fatalf("expected at least 10 rules in the shipped set, got %d", len(set.Rules))
	}

	tiers := map[Tier]int{TierInvariant: 0, TierConvention: 0, TierTaste: 0}
	for _, r := range set.Rules {
		tiers[r.Tier]++
	}
	for _, tier := range []Tier{TierInvariant, TierConvention, TierTaste} {
		if tiers[tier] == 0 {
			t.Errorf("expected the shipped set to carry at least one %s rule", tier)
		}
	}
}

func TestLoadRulesMissingFile(t *testing.T) {
	t.Parallel()

	_, err := LoadRules(filepath.Join(t.TempDir(), "absent.yaml"))
	if err == nil {
		t.Fatal("expected an error for a missing rule set")
	}
}

func TestParseRulesValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		yaml    string
		wantErr bool
	}{
		{
			name: "valid mechanical and reader rules",
			yaml: `version: 1
rules:
  - id: A-1
    title: Alpha
    tier: invariant
    kind: mechanical
    rationale: because
    check: { type: regex-forbid, patterns: ['x'] }
  - id: B-1
    title: Beta
    tier: taste
    kind: reader
    rationale: because
    guidance: look closely
`,
		},
		{
			name:    "unsupported version",
			yaml:    "version: 2\nrules:\n  - id: A-1\n    title: t\n    tier: taste\n    kind: reader\n    rationale: r\n    guidance: g\n",
			wantErr: true,
		},
		{
			name:    "no rules",
			yaml:    "version: 1\nrules: []\n",
			wantErr: true,
		},
		{
			name:    "duplicate id",
			yaml:    "version: 1\nrules:\n  - {id: A, title: t, tier: taste, kind: reader, rationale: r, guidance: g}\n  - {id: A, title: t, tier: taste, kind: reader, rationale: r, guidance: g}\n",
			wantErr: true,
		},
		{
			name:    "unknown tier",
			yaml:    "version: 1\nrules:\n  - {id: A, title: t, tier: whim, kind: reader, rationale: r, guidance: g}\n",
			wantErr: true,
		},
		{
			name:    "unknown kind",
			yaml:    "version: 1\nrules:\n  - {id: A, title: t, tier: taste, kind: vibes, rationale: r, guidance: g}\n",
			wantErr: true,
		},
		{
			name:    "mechanical rule without check",
			yaml:    "version: 1\nrules:\n  - {id: A, title: t, tier: taste, kind: mechanical, rationale: r}\n",
			wantErr: true,
		},
		{
			name:    "reader rule without guidance",
			yaml:    "version: 1\nrules:\n  - {id: A, title: t, tier: taste, kind: reader, rationale: r}\n",
			wantErr: true,
		},
		{
			name:    "rule without rationale",
			yaml:    "version: 1\nrules:\n  - {id: A, title: t, tier: taste, kind: reader, guidance: g}\n",
			wantErr: true,
		},
		{
			name:    "malformed yaml",
			yaml:    "version: [1\n",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseRules([]byte(tc.yaml))
			if tc.wantErr && err == nil {
				t.Fatal("expected an error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected no error, got: %v", err)
			}
			if tc.wantErr && err != nil && tc.name != "malformed yaml" && !errors.Is(err, ErrInvalidRuleSet) {
				t.Fatalf("expected ErrInvalidRuleSet, got: %v", err)
			}
		})
	}
}

func TestBaseSetIsInvariantsOnly(t *testing.T) {
	t.Parallel()

	set, err := LoadRules(filepath.Join("..", "..", "rules", "base.yaml"))
	if err != nil {
		t.Fatalf("expected the base set to load, got: %v", err)
	}
	ids := map[string]bool{}
	for _, r := range set.Rules {
		ids[r.ID] = true
		if r.Tier != TierInvariant {
			t.Errorf("rule %s is %s; the base set carries only invariants", r.ID, r.Tier)
		}
	}
	for _, want := range []string{"INV-001", "INV-006", "INV-009"} {
		if !ids[want] {
			t.Errorf("expected the base set to carry %s", want)
		}
	}
}

func TestParseRulesInResolvesRuleFilesInsideTheRulesDirectory(t *testing.T) {
	t.Parallel()

	const head = "version: 1\nrules:\n  - id: X\n    title: x\n    tier: invariant\n    kind: mechanical\n    rationale: r\n    check:\n      type: regex-forbid\n      patterns_from: "
	set, err := ParseRulesIn([]byte(head+"terms.txt\n"), "/etc/aspis")
	if err != nil || set.Rules[0].Check.PatternsFrom != "/etc/aspis/terms.txt" {
		t.Fatalf("expected the file resolved inside the rules directory, got %q %v", set.Rules[0].Check.PatternsFrom, err)
	}
	for _, bad := range []string{"/tmp/terms.txt", "../terms.txt", "${ASPIS_CONTEXT}/terms.txt"} {
		_, err = ParseRulesIn([]byte(head+"\""+bad+"\"\n"), "/etc/aspis")
		if !errors.Is(err, ErrInvalidRuleSet) {
			t.Errorf("expected %q to be refused, got %v", bad, err)
		}
	}
	_, err = ParseRules([]byte(head + "terms.txt\n"))
	if !errors.Is(err, ErrInvalidRuleSet) {
		t.Errorf("expected a rule file without a rules directory to be refused, got %v", err)
	}
}

func TestRuleFileNamesArePlain(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{"terms.txt", "terms..txt", "forbidden-terms.v2.txt"} {
		err := checkRuleFileName("X", ok)
		if err != nil {
			t.Errorf("expected %q to be accepted, got %v", ok, err)
		}
	}
	for _, bad := range []string{"sub/terms.txt", "..", ".", "../terms.txt", "/etc/terms.txt", "$HOME/terms.txt"} {
		err := checkRuleFileName("X", bad)
		if err == nil {
			t.Errorf("expected %q to be refused", bad)
		}
	}
}

func TestRuleSetRefusesUnknownFields(t *testing.T) {
	t.Parallel()

	_, err := ParseRules([]byte("version: 1\nrules:\n  - id: X\n    title: x\n    tier: invariant\n    kind: mechanical\n    rationale: r\n    check:\n      type: regex-forbid\n      patterns_form: [\"x\"]\n"))
	if err == nil || !strings.Contains(err.Error(), "patterns_form") {
		t.Fatalf("expected the misspelled key to be refused by name, got %v", err)
	}
}

// TestRuleSetIsOneDocument: a second document would be dropped with every rule in it, so the
// rule set is refused rather than loaded in part.
func TestRuleSetIsOneDocument(t *testing.T) {
	t.Parallel()

	one := "version: 1\nrules:\n  - id: X\n    title: x\n    tier: invariant\n    kind: mechanical\n    rationale: r\n    check:\n      type: regex-forbid\n      patterns: [\"x\"]\n"
	_, err := ParseRules([]byte(one + "---\n" + one))
	if !errors.Is(err, repo.ErrMultipleDocuments) {
		t.Fatalf("expected a second document to be refused, got %v", err)
	}
	_, err = ParseRules([]byte(one))
	if err != nil {
		t.Fatalf("expected one document to load, got %v", err)
	}
}
