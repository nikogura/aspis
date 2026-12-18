// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/checks"
	"github.com/nikogura/aspis/pkg/repo"
	"github.com/nikogura/aspis/pkg/verify"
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

// verdict is the outcome of judging a change: the change itself and the report on it.
type verdict struct {
	change repo.Change
	report checks.Report
}

// ErrUnknownGate is returned, wrapped, when a configuration enables a gate no rule is enabled
// by. A misspelled gate brings nothing into force, so the rule the human meant to enable would
// stay off in silence.
var ErrUnknownGate = errors.New("enables a gate no rule in the rule set is enabled by")

// unknownGates refuses every enabled gate that no rule in set names, saying which file
// enabled it.
func unknownGates(set aspis.RuleSet, chg repo.Change) (err error) {
	known := make(map[string]bool, len(set.Rules))
	for _, rule := range set.Rules {
		if rule.Scope.EnabledBy != "" {
			known[rule.Scope.EnabledBy] = true
		}
	}
	var unknown []string
	for gate := range chg.Enabled {
		if known[gate] {
			continue
		}
		source := repo.ConfigFile
		if standing(chg, gate) {
			source = "~/" + repo.UserConfigFile
		}
		unknown = append(unknown, fmt.Sprintf("%q (%s)", gate, source))
	}
	if len(unknown) == 0 {
		return err
	}
	sort.Strings(unknown)
	err = fmt.Errorf("%w: %s", ErrUnknownGate, strings.Join(unknown, ", "))
	return err
}

// loadChange reads the staged change in the working directory, with the message in
// messagePath when given.
func loadChange(cmd *cobra.Command, messagePath string) (chg repo.Change, err error) {
	chg, err = repo.Load(cmd.Context(), ".", messagePath)
	if err != nil {
		err = fmt.Errorf("failed to read the staged change: %w", err)
		return chg, err
	}
	return chg, err
}

// judge runs every mechanical rule in set that is in force for the change.
func judge(cmd *cobra.Command, set aspis.RuleSet, chg repo.Change) (v verdict, err error) {
	v.change = chg
	v.report, err = checks.DefaultRegistry().Run(cmd.Context(), set, &v.change, time.Now())
	if err != nil {
		err = fmt.Errorf("failed to run the rules: %w", err)
		return v, err
	}
	return v, err
}

// rulesLoadError wraps a failure to load the rule set at path. When the path is the installed
// set, the likeliest cause is named: a binary upgraded before its rules refuses the old shape,
// correctly, and the cure is to install the rules that match it.
func rulesLoadError(path string, err error) (wrapped error) {
	wrapped = fmt.Errorf("failed to load rules from %s: %w", path, err)
	if path == installedRules {
		wrapped = fmt.Errorf("%w; if the binary was upgraded before its rules, run sudo make install RULES=<rule set> so the two match", wrapped)
	}
	return wrapped
}

func runCheck(cmd *cobra.Command) (err error) {
	adviseWithInstalledTools(cmd.ErrOrStderr())
	var set aspis.RuleSet
	set, err = aspis.LoadRules(rulesFile)
	if err != nil {
		err = rulesLoadError(rulesFile, err)
		return err
	}
	var chg repo.Change
	chg, err = loadChange(cmd, checkMessageFile)
	if err != nil {
		return err
	}
	// A gate is judged against the installed set, the one a commit runs. A narrower set named
	// with --rules may not know a gate the installed one does, so there it is advice.
	gateErr := unknownGates(set, chg)
	if gateErr != nil && rulesFile == installedRules {
		err = gateErr
		return err
	}
	if gateErr != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "aspis: %v\n", gateErr)
	}
	var v verdict
	v, err = judge(cmd, set, chg)
	if err != nil {
		return err
	}
	err = report(cmd.OutOrStdout(), v, checkFormat, checkVerbose)
	if err != nil {
		return err
	}
	if len(v.report.Findings) > 0 {
		err = fmt.Errorf("%w: %d finding(s)", ErrFindings, len(v.report.Findings))
		return err
	}
	return err
}

// report writes the verdict in the requested format. In text, waived findings are listed when
// waived is set, and skipped rules when verbose. The commit path always lists waived findings:
// the human is about to sign, and a rule that fired and was waived is something they are
// certifying, not something to hide behind a count.
func report(out io.Writer, v verdict, format string, waived bool) (err error) {
	if format == "json" {
		err = writeJSON(out, v.report, len(v.change.Files), len(v.change.Deleted))
		return err
	}
	for _, f := range v.report.Findings {
		fmt.Fprintln(out, f.String())
	}
	for _, f := range v.report.Notes {
		fmt.Fprintln(out, "note: "+f.String())
	}
	if waived {
		for _, f := range v.report.Waived {
			fmt.Fprintln(out, "waived: "+f.String())
		}
	}
	if checkVerbose {
		for _, s := range v.report.Skipped {
			fmt.Fprintln(out, "skipped: "+s)
		}
	}
	if len(v.report.Findings) == 0 {
		fmt.Fprintf(out, "aspis: %d staged path(s) pass; %d waived, %d skipped\n", len(v.change.Paths()), len(v.report.Waived), len(v.report.Skipped))
	}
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
	Pass bool `json:"pass"`
	// Files counts the paths with content in the change; Deleted counts the paths it removes.
	Files    int              `json:"files"`
	Deleted  int              `json:"deleted"`
	Findings []checks.Finding `json:"findings"`
	Notes    []checks.Finding `json:"notes"`
	Waived   []checks.Finding `json:"waived"`
	Skipped  []string         `json:"skipped"`
}

func writeJSON(out io.Writer, rep checks.Report, files int, deleted int) (err error) {
	doc := jsonReport{Pass: len(rep.Findings) == 0, Files: files, Deleted: deleted, Findings: rep.Findings, Notes: rep.Notes, Waived: rep.Waived, Skipped: rep.Skipped}
	if doc.Findings == nil {
		doc.Findings = []checks.Finding{}
	}
	if doc.Notes == nil {
		doc.Notes = []checks.Finding{}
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

// adviseWithInstalledTools points advisory commands at the installed git when the system
// configuration names one that exists, and otherwise leaves git to PATH. Advice is not a
// commit: the pinned, ownership-tested path matters when something lands, and commit
// establishes it itself before its first git command. A configuration that cannot be read is
// said so, never silently ignored.
func adviseWithInstalledTools(errOut io.Writer) {
	cfg, err := verify.LoadConfig(installedConfig)
	if err != nil {
		fmt.Fprintf(errOut, "note: the system configuration was not used: %v\n", err)
		return
	}
	_, err = os.Stat(cfg.Tools.Git)
	if err != nil {
		return
	}
	repo.SetGitPath(cfg.Tools.Git)
	checks.SetGHPath(cfg.Tools.GH)
}
