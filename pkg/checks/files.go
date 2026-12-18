// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package checks

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nikogura/aspis/pkg/aspis"
	"github.com/nikogura/aspis/pkg/repo"
)

// regexForbid reports every line of a selected file that matches a forbidden pattern. A line
// carrying the rule's allow marker is deliberate and is not reported.
type regexForbid struct{}

func (regexForbid) Run(ctx context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	var patterns []*regexp.Regexp
	patterns, err = compilePatterns(rule)
	if err != nil {
		return findings, err
	}
	for _, path := range rule.Files(*chg) {
		var data []byte
		data, err = chg.Read(ctx, path)
		if err != nil {
			return findings, err
		}
		// Every selected file is scanned, whatever its bytes. A pattern rule that skipped content
		// it judged binary would pass a secret behind one NUL byte, so there is no such judgement
		// to make: a match in a real binary is a finding the human waives or the author removes.
		findings = append(findings, scanLines(path, data, rule.Check.AllowMarker, patterns, rawText)...)
		// Text in UTF-16 puts a NUL beside every ASCII character, so no pattern matches its raw
		// bytes. Such a file is decoded and scanned again as the text it is.
		decoded, wide := decodeUTF16(data)
		if wide {
			findings = append(findings, scanLines(path, decoded, rule.Check.AllowMarker, patterns, utf16Text)...)
		}
	}
	// The message is scanned without the allow marker. A marker in a file is reviewed where it
	// sits; a marker in the message body is written by the author the rule guards against and
	// shown to nobody before the commit, so the message is never allowed to waive its own scan.
	if rule.Scope.Commit && chg.Message != "" {
		findings = append(findings, scanLines("commit", []byte(chg.Message), "", patterns, rawText)...)
	}
	return findings, err
}

// decodeUTF16 returns data decoded from UTF-16 to UTF-8 when it is UTF-16 text: when it opens
// with a byte-order mark, or when, with no mark, NULs fill one byte of every pair and almost
// none of the other through its first kilobyte, the shape ASCII text takes in UTF-16 without a
// mark. Anything else is not decoded, and the raw scan stands alone.
func decodeUTF16(data []byte) (decoded []byte, wide bool) {
	var bigEndian bool
	body := data
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		body = data[2:]
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		body, bigEndian = data[2:], true
	default:
		var found bool
		bigEndian, found = unmarkedUTF16(data)
		if !found {
			return decoded, wide
		}
	}
	units := make([]uint16, 0, len(body)/2)
	for i := 0; i+1 < len(body); i += 2 {
		if bigEndian {
			units = append(units, uint16(body[i])<<8|uint16(body[i+1]))
			continue
		}
		units = append(units, uint16(body[i+1])<<8|uint16(body[i]))
	}
	decoded = []byte(string(utf16.Decode(units)))
	wide = true
	return decoded, wide
}

// unmarkedUTF16 reports whether data reads as UTF-16 with no byte-order mark, and in which byte
// order: at least nine pairs in ten carry a NUL on one side and at most one in a hundred on the
// other, over the first kilobyte.
func unmarkedUTF16(data []byte) (bigEndian bool, found bool) {
	sample := data[:min(len(data), 1024)]
	pairs := len(sample) / 2
	if pairs < 4 {
		return bigEndian, found
	}
	var even, odd int
	for i := 0; i+1 < len(sample); i += 2 {
		if sample[i] == 0 {
			even++
		}
		if sample[i+1] == 0 {
			odd++
		}
	}
	switch {
	case odd*10 >= pairs*9 && even*100 <= pairs:
		found = true
	case even*10 >= pairs*9 && odd*100 <= pairs:
		bigEndian, found = true, true
	}
	return bigEndian, found
}

// textEncoding says how the scanned text was read from the file, so a finding names it and its
// reproduction reads the file the same way.
type textEncoding int

const (
	rawText textEncoding = iota
	utf16Text
)

func (e textEncoding) note() (note string) {
	if e == utf16Text {
		note = " (in UTF-16 text)"
	}
	return note
}

