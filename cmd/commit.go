// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/checks"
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

// trustCheck establishes trust in everything the gate depends on before any of it is used,
// and returns the bytes of the rule set it verified, so the rules parsed are the rules
// verified, along with the system configuration. Package tests, which run in-process from a
// writable test binary, replace it.
//
//nolint:gochecknoglobals // a seam for in-process tests; production always uses the default
var trustCheck = establishTrust

//nolint:gochecknoglobals // Cobra boilerplate
var commitCmd = &cobra.Command{
	Use:   "commit",
	Short: "Judge the staged change and, only on green, commit it with a sign-off",
	Long: `Runs the same judgement as check, with the commit message included, and records the change
under the operator's git identity with a Signed-off-by trailer only when no finding stands.

A change never lands under a message it was not judged with, never with content the rules
did not see, and never through a proctor the author could have rewritten. Trust comes first:
the binary, the installed rule set, the system configuration, and the truststore must each
sit outside the repository, be owned by another user, and be unwritable by group or others,
and the binary and rule set are verified by checksum, signature, and attestation under the
policy in ` + InstalledConfig + `. Only then are the verified rules parsed and run. The gate's
own configuration is read from HEAD, never from the work tree. After the oracle has run,
the index must still hash to what was judged, and the message committed is the message
judged. Commit takes no --rules flag and ignores ASPIS_RULES for the same reasons.`,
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
	out := cmd.OutOrStdout()
	var rules []byte
	var cfg verify.Config
	rules, cfg, err = trustCheck(cmd.Context(), out)
	if err != nil {
		return err
	}
	var chg repo.Change
	chg, err = loadChange(cmd, commitMessageFile)
	if err != nil {
		return err
	}
	var set aspis.RuleSet
	set, err = aspis.ParseRulesIn(rules, filepath.Dir(installedRules))
	if err != nil {
		err = rulesLoadError(installedRules, err)
		return err
	}
	err = trustRuleFiles(set, chg)
	if err != nil {
		return err
	}
	err = unknownGates(set, chg)
	if err != nil {
		return err
	}
	if len(chg.Files) == 0 && len(chg.Deleted) == 0 {
		err = repo.ErrNothingStaged
		return err
	}
	var v verdict
	v, err = judge(cmd, set, chg)
	if err != nil {
		return err
	}
	err = report(out, v, "text", true)
	if err != nil {
		return err
	}
	if len(v.report.Findings) > 0 {
		err = fmt.Errorf("%w: %d finding(s); nothing committed", ErrFindings, len(v.report.Findings))
		return err
	}
	opts := repo.CommitOptions{
		RequireSigning: cfg.Commit.RequireSigning,
		GPG:            cfg.Tools.GPG,
		Identity:       repo.Identity{Name: cfg.Commit.Identity.Name, Email: cfg.Commit.Identity.Email},
		SigningKey:     cfg.Commit.SigningKey,
		GNUPGHome:      cfg.Tools.GNUPGHome,
	}
	err = previewCommit(cmd.Context(), out, v.change, opts)
	if err != nil {
		return err
	}
	var hash string
	hash, err = v.change.Commit(cmd.Context(), opts)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "aspis: committed %s\n", hash)
	return err
}

