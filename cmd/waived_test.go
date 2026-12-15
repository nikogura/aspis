// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"strings"
	"testing"

	"github.com/nikogura/aspis/pkg/repo"
)

// TestCommitListsWaivedFindings: a rule that fired and was waived is something the human is
// about to certify, so the commit path lists it, verbose or not.
func TestCommitListsWaivedFindings(t *testing.T) {
	trustProctor(t)
	root := repo.StageFiles(t, map[string]string{
		"go.mod":        "module example.com/x\n\ngo 1.27\n",
		"pkg/a.go":      "package a\n",
		"pkg/a_test.go": apacheHeader + "package a\n",
	})
	inDir(t, root)
	declareOracle(t, root)
	repo.CommitConfig(t, root, repo.ExceptionsFile, "exceptions:\n  - rule: CONV-GO-002\n    reason: fixture without a header, on purpose\n")
	out, err := runCommitCommand(t, "-F", repo.MessageFile(t, "feat(a): add the a package\n"))
	if err != nil {
		t.Fatalf("expected the waived change to land, got %v\n%s", err, out)
	}
	if !strings.Contains(out, "waived: ") || !strings.Contains(out, "CONV-GO-002") {
		t.Fatalf("expected the waived finding to be listed at commit, got:\n%s", out)
	}
	if !strings.Contains(out, "aspis: standing configuration: none") {
		t.Fatalf("expected the preview to say where the standing configuration came from, got:\n%s", out)
	}
}
