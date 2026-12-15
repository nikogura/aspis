#!/usr/bin/env bash
# Claude Code PreToolUse hook: the commit path is the installed proctor, and nothing else.
#
# A commit goes out under a human's identity. The agent may stage, diff, and write the message, but the
# only way it crosses that line is through the installed aspis, which commits only when the rules pass
# and never without a sign-off.
#
# This hook is a tripwire, not the wall. It reads the command text and refuses the forms an agent would
# type, including the obvious disguises: quoted or backslashed "git", git by absolute path, global flags
# between git and the subcommand, a shell -c wrapper, a binary built in a writable tree, the proctor run
# from source. A text match cannot close every encoding of a shell command; the wall is the commit path
# itself, which runs only from the installed, ownership-tested binary, and the signing key, which only
# the human can unlock.
#
# The command is flattened to one line before any pattern sees it: a backslash-newline continuation is
# joined and every other line break becomes a space, so a command split across lines is matched as a
# whole rather than escaping a per-line search. A match ends at whitespace, the end of the text, or any
# shell metacharacter that can follow a command word: a pipe, a redirection, a closing parenthesis, a
# separator, or a closing quote.
#
# It errs toward blocking. A quoted argument that merely contains the forbidden words, such as a search
# for them in the log, is refused too; that cost is accepted, and the search still works with a pattern
# that does not spell the command out.
#
# Blocked:
#   git commit, git push             (any quoting or path for git; any global flags; inside sh -c)
#   <anything>/aspis commit           (a binary built in a tree the agent can write)
#   aspis commit                      (resolved through PATH, which the agent can shape)
#   go run ... commit                 (the proctor run from source)
# Allowed:
#   /usr/local/bin/aspis commit       (root-owned, mode 0755; aspis also verifies this itself)
#
# Install this file where the agent cannot rewrite it: managed settings under /etc/claude-code, owned
# by root, not ~/.claude. See README.md, "Guarding the Guard".
set -uo pipefail

input="$(cat)"
cmd="$(printf '%s' "$input" | jq -r '.tool_input.command // empty' 2>/dev/null || true)"

# Nothing to guard if there is no shell command (non-Bash tools).
[ -n "$cmd" ] || exit 0

# One line: continuations joined, every other line break a space.
cmd="${cmd//$'\\\n'/ }"
cmd="${cmd//$'\r'/ }"
cmd="${cmd//$'\n'/ }"

block() {
  echo "Blocked: $1" >&2
  exit 2
}

# Where a command word may begin, and where it ends.
lead='(^|[[:space:];&|(="'"'"'])'
term='([[:space:]]|$|[;&|<>)"'"'"'])'

# The word git, however quoted, escaped, or pathed, followed by any run of global flags, then commit or push.
git_word='[\\"'"'"']*git[\\"'"'"']*'
path_prefix='([^[:space:];&|(="'"'"']*/)?'
global_flag='(-[[:alnum:]]|--?[[:alnum:]][[:alnum:]=./_-]*)([[:space:]]+[^[:space:];&|]+)?'
git_pattern="${lead}${path_prefix}${git_word}([[:space:]]+${global_flag})*[[:space:]]+(commit|push)${term}"
if printf '%s' "$cmd" | grep -qiE "$git_pattern"; then
  block "'git commit' and 'git push' are human-only. Prepare the change and hand it off, or commit through /usr/local/bin/aspis commit."
fi

# Any aspis commit that is not the installed binary by absolute path.
aspis_pattern="${lead}"'[^[:space:];&|(="'"'"']*aspis[[:space:]]+commit'"${term}"
if printf '%s' "$cmd" | grep -qE "$aspis_pattern"; then
  stripped="$(printf '%s' "$cmd" | sed -E "s#(^|[[:space:];\&|(=\"'])/usr/local/bin/aspis[[:space:]]+commit#\1#g")"
  if printf '%s' "$stripped" | grep -qE "$aspis_pattern"; then
    block "only the installed proctor may commit: /usr/local/bin/aspis commit. A binary built in a writable tree is not a proctor."
  fi
fi

go_run_pattern="${lead}"'go[[:space:]]+run[[:space:]][^;&|]*[[:space:]]commit'"${term}"
if printf '%s' "$cmd" | grep -qE "$go_run_pattern"; then
  block "the proctor is not run from source. Use /usr/local/bin/aspis commit."
fi

exit 0
