// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nikogura/aspis/pkg/verify"
)

//nolint:gochecknoglobals // Cobra boilerplate
var verifyCmd = &cobra.Command{
	Use:   "verify [artifact...]",
	Short: "Verify the installed proctor, or the named artifacts, under the installed policy",
	Long: `Runs the trust checks commit runs, and reports them: ownership of each file the gate depends
on, then checksum, signature, and attestation of the binary and rule set under the policy in
` + InstalledConfig + `. With arguments, verifies those artifacts instead. Exits non-zero on any failure,
so an operator or a CI job can prove an installation before relying on it.`,
	RunE: func(cmd *cobra.Command, args []string) (err error) {
		err = runVerify(cmd, args)
		return err
	},
}

func runVerify(cmd *cobra.Command, args []string) (err error) {
	out := cmd.OutOrStdout()
	if len(args) == 0 {
		_, _, err = trustCheck(cmd.Context(), out)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "aspis: the installed proctor is trusted")
		return err
	}
	var policy verify.Policy
	policy, err = verify.LoadPolicy(installedConfig)
	if err != nil {
		return err
	}
	for _, path := range args {
		var rep verify.Report
		rep, err = verify.Verify(path, kindOf(path), policy)
		if err != nil {
			return err
		}
		writeVerification(out, rep)
	}
	return err
}

// kindOf names the role an artifact given on the command line plays: a YAML file is a rule
// set, anything else is the binary. The installed paths are verified under their known roles
// without this guess.
func kindOf(path string) (kind verify.Kind) {
	kind = verify.KindBinary
	if strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml") {
		kind = verify.KindRules
	}
	return kind
}

//nolint:gochecknoinits // Cobra boilerplate
func init() {
	rootCmd.AddCommand(verifyCmd)
}
