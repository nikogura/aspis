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
# path, followed anywhere on the same command by a verb that records, publishes, or moves history as a
# bare word; aspis, by any path but the installed one, followed by commit; or go run followed by commit. A
# match ends at whitespace, the end of the text, or a shell metacharacter: a separator, a pipe, a
# redirection, a closing parenthesis, or a backtick.
#
# It errs toward blocking. A git command line that carries one of the verbs as a bare argument, such as
# a log search for the word, is refused too; that cost is accepted, and the search works with the word
# attached to its flag by an equals sign. An inline alias definition is refused outright, since an alias
# is a verb under another name and there is no read-only use for defining one on the command line.
#
# What this hook cannot see, and does not claim to: a command word assembled from a variable or an
# expansion, an alias or shell function defined earlier, a git alias already written into a configuration
# file, a script run by its own name, eval over a constructed string, a here-document fed to a shell, or
# a program that commits on the agent's behalf. The wall is the commit path itself, which runs only from
# the installed, ownership-tested binary, with the identity, the signing key, and the keyring pinned by
# the system configuration, and the key's passphrase, which only the human can supply.
#
# Blocked:
#   git commit, git push                            (recording and publishing)
#   git commit-tree, git update-ref, git hash-object, git mktag, git fast-import, git send-pack
#                                                   (the plumbing that writes objects or refs without porcelain)
#   git merge, git rebase, git cherry-pick, git revert, git am, git pull
#                                                   (porcelain that records commits other than commit)
#   git reset, git symbolic-ref, git replace, git filter-branch, git tag, git notes
#                                                   (porcelain that moves or rewrites refs; unstage with git restore --staged)
#   git branch, git checkout, git switch with a flag that creates, moves, deletes, or forces
#   git config with a value, or --add, --unset, --replace-all, --edit, or a section rename
#                                                   (writing configuration, where an alias could be defined)
#   git -c alias.*, --config-env, GIT_CONFIG_PARAMETERS, GIT_CONFIG_COUNT
#                                                   (defining an alias or injecting configuration inline)
#   <anything>/aspis commit                         (a binary built in a tree the agent can write)
#   aspis commit                                    (resolved through PATH, which the agent can shape)
#   go run ... commit                               (the proctor run from source)
# Allowed:
#   /usr/local/bin/aspis commit                     (root-owned, mode 0755; aspis also verifies this itself)
#
# Install this file where the agent cannot rewrite it: managed settings under /etc/claude-code, owned
# by root, not ~/.claude. See README.md, "Guarding the Guard".
set -uo pipefail

block() {
  echo "Blocked: $1" >&2
  exit 2
}

# Input that cannot be read is refused, not waved through: a hook that fails open guards nothing.
command -v jq >/dev/null 2>&1 || block "jq is required to read the hook input and is not installed"
input="$(cat)"
cmd="$(printf '%s' "$input" | jq -r '.tool_input.command // empty' 2>/dev/null)" || block "the hook input could not be parsed"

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

# Where a command word may begin, and where a word ends.
lead='(^|[[:space:];&|(=`])'
term='([[:space:]]|$|[;&|<>)`])'
# The rest of one command: anything up to a separator.
rest='[^;&|`]*'
path_prefix='([^[:space:];&|(=`]*/)?'
git_word="${lead}${path_prefix}git[[:space:]]+"

# Configuration injected on the command line or in the environment, where an alias can be defined.
if printf '%s' "$cmd" | grep -qE -- "(${git_word}(${rest}[[:space:]])?-c[[:space:]]*alias\.|${git_word}${rest}--config-env|(^|[[:space:];&|(])GIT_CONFIG_(PARAMETERS|COUNT|KEY_[0-9]+)=)"; then
  block "inline git configuration can define an alias for a refused verb and is refused itself."
fi

# git, by any path, with a verb that records, publishes, or moves history as a bare word anywhere on the same command.
verbs='(commit|push|commit-tree|update-ref|hash-object|mktag|fast-import|send-pack|merge|rebase|cherry-pick|revert|am|pull|reset|symbolic-ref|replace|filter-branch|tag|notes)'
if printf '%s' "$cmd" | grep -qE "${git_word}(${rest}[[:space:]])?${verbs}${term}"; then
  block "recording, publishing, or moving history is human-only. Prepare the change and hand it off, or commit through /usr/local/bin/aspis commit."
fi

# branch, checkout, and switch move refs only with a flag that creates, moves, deletes, or forces.
ref_flag='(-[[:alnum:]]*[bBcCdDfFmM][[:alnum:]]*|--force|--orphan|--move|--delete|--copy)'
if printf '%s' "$cmd" | grep -qE "${git_word}(${rest}[[:space:]])?(branch|checkout|switch)[[:space:]]+(${rest}[[:space:]])?${ref_flag}${term}"; then
  block "creating, moving, deleting, or forcing a branch is human-only."
fi

# config is read-only with one key and no value; anything else writes, and a write can define an alias.
if printf '%s' "$cmd" | grep -qE "${git_word}(${rest}[[:space:]])?config${term}"; then
  tail="$(printf '%s' "$cmd" | sed -E "s#^.*${git_word}(${rest}[[:space:]])?config##; s#[;&|\`].*\$##")"
  if printf '%s' "$tail" | grep -qE -- '(^|[[:space:]])(--add|--unset|--unset-all|--replace-all|--edit|-e|--remove-section|--rename-section)([[:space:]]|$)'; then
    block "writing git configuration is human-only."
  fi
  words=0
  for w in $tail; do
    case "$w" in
      -*) ;;
      *) words=$((words + 1)) ;;
    esac
  done
  if [ "$words" -ge 2 ] && ! printf '%s' "$tail" | grep -qE -- '(^|[[:space:]])(--get|--get-all|--get-regexp|--get-urlmatch)([[:space:]]|$)'; then
    block "writing git configuration is human-only."
  fi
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