func (e textEncoding) reproduction(pattern string, path string) (command string) {
	command = fmt.Sprintf("grep -naE %q %s", pattern, path)
	if e == utf16Text {
		command = fmt.Sprintf("iconv -f UTF-16 -t UTF-8 %s | grep -nE %q", path, pattern)
	}
	return command
}

// scanLines matches every line of data against the patterns. Lines are found by walking the
// buffer for newlines, with no limit on a line's length: Go's regular expressions run in linear
// time, so a minified bundle or a run of zero bytes is scanned like any other line rather than
// refusing the judgement with an error no waiver can answer.
func scanLines(path string, data []byte, allowMarker string, patterns []*regexp.Regexp, encoding textEncoding) (findings []Finding) {
	line := 0
	for rest := data; len(rest) > 0; {
		line++
		text := rest
		end := bytes.IndexByte(rest, '\n')
		if end >= 0 {
			text, rest = rest[:end], rest[end+1:]
		} else {
			rest = nil
		}
		text = bytes.TrimSuffix(text, []byte{'\r'})
		if allowMarker != "" && bytes.Contains(text, []byte(allowMarker)) {
			continue
		}
		for _, re := range patterns {
			if re.Match(text) {
				findings = append(findings, Finding{
					Path:         path,
					Line:         line,
					Message:      fmt.Sprintf("matches forbidden pattern %q%s", re.String(), encoding.note()),
					Reproduction: encoding.reproduction(re.String(), path),
				})
				break
			}
		}
	}
	return findings
}

func compilePatterns(rule aspis.Rule) (patterns []*regexp.Regexp, err error) {
	raw := append([]string{}, rule.Check.Patterns...)
	if rule.Check.PatternsFrom != "" {
		var extra []string
		extra, err = patternsFromFile(rule.Check.PatternsFrom)
		if err != nil {
			return patterns, err
		}
		raw = append(raw, extra...)
	}
	for _, p := range raw {
		var re *regexp.Regexp
		re, err = regexp.Compile(p)
		if err != nil {
			err = fmt.Errorf("rule %s has an invalid pattern %q: %w", rule.ID, p, err)
			return patterns, err
		}
		patterns = append(patterns, re)
	}
	return patterns, err
}

// patternsFromFile reads one pattern per line, ignoring blank lines and comments.
func patternsFromFile(path string) (patterns []string, err error) {
	var data []byte
	data, err = os.ReadFile(path) //nolint:gosec // the patterns path is operator-supplied by design
	if err != nil {
		err = fmt.Errorf("failed to read patterns from %s: %w", path, err)
		return patterns, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns, err
}

// pathForbid reports any changed file under a forbidden path.
type pathForbid struct{}

func (pathForbid) Run(_ context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	for _, path := range rule.Paths(*chg) {
		for _, glob := range rule.Check.Paths {
			if repo.PathMatches(glob, path) {
				findings = append(findings, Finding{
					Path:         path,
					Message:      fmt.Sprintf("path is under forbidden location %q", glob),
					Reproduction: fmt.Sprintf("git diff --cached --name-only -- %q", path),
				})
				break
			}
		}
	}
	return findings, err
}

// fileHeader reports selected files whose first lines do not match the required header.
type fileHeader struct{}

func (fileHeader) Run(ctx context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	var re *regexp.Regexp
	re, err = regexp.Compile(rule.Check.Pattern)
	if err != nil {
		err = fmt.Errorf("rule %s has an invalid header pattern: %w", rule.ID, err)
		return findings, err
	}
	for _, path := range rule.Files(*chg) {
		var data []byte
		data, err = chg.Read(ctx, path)
		if err != nil {
			return findings, err
		}
		head := data[:min(len(data), 512)]
		if !re.Match(head) {
			findings = append(findings, Finding{
				Path:         path,
				Line:         1,
				Message:      "file does not start with the required header",
				Reproduction: fmt.Sprintf("head -c 512 %s | grep -E %q", path, rule.Check.Pattern),
			})
		}
	}
	return findings, err
}

// pairedChange reports a change to the selected files that touches none of the paired files,
// such as code without tests.
type pairedChange struct{}

func (pairedChange) Run(_ context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	selected := rule.Files(*chg)
	if len(selected) == 0 {
		return findings, err
	}
	// A deletion is a change to the paired path too: removing an obsolete test beside the code
	// it covered is the pair, not the absence of one.
	for _, f := range chg.Paths() {
		for _, glob := range rule.Check.Requires {
			if repo.PathMatches(glob, f) {
				return findings, err
			}
		}
	}
	for _, path := range selected {
		findings = append(findings, Finding{
			Path:         path,
			Message:      "changed without a matching change to " + strings.Join(rule.Check.Requires, ", "),
			Reproduction: "git diff --cached --name-only",
		})
	}
	return findings, err
}

// termFrequency reports a selected file that uses a term more often than the rule allows.
type termFrequency struct{}

func (termFrequency) Run(ctx context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	for _, path := range rule.Files(*chg) {
		var data []byte
		data, err = chg.Read(ctx, path)
		if err != nil {
			return findings, err
		}
		for _, limit := range rule.Check.Terms {
			count := countWord(string(data), limit.Term)
			if count > limit.Max {
				findings = append(findings, Finding{
					Path:         path,
					Message:      fmt.Sprintf("uses %q %d times; the limit is %d", limit.Term, count, limit.Max),
					Reproduction: fmt.Sprintf("grep -oi %q %s | wc -l", limit.Term, path),
				})
			}
		}
	}
	return findings, err
}

// markdownHeadings reports ATX headings whose principal words are not capitalised.
type markdownHeadings struct{}

// minorWords are not capitalised unless first or last.
//
//nolint:gochecknoglobals // a fixed table, not mutable state
var minorWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true, "nor": true,
	"of": true, "to": true, "in": true, "on": true, "at": true, "by": true, "for": true,
	"as": true, "vs": true, "via": true, "with": true, "from": true, "into": true, "over": true,
}

