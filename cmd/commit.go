// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/nikogura/aspis/pkg/repo"
)

//nolint:gochecknoglobals // Cobra boilerplate
var commitMessageFile string

// ErrNoMessage is returned when commit is asked to record a change without a message file.
var ErrNoMessage = errors.New("a message file is required (-F)")

//nolint:gochecknoglobals // Cobra boilerplate
var commitCmd = &cobra.Command{
	Use:   "commit",
	Short: "Judge the staged change and, only on green, commit it with a sign-off",
	Long: `Runs the same judgement as check, with the commit message included, and records the change
under the operator's git identity with a Signed-off-by trailer only when no finding stands.
A change never lands under a message it was not judged with.`,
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
	var v verdict
	v, err = judge(cmd, commitMessageFile)
	if err != nil {
		return err
	}
	if len(v.change.Files) == 0 {
		err = repo.ErrNothingStaged
		return err
	}
	out := cmd.OutOrStdout()
	err = report(out, v, "text")
	if err != nil {
		return err
	}
	if len(v.report.Findings) > 0 {
		err = fmt.Errorf("%w: %d finding(s); nothing committed", ErrFindings, len(v.report.Findings))
		return err
	}
	var hash string
	hash, err = v.change.Commit(cmd.Context(), commitMessageFile)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "aspis: committed %s\n", hash)
	return err
}

//nolint:gochecknoinits // Cobra boilerplate
func init() {
	commitCmd.Flags().StringVar(&rulesFile, "rules", defaultRulesPath(), "path to the rule set (ASPIS_RULES)")
	commitCmd.Flags().StringVarP(&commitMessageFile, "file", "F", "", "file holding the commit message")
	rootCmd.AddCommand(commitCmd)
}