// establishTrust is the default trustCheck, and it runs before any git command does. The
// system configuration is read first, since nothing else can be trusted until the programs are
// named; the git binary passes the ownership test and is pinned before it locates the
// repository; then every file the gate depends on is held to the test and the binary and the
// rule set are verified under the installed policy. The rule set is read once; the bytes
// verified are the bytes returned. The gpg program is tested only when signing is required;
// otherwise it is tested at the moment a signature is made, so a host without gpg still
// commits unsigned changes. The configuration and truststore are tested only when present.
func establishTrust(ctx context.Context, out io.Writer) (rules []byte, cfg verify.Config, err error) {
	var exe string
	exe, err = os.Executable()
	if err != nil {
		err = fmt.Errorf("%w: cannot locate the running binary: %w", repo.ErrUntrustedProctor, err)
		return rules, cfg, err
	}
	uid := os.Getuid()
	// The configuration is tested before it is read: nothing in it is believed until the file
	// itself passes, and it is optional, so only a present file is tested.
	_, statErr := os.Stat(installedConfig)
	if statErr == nil {
		err = repo.TrustedFile(installedConfig, uid)
		if err != nil {
			return rules, cfg, err
		}
	}
	cfg, err = verify.LoadConfig(installedConfig)
	if err != nil {
		return rules, cfg, err
	}
	policy := cfg.Verify
	err = repo.TrustedFile(cfg.Tools.Git, uid)
	if err != nil {
		return rules, cfg, err
	}
	repo.SetGitPath(cfg.Tools.Git)
	checks.SetGHPath(cfg.Tools.GH)
	// The repository under judgement, when there is one. verify runs from anywhere, so a
	// working directory outside any repository is simply the place the gate is being proven.
	var root string
	root, err = repo.TopLevel(ctx, ".")
	if err != nil {
		root, err = os.Getwd()
		if err != nil {
			err = fmt.Errorf("failed to read the working directory: %w", err)
			return rules, cfg, err
		}
	}
	must := []string{exe, installedRules, cfg.Tools.Git}
	if cfg.Commit.RequireSigning {
		must = append(must, cfg.Tools.GPG)
	}
	err = trustAll(must, []string{installedConfig, policy.Truststore, cfg.Tools.GH}, root, uid)
	if err != nil {
		return rules, cfg, err
	}
	var rep verify.Report
	rep, err = verify.Verify(exe, verify.KindBinary, policy)
	if err != nil {
		return rules, cfg, err
	}
	writeVerification(out, rep)
	rules, err = os.ReadFile(installedRules) //nolint:gosec // the installed rules path is fixed
	if err != nil {
		err = fmt.Errorf("failed to read the installed rules %s: %w", installedRules, err)
		return rules, cfg, err
	}
	rep, err = verify.VerifyBytes(installedRules, rules, verify.KindRules, policy)
	if err != nil {
		return rules, cfg, err
	}
	writeVerification(out, rep)
	return rules, cfg, err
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

// previewCommit resolves the two decisions the human should see before git acts, whether the
// commit is signed and as whom it is recorded, and prints the preview.
func previewCommit(ctx context.Context, out io.Writer, chg repo.Change, opts repo.CommitOptions) (err error) {
	var sign bool
	sign, err = chg.WillSign(ctx, opts)
	if err != nil {
		return err
	}
	var id repo.Identity
	var pinned bool
	id, pinned, err = chg.Identity(ctx, opts)
	if err != nil {
		return err
	}
	writeCommitPreview(out, chg, id, pinned, sign)
	return err
}

// writeCommitPreview names what is about to be committed, and as whom, before git acts. When
// a signature will be made it says so, because a signing prompt shows the key, not the commit,
// and this puts the commit on the screen a moment earlier so the human knows which change
// their PIN is for. An unsigned commit says that instead, so the audit output never claims a
// signature that did not happen.
func writeCommitPreview(out io.Writer, chg repo.Change, id repo.Identity, pinned bool, sign bool) {
	subject, _, _ := strings.Cut(chg.Message, "\n")
	fmt.Fprintf(out, "aspis: committing %q\n", strings.TrimSpace(subject))
	source := "from git's system configuration"
	if pinned {
		source = "pinned by the system configuration"
	}
	fmt.Fprintf(out, "aspis: as %s, %s\n", id, source)
	fmt.Fprintf(out, "aspis: standing configuration: %s\n", repo.StandingSource())
	const shown = 8
	paths := chg.Paths()
	for i, f := range paths {
		if i == shown {
			fmt.Fprintf(out, "  ... and %d more\n", len(paths)-shown)
			break
		}
		if i >= len(chg.Files) {
			fmt.Fprintf(out, "  deleted: %s\n", f)
			continue
		}
		fmt.Fprintf(out, "  %s\n", f)
	}
	if sign {
		fmt.Fprintln(out, "aspis: signing as the git identity; the key prompt that follows is for this commit")
		return
	}
	fmt.Fprintln(out, "aspis: committing unsigned; no trusted configuration requires a signature and the repository has not asked for one")
}

// trustRuleFiles holds every file a rule in force reads to the same ownership test as the rule
// set itself. A verified rule set that reads an unverified file is verified in name only.
func trustRuleFiles(set aspis.RuleSet, chg repo.Change) (err error) {
	uid := os.Getuid()
	for _, rule := range set.Rules {
		if rule.Check == nil || rule.Check.PatternsFrom == "" || !rule.Applies(chg) {
			continue
		}
		err = repo.TrustedPath(rule.Check.PatternsFrom, chg.Root, uid)
		if err != nil {
			err = fmt.Errorf("rule %s reads %s: %w", rule.ID, rule.Check.PatternsFrom, err)
			if standing(chg, rule.Scope.EnabledBy) {
				err = fmt.Errorf("%w; the gate %q is enabled by ~/%s, and the file it needs is installed with sudo make install TERMS=<path>", err, rule.Scope.EnabledBy, repo.UserConfigFile)
			}
			return err
		}
	}
	return err
}

// standing reports whether a gate was enabled by the human's standing configuration.
func standing(chg repo.Change, gate string) (yes bool) {
	for _, g := range chg.StandingGates {
		if g == gate {
			yes = true
			return yes
		}
	}
	return yes
}

// trustAll holds every required path, and every optional path that exists, to the trust test.
func trustAll(required []string, optional []string, root string, uid int) (err error) {
	for _, path := range required {
		err = repo.TrustedPath(path, root, uid)
		if err != nil {
			return err
		}
	}
	for _, path := range optional {
		_, presentErr := os.Stat(path)
		if presentErr != nil {
			continue
		}
		err = repo.TrustedPath(path, root, uid)
		if err != nil {
			return err
		}
	}
	return err
}
