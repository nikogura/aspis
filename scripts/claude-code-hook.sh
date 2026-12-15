#!/usr/bin/env bash
# Claude Code PreToolUse hook: the commit path is the installed proctor, and nothing else.
#
# A commit goes out under a human's identity. The agent may stage, diff, and write the message, but the
# only way it crosses that line is through the installed aspis, which commits only when the rules pass
# and never without a sign-off.
#
# This hook is a tripwire, not the wall. It normalizes the command text the way the shell would and then
# matches plain words on the result. The normalization: a backslash-newline continuation is removed, since
# the shell joins the fragments into one word; every other line break becomes a space; quotes and
# backslashes are removed, since the shell removes them before the command runs, so "git", g"it", and
# \git are all git; and the word gap spelled as ${IFS} is a space. After that a match is: git, by any
# path, followed anywhere on the same command by a verb that records or publishes history as a bare
# word; aspis, by any path but the installed one, followed by commit; or go run followed by commit. A
# match ends at whitespace, the end of the text, or a shell metacharacter: a separator, a pipe, a
# redirection, a closing parenthesis, or a backtick.
#
# It errs toward blocking. A git command line that carries one of the verbs as a bare argument, such as
# a log search for the word, is refused too; that cost is accepted, and the search works with the word
# attached to its flag by an equals sign.
#
# What this hook cannot see, and does not claim to: a command word assembled from a variable or an
# expansion, an alias or shell function defined earlier, a script run by its own name, eval over a
# constructed string, a here-document fed to a shell, or a program that commits on the agent's behalf. The
# wall is the commit path itself, which runs only from the installed, ownership-tested binary, with the
# identity, the signing key, and the keyring pinned by the system configuration, and the key's
# passphrase, which only the human can supply.
#
# Blocked:
#   git commit, git push                            (recording and publishing)
#   git commit-tree, git update-ref, git fast-import, git send-pack
#                                                   (the plumbing that records or publishes without porcelain)
#   git merge, git rebase, git cherry-pick, git revert, git am, git pull
#                                                   (porcelain that records commits other than commit)
#   <anything>/aspis commit                         (a binary built in a tree the agent can write)
#   aspis commit                                    (resolved through PATH, which the agent can shape)
#   go run ... commit                               (the proctor run from source)
# Allowed:
#   /usr/local/bin/aspis commit                     (root-owned, mode 0755; aspis also verifies this itself)
#
# Install this file where the agent cannot rewrite it: managed settings under /etc/claude-code, owned
# by root, not ~/.claude. See README.md, "Guarding the Guard".
set -uo pipefail

input="$(cat)"
cmd="$(printf '%s' "$input" | jq -r '.tool_input.command // empty' 2>/dev/null || true)"

# Nothing to guard if there is no shell command (non-Bash tools).
[ -n "$cmd" ] || exit 0

# Normalize as the shell would: continuations join, other line breaks separate, quoting disappears.
cmd="${cmd//$'\\\n'/}"
cmd="${cmd//$'\r'/ }"
cmd="${cmd//$'\n'/ }"
cmd="${cmd//\"/}"
cmd="${cmd//\'/}"
cmd="${cmd//\\/}"
cmd="${cmd//'${IFS}'/ }"
cmd="${cmd//'$IFS'/ }"

block() {
  echo "Blocked: $1" >&2
  exit 2
}

# Where a command word may begin, and where a word ends.
lead='(^|[[:space:];&|(=`])'
term='([[:space:]]|$|[;&|<>)`])'
# The rest of one command: anything up to a separator.
rest='[^;&|`]*'

# git, by any path, with a recording or publishing verb as a bare word anywhere on the same command.
path_prefix='([^[:space:];&|(=`]*/)?'
verbs='(commit|push|commit-tree|update-ref|fast-import|send-pack|merge|rebase|cherry-pick|revert|am|pull)'
git_pattern="${lead}${path_prefix}git[[:space:]]+(${rest}[[:space:]])?${verbs}${term}"
if printf '%s' "$cmd" | grep -qE "$git_pattern"; then
  block "recording or publishing history is human-only. Prepare the change and hand it off, or commit through /usr/local/bin/aspis commit."
fi

# Any aspis commit that is not the installed binary by absolute path.
aspis_pattern="${lead}"'[^[:space:];&|(=`]*aspis[[:space:]]+commit'"${term}"
if printf '%s' "$cmd" | grep -qE "$aspis_pattern"; then
  stripped="$(printf '%s' "$cmd" | sed -E 's#(^|[[:space:];&|(=`])/usr/local/bin/aspis[[:space:]]+commit#\1#g')"
  if printf '%s' "$stripped" | grep -qE "$aspis_pattern"; then
    block "only the installed proctor may commit: /usr/local/bin/aspis commit. A binary built in a writable tree is not a proctor."
  fi
fi

go_run_pattern="${lead}"'go[[:space:]]+run[[:space:]]'"${rest}"'[[:space:]]commit'"${term}"
if printf '%s' "$cmd" | grep -qE "$go_run_pattern"; then
  block "the proctor is not run from source. Use /usr/local/bin/aspis commit."
fi

exit 0
