// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nikogura/aspis/pkg/repo"
	"github.com/nikogura/aspis/pkg/verify"
)

//nolint:gochecknoglobals // Cobra boilerplate
var commitMessageFile string

// ErrNoMessage is returned when commit is asked to record a change without a message file.
var ErrNoMessage = errors.New("a message file is required (-F)")

// InstalledConfig is the system configuration on a machine the proctor is installed on.
const InstalledConfig = "/etc/aspis/config.yaml"

// installedRules and installedConfig are the only rule set and configuration commit will
// use. Neither a flag nor the environment can redirect them: a path the author chooses is a
// path the author can write. Package tests point them at fixtures.
//
//nolint:gochecknoglobals // fixed install paths; a seam for in-process tests only
var (
	installedRules  = InstalledRules
	installedConfig = InstalledConfig
)

// trustCheck verifies the binary, the rule set, the configuration, and the truststore before
// a commit is recorded: ownership first, then checksum, signature, and attestation under the
// configured policy. Package tests, which run in-process from a writable test binary, replace
// it.
//
//nolint:gochecknoglobals // a seam for in-process tests; production always uses the default
var trustCheck = establishTrust

//nolint:gochecknoglobals // Cobra boilerplate
var commitCmd = &cobra.Command{
	Use:   "commit",
	Short: "Judge the staged change and, only on green, commit it with a sign-off",
	Long: `Runs the same judgement as check, with the commit message included, and records the change
under the operator's git identity with a Signed-off-by trailer only when no finding stands.

A change never lands under a message it was not judged with, and never through a proctor the
author could have rewritten. Before anything is recorded, the binary, the installed rule set,
the system configuration, and the truststore must each sit outside the repository, be owned
by another user, and be unwritable by group or others; then the binary and rule set are
verified by checksum, signature, and attestation under the policy in ` + InstalledConfig + `.
Commit takes no --rules flag and ignores ASPIS_RULES for the same reason.`,
	RunE: func(cmd *cobra.Command, _ []string) (err error) {
		err = runCommit(cmd)
		return err
	},
}

func runCommit(cmd *cobra.Command) (err error) {
	if commitMessageFile == "" {
		err = ErrNoMessage
		return err
	}
	rulesFile = installedRules
	var v verdict
	v, err = judge(cmd, commitMessageFile)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	err = trustCheck(out, v.change.Root)
	if err != nil {
		return err
	}
	if len(v.change.Files) == 0 {
		err = repo.ErrNothingStaged
		return err
	}
	err = report(out, v, "text")
	if err != nil {
		return err
	}
	if len(v.report.Findings) > 0 {
		err = fmt.Errorf("%w: %d finding(s); nothing committed", ErrFindings, len(v.report.Findings))
		return err
	}
	writeSigningPreview(out, v.change)
	var hash string
	hash, err = v.change.Commit(cmd.Context(), commitMessageFile)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "aspis: committed %s\n", hash)
	return err
}

// establishTrust is the default trustCheck. Every file the gate depends on is checked for
// ownership, and the binary and rule set are then verified under the installed policy. The
// configuration and truststore are checked only when present, since both are optional.
func establishTrust(out io.Writer, root string) (err error) {
	var exe string
	exe, err = os.Executable()
	if err != nil {
		err = fmt.Errorf("%w: cannot locate the running binary: %w", repo.ErrUntrustedProctor, err)
		return err
	}
	var policy verify.Policy
	policy, err = verify.LoadPolicy(installedConfig)
	if err != nil {
		return err
	}
	uid := os.Getuid()
	for _, path := range []string{exe, installedRules} {
		err = repo.TrustedPath(path, root, uid)
		if err != nil {
			return err
		}
	}
	for _, path := range []string{installedConfig, policy.Truststore} {
		_, statErr := os.Stat(path)
		if statErr != nil {
			continue
		}
		err = repo.TrustedPath(path, root, uid)
		if err != nil {
			return err
		}
	}
	for _, path := range []string{exe, installedRules} {
		var rep verify.Report
		rep, err = verify.Verify(path, policy)
		if err != nil {
			return err
		}
		writeVerification(out, rep)
	}
	return err
}

// writeVerification prints one line per artifact naming which legs ran and verified.
func writeVerification(out io.Writer, rep verify.Report) {
	var legs strings.Builder
	for _, l := range []struct {
		name string
		leg  verify.Leg
	}{{"checksum", rep.Checksum}, {"signature", rep.Signature}, {"attestation", rep.Attestation}} {
		state := "off"
		switch {
		case l.leg.Mode == verify.ModeOff:
		case l.leg.OK:
			state = "verified"
		case !l.leg.Present:
			state = "absent"
		}
		fmt.Fprintf(&legs, " %s=%s", l.name, state)
	}
	fmt.Fprintf(out, "aspis: trusted %s sha256=%s%s\n", rep.Artifact, rep.SHA256[:12], legs.String())
}

//nolint:gochecknoinits // Cobra boilerplate
func init() {
	commitCmd.Flags().StringVarP(&commitMessageFile, "file", "F", "", "file holding the commit message")
	rootCmd.AddCommand(commitCmd)
}

// writeSigningPreview names what is about to be committed, and therefore signed, before git
// asks for the key. A signing prompt shows the key, not the commit; this puts the commit on
// the screen a moment earlier, so the human knows which change their PIN is for.
func writeSigningPreview(out io.Writer, chg repo.Change) {
	subject, _, _ := strings.Cut(chg.Message, "\n")
	fmt.Fprintf(out, "aspis: committing %q\n", strings.TrimSpace(subject))
	const shown = 8
	for i, f := range chg.Files {
		if i == shown {
			fmt.Fprintf(out, "  ... and %d more\n", len(chg.Files)-shown)
			break
		}
		fmt.Fprintf(out, "  %s\n", f)
	}
	fmt.Fprintln(out, "aspis: signing as the git identity; the key prompt that follows is for this commit")
}