func (markdownHeadings) Run(ctx context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	for _, path := range rule.Files(*chg) {
		var data []byte
		data, err = chg.Read(ctx, path)
		if err != nil {
			return findings, err
		}
		findings = append(findings, headingFindings(path, string(data))...)
	}
	return findings, err
}

// headingFindings reports ATX headings that are not in Title Case. Fenced code is skipped, with
// the fence tracked as CommonMark defines it: a run of three or more backticks or tildes,
// indented by at most three spaces, opens it, and only a run of the same character at least as
// long, alone on its line, closes it, so a fence of the other character or a shorter run inside
// does not end it early. A fence-shaped line indented four spaces or more is indented code, not
// a fence, and opens nothing. A heading begins at column one; an indented # is a comment in code.
func headingFindings(path string, content string) (findings []Finding) {
	fence := ""
	for i, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		indented := strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
		if fence == "" {
			if opened := fenceMarker(trimmed); opened != "" && !indented {
				fence = opened
				continue
			}
		} else {
			if closes := fenceMarker(trimmed); closes != "" && !indented && closes[0] == fence[0] && len(closes) >= len(fence) && trimmed == closes {
				fence = ""
			}
			continue
		}
		if !strings.HasPrefix(line, "#") {
			continue
		}
		heading := strings.TrimSpace(strings.TrimLeft(line, "#"))
		offender := firstLowercasePrincipalWord(heading)
		if offender != "" {
			findings = append(findings, Finding{
				Path:         path,
				Line:         i + 1,
				Message:      fmt.Sprintf("heading %q is not in Title Case (%q)", heading, offender),
				Reproduction: fmt.Sprintf("sed -n %dp %s", i+1, path),
			})
		}
	}
	return findings
}

// fenceMarker returns the leading run of three or more backticks or tildes on a trimmed line,
// or an empty string when the line does not begin a fence.
func fenceMarker(trimmed string) (marker string) {
	if trimmed == "" || (trimmed[0] != '`' && trimmed[0] != '~') {
		return marker
	}
	run := 0
	for run < len(trimmed) && trimmed[run] == trimmed[0] {
		run++
	}
	if run < 3 {
		return marker
	}
	marker = trimmed[:run]
	return marker
}

