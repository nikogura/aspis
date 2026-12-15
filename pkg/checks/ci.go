// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package checks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/repo"
)

// ciStatus reads the forge's CI result for the commit this change builds on and reports it.
// The commit is the nearest ancestor of HEAD that exists upstream, so a chain of local commits
// is judged against the last pushed state. Every run is a note: its name, status, and
// conclusion, with the command that read it. A red result is not a finding, since the change
// in hand may be the fix. The one finding is a state that could not be read: no upstream, or no
// way to ask the forge. An unread state is a guess.
type ciStatus struct{}

// ghRunner executes the gh CLI. Tests replace it; production uses the binary on PATH.
//
//nolint:gochecknoglobals // a seam for offline tests; production always uses the default
var ghRunner = runGH

type ciRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

func (ciStatus) Run(ctx context.Context, _ aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	base, baseErr := repo.Git(ctx, chg.Root, "merge-base", "HEAD", "@{upstream}")
	if baseErr != nil {
		findings = append(findings, Finding{
			Path:         "HEAD",
			Message:      "CI status cannot be read: no upstream: " + strings.TrimSpace(baseErr.Error()),
			Reproduction: "git merge-base HEAD @{upstream}",
		})
		return findings, err
	}
	sha := strings.TrimSpace(string(base))
	short := sha[:min(len(sha), 12)]
	command := fmt.Sprintf("gh run list --commit %s --json name,status,conclusion --limit 50", sha)
	out, ghErr := ghRunner(ctx, chg.Root, "run", "list", "--commit", sha, "--json", "name,status,conclusion", "--limit", "50")
	if ghErr != nil {
		findings = append(findings, Finding{
			Path:         short,
			Message:      "CI status cannot be read: " + strings.TrimSpace(ghErr.Error()),
			Reproduction: command,
		})
		return findings, err
	}
	var runs []ciRun
	err = json.Unmarshal(out, &runs)
	if err != nil {
		err = fmt.Errorf("gh returned unreadable output: %w", err)
		return findings, err
	}
	if len(runs) == 0 {
		findings = append(findings, Finding{Path: short, Message: "CI: no run recorded for the commit this change builds on", Reproduction: command, Note: true})
		return findings, err
	}
	for _, r := range runs {
		state := r.Conclusion
		if r.Status != "completed" {
			state = r.Status
		}
		findings = append(findings, Finding{Path: short, Message: fmt.Sprintf("CI: %s is %s", r.Name, state), Reproduction: command, Note: true})
	}
	return findings, err
}

// ghPath is the gh binary CI status is read with. Like git, it is pinned by absolute path from
// the system configuration rather than found on PATH, which the author of the change shapes; a
// shimmed gh would forge the green notes the human reads before approving.
//
//nolint:gochecknoglobals // one process-wide path, pinned once from the system configuration
var ghPath = "/usr/bin/gh"

// SetGHPath names the gh binary CI status is read with.
func SetGHPath(path string) {
	ghPath = path
}

func runGH(ctx context.Context, dir string, args ...string) (out []byte, err error) {
	cmd := exec.CommandContext(ctx, ghPath, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err = cmd.Output()
	if err != nil {
		err = fmt.Errorf("gh %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		return out, err
	}
	return out, err
}
