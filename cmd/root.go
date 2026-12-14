// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

// Package cmd holds the command-line views over the aspis library.
package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

const exitFailure = 100

//nolint:gochecknoglobals // Cobra boilerplate
var rootCmd = &cobra.Command{
	Use:   "aspis",
	Short: "A proctor for changes",
	Long: `Aspis stands between an author, human or agent, and the commit. It runs the
repository's own checks, then the standards those checks cannot express, and it
commits only on green. The author never certifies its own work.`,
	SilenceUsage:  true,
	SilenceErrors: true,
}

// Execute runs the root command and exits non-zero on failure.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(exitFailure)
	}
}
