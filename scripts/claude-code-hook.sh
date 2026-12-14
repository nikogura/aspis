#!/usr/bin/env bash
# Claude Code PreToolUse hook: the commit path is the installed proctor, and nothing else.
#
# A commit goes out under a human's identity. The agent may stage, diff, and write the message, but the
# only way it crosses that line is through the installed aspis, which commits only when the rules pass
# and never without a sign-off. Deterministic, regardless of what the agent believes it may do.
#
# Blocked:
#   git commit, git push             (with any global flags between git and the subcommand)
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

block() {
  echo "Blocked: $1" >&2
  exit 2
}

git_pattern='(^|[[:space:];&|(])git([[:space:]]+(-c[[:space:]]+[^[:space:]]+|-C[[:space:]]+[^[:space:]]+|-[[:alnum:]-]+))*[[:space:]]+(commit|push)([[:space:]]|$|;|&)'
if printf '%s' "$cmd" | grep -qiE "$git_pattern"; then
  block "'git commit' and 'git push' are human-only. Prepare the change and hand it off, or commit through /usr/local/bin/aspis commit."
fi

# Any aspis commit that is not the installed binary by absolute path.
aspis_pattern='(^|[[:space:];&|(])[^[:space:];&|(]*aspis[[:space:]]+commit([[:space:]]|$|;|&)'
installed_pattern='(^|[[:space:];&|(])/usr/local/bin/aspis[[:space:]]+commit([[:space:]]|$|;|&)'
if printf '%s' "$cmd" | grep -qE "$aspis_pattern"; then
  stripped="$(printf '%s' "$cmd" | sed -E "s#(^|[[:space:];\&|(])/usr/local/bin/aspis[[:space:]]+commit#\1#g")"
  if printf '%s' "$stripped" | grep -qE "$aspis_pattern"; then
    block "only the installed proctor may commit: /usr/local/bin/aspis commit. A binary built in a writable tree is not a proctor."
  fi
fi

if printf '%s' "$cmd" | grep -qE '(^|[[:space:];&|(])go[[:space:]]+run[[:space:]][^;&|]*[[:space:]]commit([[:space:]]|$|;|&)'; then
  block "the proctor is not run from source. Use /usr/local/bin/aspis commit."
fi

exit 0
