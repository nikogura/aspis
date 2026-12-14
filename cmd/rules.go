// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/nikogura/aspis/pkg/aspis"
)

//nolint:gochecknoglobals // Cobra boilerplate
var rulesFile string

//nolint:gochecknoglobals // Cobra boilerplate
var rulesCmd = &cobra.Command{
	Use:   "rules",
	Short: "Inspect the mounted rule set",
}

//nolint:gochecknoglobals // Cobra boilerplate
var rulesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the rules in the mounted rule set",
	RunE: func(cmd *cobra.Command, _ []string) (err error) {
		var set aspis.RuleSet
		set, err = aspis.LoadRules(rulesFile)
		if err != nil {
			err = fmt.Errorf("failed to load rules from %s: %w", rulesFile, err)
			return err
		}
		err = writeRuleTable(cmd, set)
		return err
	},
}

func writeRuleTable(cmd *cobra.Command, set aspis.RuleSet) (err error) {
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	_, err = fmt.Fprintln(w, "ID\tTIER\tKIND\tTITLE")
	if err != nil {
		err = fmt.Errorf("failed to write rule table header: %w", err)
		return err
	}
	for _, r := range set.Rules {
		_, err = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.ID, r.Tier, r.Kind, r.Title)
		if err != nil {
			err = fmt.Errorf("failed to write rule %s: %w", r.ID, err)
			return err
		}
	}
	err = w.Flush()
	if err != nil {
		err = fmt.Errorf("failed to flush rule table: %w", err)
		return err
	}
	return err
}

// InstalledRules is where the rule set lives on a machine the proctor is installed on: a path
// the author of a change cannot write.
const InstalledRules = "/etc/aspis/rules.yaml"

// defaultRulesPath is the rule set used when no --rules flag is given: ASPIS_RULES, or the
// installed set. The working tree is never a default; a rule set the author can edit is no
// standard. Development passes --rules rules/nikogura.yaml explicitly.
func defaultRulesPath() (path string) {
	path = os.Getenv("ASPIS_RULES")
	if path == "" {
		path = InstalledRules
	}
	return path
}

//nolint:gochecknoinits // Cobra boilerplate
func init() {
	rulesCmd.PersistentFlags().StringVar(&rulesFile, "rules", defaultRulesPath(), "path to the rule set (ASPIS_RULES)")
	rulesCmd.AddCommand(rulesListCmd)
	rootCmd.AddCommand(rulesCmd)
}
