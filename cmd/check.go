// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/checks"
	"github.com/nikogura/aspis/pkg/repo"
)

//nolint:gochecknoglobals // Cobra boilerplate
var checkMessageFile string

//nolint:gochecknoglobals // Cobra boilerplate
var checkVerbose bool

//nolint:gochecknoglobals // Cobra boilerplate
var checkFormat string

//nolint:gochecknoglobals // Cobra boilerplate
var checkCmd = &cobra.Command{
	Use:   "check",
	Short: "Judge the staged change against the mounted rule set",
	Long: `Runs every mechanical rule in force for the staged change and prints each finding as a
location, a rule, and a reproduction. Exits non-zero when any finding stands.`,
	RunE: func(cmd *cobra.Command, _ []string) (err error) {
		err = runCheck(cmd)
		return err
	},
}

// ErrFindings is returned when the change does not pass.
var ErrFindings = errors.New("the change does not pass")

func runCheck(cmd *cobra.Command) (err error) {
	var set aspis.RuleSet
	set, err = aspis.LoadRules(rulesFile)
	if err != nil {
		err = fmt.Errorf("failed to load rules from %s: %w", rulesFile, err)
		return err
	}
	var chg repo.Change
	chg, err = repo.Load(cmd.Context(), ".", checkMessageFile)
	if err != nil {
		err = fmt.Errorf("failed to read the staged change: %w", err)
		return err
	}
	var rep checks.Report
	rep, err = checks.DefaultRegistry().Run(cmd.Context(), set, &chg, time.Now())
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if checkFormat == "json" {
		err = writeJSON(out, rep, len(chg.Files))
		if err != nil {
			return err
		}
		if len(rep.Findings) > 0 {
			err = fmt.Errorf("%w: %d finding(s)", ErrFindings, len(rep.Findings))
		}
		return err
	}
	for _, f := range rep.Findings {
		fmt.Fprintln(out, f.String())
	}
	if checkVerbose {
		for _, f := range rep.Waived {
			fmt.Fprintln(out, "waived: "+f.String())
		}
		for _, s := range rep.Skipped {
			fmt.Fprintln(out, "skipped: "+s)
		}
	}
	if len(rep.Findings) > 0 {
		err = fmt.Errorf("%w: %d finding(s)", ErrFindings, len(rep.Findings))
		return err
	}
	fmt.Fprintf(out, "aspis: %d staged file(s) pass; %d waived, %d skipped\n", len(chg.Files), len(rep.Waived), len(rep.Skipped))
	return err
}

//nolint:gochecknoinits // Cobra boilerplate
func init() {
	checkCmd.Flags().StringVar(&rulesFile, "rules", defaultRulesPath(), "path to the rule set (ASPIS_RULES)")
	checkCmd.Flags().StringVar(&checkMessageFile, "message", "", "file holding the commit message to judge")
	checkCmd.Flags().BoolVarP(&checkVerbose, "verbose", "v", false, "also list waived and skipped rules")
	checkCmd.Flags().StringVar(&checkFormat, "format", "text", "output format: text or json")
	rootCmd.AddCommand(checkCmd)
}

// jsonReport is the report as a machine-readable document, the contract an agent or an MCP
// tool consumes.
type jsonReport struct {
	Pass     bool             `json:"pass"`
	Files    int              `json:"files"`
	Findings []checks.Finding `json:"findings"`
	Waived   []checks.Finding `json:"waived"`
	Skipped  []string         `json:"skipped"`
}

func writeJSON(out io.Writer, rep checks.Report, files int) (err error) {
	doc := jsonReport{Pass: len(rep.Findings) == 0, Files: files, Findings: rep.Findings, Waived: rep.Waived, Skipped: rep.Skipped}
	if doc.Findings == nil {
		doc.Findings = []checks.Finding{}
	}
	if doc.Waived == nil {
		doc.Waived = []checks.Finding{}
	}
	if doc.Skipped == nil {
		doc.Skipped = []string{}
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	err = enc.Encode(doc)
	if err != nil {
		err = fmt.Errorf("failed to encode the report: %w", err)
		return err
	}
	return err
}
