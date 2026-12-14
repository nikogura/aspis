// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRulesListShippedSet(t *testing.T) {
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs([]string{"rules", "list", "--rules", filepath.Join("..", "rules", "nikogura.yaml")})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("expected rules list to succeed, got: %v", err)
	}
	got := out.String()
	for _, want := range []string{"ID", "TIER", "INV-001", "invariant", "mechanical"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, got)
		}
	}
}

func TestRulesListMissingFile(t *testing.T) {
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs([]string{"rules", "list", "--rules", filepath.Join(t.TempDir(), "absent.yaml")})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected rules list to fail for a missing rule set")
	}
	if !strings.Contains(err.Error(), "failed to load rules") {
		t.Fatalf("expected a wrapped load error, got: %v", err)
	}
}
