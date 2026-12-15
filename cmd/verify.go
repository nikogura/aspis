// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"fmt"
	"os"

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
		var wd string
		wd, err = os.Getwd()
		if err != nil {
			err = fmt.Errorf("failed to read the working directory: %w", err)
			return err
		}
		_, _, err = trustCheck(out, wd)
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
		rep, err = verify.Verify(path, policy)
		if err != nil {
			return err
		}
		writeVerification(out, rep)
	}
	return err
}

//nolint:gochecknoinits // Cobra boilerplate
func init() {
	rootCmd.AddCommand(verifyCmd)
}
