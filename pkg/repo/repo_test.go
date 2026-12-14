// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestLoadStagedChange(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{
		"go.mod":                 "module example.com/x\n\ngo 1.27\n",
		"pkg/a.go":               "package a\n",
		".aspis.yaml":            "enabled: [dco]\necosystems: [extra]\n",
		".aspis/exceptions.yaml": "exceptions:\n  - rule: X-1\n    reason: because\n",
	})
	WriteUnstaged(t, root, "PROJECT", "layout: go.kubebuilder.io/v4\n")
	msg := MessageFile(t, "feat: add a\n\nbody\n")

	c := MustLoad(t, root, msg)
	if len(c.Files) != 4 {
		t.Fatalf("expected 4 staged files, got %s", describe(c))
	}
	if !c.Ecosystems["go"] || !c.Ecosystems["kubebuilder"] || !c.Ecosystems["extra"] {
		t.Fatalf("expected go, kubebuilder and extra ecosystems, got %s", describe(c))
	}
	if !c.Enabled["dco"] {
		t.Fatalf("expected dco enabled, got %s", describe(c))
	}
	if !strings.HasPrefix(c.Message, "feat: add a") {
		t.Fatalf("expected the commit message to be loaded, got %q", c.Message)
	}
	if len(c.Exceptions) != 1 {
		t.Fatalf("expected one exception, got %d", len(c.Exceptions))
	}
	if !c.HasFile("PROJECT") || c.HasFile("absent") {
		t.Fatal("HasFile should see work-tree files and nothing else")
	}

	data, err := c.Read(context.Background(), "pkg/a.go")
	if err != nil {
		t.Fatalf("expected to read staged content, got: %v", err)
	}
	if string(data) != "package a\n" {
		t.Fatalf("unexpected staged content %q", data)
	}
	_, err = c.Read(context.Background(), "nope.go")
	if err == nil {
		t.Fatal("expected an error reading an unstaged path")
	}
}

func TestLoadReadsIndexNotWorkTree(t *testing.T) {
	t.Parallel()

	root := StageFiles(t, map[string]string{"f.txt": "staged\n"})
	WriteUnstaged(t, root, "f.txt", "modified after staging\n")
	c := MustLoad(t, root, "")
	data, err := c.Read(context.Background(), "f.txt")
	if err != nil {
		t.Fatalf("expected to read staged content, got: %v", err)
	}
	if string(data) != "staged\n" {
		t.Fatalf("expected the staged content, got %q", data)
	}
}

func TestLoadOutsideRepository(t *testing.T) {
	t.Parallel()

	_, err := Load(context.Background(), t.TempDir(), "")
	if !errors.Is(err, ErrNotRepository) {
		t.Fatalf("expected ErrNotRepository, got: %v", err)
	}
}

func TestLoadRejectsMalformedConfigAndExceptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		files map[string]string
	}{
		{"malformed config", map[string]string{".aspis.yaml": "enabled: [\n"}},
		{"malformed exceptions", map[string]string{".aspis/exceptions.yaml": "exceptions: [\n"}},
		{"exception without reason", map[string]string{".aspis/exceptions.yaml": "exceptions:\n  - rule: X\n"}},
		{"missing message file", map[string]string{"a.txt": "a\n"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := StageFiles(t, tc.files)
			msg := ""
			if tc.name == "missing message file" {
				msg = root + "/absent-message.txt"
			}
			_, err := Load(context.Background(), root, msg)
			if err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestExempt(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	c := Change{Exceptions: []Exception{
		{Rule: "A", Reason: "whole repo"},
		{Rule: "B", Path: "docs/**", Reason: "docs only"},
		{Rule: "C", Reason: "expired", Expires: "2026-01-01"},
		{Rule: "D", Reason: "still valid", Expires: "2027-01-01"},
	}}

	tests := []struct {
		rule, path string
		want       bool
	}{
		{"A", "anything.go", true},
		{"B", "docs/x.md", true},
		{"B", "pkg/x.go", false},
		{"C", "x", false},
		{"D", "x", true},
		{"E", "x", false},
	}
	for _, tc := range tests {
		got, _ := c.Exempt(tc.rule, tc.path, now)
		if got != tc.want {
			t.Errorf("Exempt(%s, %s) = %v, want %v", tc.rule, tc.path, got, tc.want)
		}
	}
}

func TestPathMatches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		glob, path string
		want       bool
	}{
		{"**/*.go", "pkg/a/b.go", true},
		{"**/*.go", "b.go", true},
		{"hack/**", "hack/tools.sh", true},
		{"hack/**", "scripts/tools.sh", false},
		{"[", "x", false},
	}
	for _, tc := range tests {
		if got := PathMatches(tc.glob, tc.path); got != tc.want {
			t.Errorf("PathMatches(%q, %q) = %v, want %v", tc.glob, tc.path, got, tc.want)
		}
	}
}

// describe renders a change for test failure messages.
func describe(c Change) (s string) {
	s = fmt.Sprintf("root=%s files=%v ecosystems=%v enabled=%v", c.Root, c.Files, c.Ecosystems, c.Enabled)
	return s
}