// firstLowercasePrincipalWord returns the first word that should be capitalised and is not.
// Words carrying code spans, paths, versions, or digits are left to the author.
func firstLowercasePrincipalWord(heading string) (offender string) {
	words := strings.Fields(heading)
	for i, w := range words {
		if strings.ContainsAny(w, "`._/0123456789") {
			continue
		}
		core := strings.Trim(w, "\"'*_():,;!?-")
		if core == "" {
			continue
		}
		first := []rune(core)[0]
		if !unicode.IsLetter(first) || unicode.IsUpper(first) {
			continue
		}
		if minorWords[strings.ToLower(core)] && i != 0 && i != len(words)-1 {
			continue
		}
		offender = w
		return offender
	}
	return offender
}

// repoChecks runs the repository's own oracle: the commands configured in .aspis.yaml, or the
// rule's default when the repository configures none and has a Makefile. Each must exit zero,
// in order; the first failure is the finding and its command is the reproduction. A repository
// with no oracle at all is a finding too: a check that is not run is a comment.
type repoChecks struct{}

func (repoChecks) Run(ctx context.Context, rule aspis.Rule, chg *repo.Change) (findings []Finding, err error) {
	var dirty []string
	dirty, err = repo.WorkTreeDrift(ctx, chg.Root)
	if err != nil {
		return findings, err
	}
	if len(dirty) > 0 {
		findings = append(findings, Finding{
			Path:         dirty[0],
			Message:      fmt.Sprintf("the work tree differs from the index in %d path(s), so the oracle would judge code that is not what lands; stage or stash: %s", len(dirty), strings.Join(dirty, ", ")),
			Reproduction: "git status --porcelain",
		})
		return findings, err
	}
	commands := chg.Checks
	source := repo.ConfigFile
	if len(commands) == 0 && chg.HasFile("Makefile") {
		commands = rule.Check.Default
		source = "Makefile"
	}
	if len(commands) == 0 {
		findings = append(findings, Finding{
			Path:         repo.ConfigFile,
			Message:      "the repository declares no checks and has no Makefile; add a checks list to " + repo.ConfigFile,
			Reproduction: "test -f " + repo.ConfigFile + " && grep -A2 '^checks:' " + repo.ConfigFile,
		})
		return findings, err
	}
	for _, c := range commands {
		out, runErr := runCommand(ctx, chg.Root, c.Run)
		if runErr == nil {
			continue
		}
		findings = append(findings, Finding{
			Path:         source,
			Message:      fmt.Sprintf("check %q (%s) failed: %s", c.Name, c.Run, lastLines(out, 5)),
			Reproduction: c.Run,
		})
		break
	}
	return findings, err
}

func lastLines(out string, n int) (tail string) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	tail = strings.Join(lines, " | ")
	return tail
}

// countWord counts whole-word, case-insensitive occurrences of term: those with no word
// character on either side, so "seam" does not count "seamless". The edges are tested
// directly rather than with \b, which is a transition between a word and a non-word character
// and so can never sit beside a term whose own edge is not a word character; under \b a term
// such as "C++" or ".NET" would never match and its limit would be silently dead.
func countWord(text string, term string) (count int) {
	haystack := strings.ToLower(text)
	needle := strings.ToLower(term)
	if needle == "" {
		return count
	}
	pos := 0
	for {
		idx := strings.Index(haystack[pos:], needle)
		if idx < 0 {
			break
		}
		start := pos + idx
		end := start + len(needle)
		if !wordRuneBefore(haystack, start) && !wordRuneAt(haystack, end) {
			count++
		}
		pos = end
	}
	return count
}

// wordRuneBefore reports whether the rune ending at byte offset i is a word character.
func wordRuneBefore(s string, i int) (word bool) {
	if i <= 0 {
		return word
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	word = isWordRune(r)
	return word
}

// wordRuneAt reports whether the rune starting at byte offset i is a word character.
func wordRuneAt(s string, i int) (word bool) {
	if i >= len(s) {
		return word
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	word = isWordRune(r)
	return word
}

// isWordRune matches the \w class: letters, digits, and the underscore.
func isWordRune(r rune) (word bool) {
	word = r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
	return word
}
