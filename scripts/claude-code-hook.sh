#!/usr/bin/env bash
# Claude Code PreToolUse hook: the commit path is the installed proctor, and nothing else.
#
# A commit goes out under a human's identity. The agent may stage, diff, and write the message, but the
# only way it crosses that line is through the installed aspis, which commits only when the rules pass
# and never without a sign-off.
#
# This hook is an allowlist. It normalizes the command text the way the shell would, splits it into the
# simple commands the shell would run, and judges every one of them. A git invocation anywhere in a
# simple command, by any path, through any wrapper, names one verb, and that verb is allowed only if it
# is on the list of reads and staging operations below; a verb not on the list is refused, whatever it
# is, including verbs git has not grown yet. A few listed verbs carry their own allowed flags, since
# branch, checkout, switch, restore, config, remote, worktree, and reflog each read with some flags and
# write with others. Global git options are refused outright: -c and --config-env define configuration
# inline, where an alias stands in for any verb, and the rest redirect the repository. The proctor may
# commit only as /usr/local/bin/aspis; any other aspis, and the proctor run from source, may check,
# list rules, and verify, and nothing more.
#
# The normalization: a backslash-newline continuation is removed, since the shell joins the fragments
# into one word; quotes and backslashes are removed, since the shell removes them before the command
# runs; ${IFS} is a space; redirections are word gaps; and every separator, pipe, subshell, brace group,
# and command substitution boundary ends a simple command, so each is judged on its own.
#
# A command word the hook cannot read is refused on principle: a word that begins with $ is a program
# chosen at run time, and eval runs text the hook never saw.
#
# What this hook cannot see, and does not claim to: an alias or shell function defined earlier, a git
# alias already written into a configuration file, a script run by its own name, a here-document fed to
# a shell, or a program that commits on the agent's behalf. The wall is the commit path itself, which
# runs only from the installed, ownership-tested binary, with the identity, the signing key, and the
# keyring pinned by the system configuration, and the key's passphrase, which only the human can supply.
#
# Allowed git verbs:
#   reads      status log diff show rev-parse ls-files ls-tree cat-file describe for-each-ref blame
#              grep shortlog rev-list merge-base var interpret-trailers check-ignore name-rev
#              count-objects diff-tree diff-index ls-remote show-ref cherry range-diff whatchanged
#              annotate help version
#   staging    add rm mv apply stash, restore only with --staged, reset only to HEAD or to paths
#   movement   fetch clone init, checkout and switch without a flag that creates, forces, or discards,
#              branch as a listing or a test but never a creation, remote without a write subcommand,
#              worktree list, reflog other than expire and delete, config without a value or a write flag
# Everything else is refused, commit and push and every plumbing verb among them. The work tree is
# not in the hook's custody: stash and add and rm all disturb uncommitted work, and none of them
# records history or names who did.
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

# Normalize as the shell would.
cmd="${cmd//$'\\\n'/}"
cmd="${cmd//$'\r'/ }"
cmd="${cmd//\"/}"
cmd="${cmd//\'/}"
cmd="${cmd//\\/}"
cmd="${cmd//'${IFS}'/ }"
cmd="${cmd//'$IFS'/ }"
cmd="${cmd//>/ }"
cmd="${cmd//</ }"
# Every boundary between simple commands becomes a line break.
for sep in '&&' '||' ';' '|' '&' '$(' '`' '(' ')' '{' '}'; do
  cmd="${cmd//"$sep"/$'\n'}"
done

allowed_verbs=" status log diff show rev-parse ls-files ls-tree cat-file describe for-each-ref blame grep shortlog rev-list merge-base var interpret-trailers check-ignore name-rev count-objects diff-tree diff-index ls-remote show-ref cherry range-diff whatchanged annotate help version --version --help add rm mv apply restore reset stash fetch clone init checkout switch branch remote worktree reflog config "

listed() {
  case "$1" in *" $2 "*) return 0 ;; esac
  return 1
}

# judge_git takes the tokens after the word git and refuses anything but an allowed verb with allowed flags.
judge_git() {
  local verb=""
  while [ $# -gt 0 ]; do
    case "$1" in
      -C) shift 2 || return 0; continue ;;
      -C*|--no-pager) shift; continue ;;
      --version|--help) verb="$1"; shift; break ;;
      -*) block "git global option $1 is refused: configuration and repository redirection belong to the human." ;;
      *) verb="$1"; shift; break ;;
    esac
  done
  [ -n "$verb" ] || return 0
  listed "$allowed_verbs" "$verb" || block "git $verb is not an allowed verb. Recording, publishing, or moving history is human-only; prepare the change and hand it off, or commit through /usr/local/bin/aspis commit."
  case "$verb" in
    branch)
      # A positional argument is a pattern or a commit under a read flag, and a new branch
      # without one; creation is human-only like the other ref movements.
      local reads=no positional=no
      for a in "$@"; do
        case "$a" in
          --list|--merged|--no-merged|--contains|--no-contains|--points-at) reads=yes ;;
          --all|--remotes|--verbose|--show-current|--sort=*|--format=*|--color|--color=*|--no-color|--column|--column=*|--no-column|--abbrev=*|--no-abbrev) ;;
          -*) printf '%s' "$a" | grep -qE '^-[arvl]+$' || block "git branch $a creates, moves, deletes, or forces a branch, which is human-only."
              case "$a" in *l*) reads=yes ;; esac ;;
          *) positional=yes ;;
        esac
      done
      if [ "$positional" = yes ] && [ "$reads" = no ]; then
        block "git branch <name> creates a branch, which is human-only; list with --list, or test with --contains or --merged."
      fi ;;
    checkout)
      for a in "$@"; do
        case "$a" in
          -|-q|--quiet|-t|--track|--no-track|--detach|--guess|--no-guess|--progress|--no-progress|--recurse-submodules|--no-recurse-submodules) ;;
          --) block "git checkout -- discards work in the tree; unstage with git restore --staged instead." ;;
          -*) block "git checkout $a creates, forces, or discards, which is human-only." ;;
        esac
      done ;;
    switch)
      for a in "$@"; do
        case "$a" in
          -|-q|--quiet|-t|--track|--no-track|--detach|--guess|--no-guess|--progress|--no-progress|--recurse-submodules|--no-recurse-submodules) ;;
          -*) block "git switch $a creates or forces a branch, which is human-only." ;;
        esac
      done ;;
    restore)
      local staged=no
      for a in "$@"; do
        case "$a" in
          -S|--staged) staged=yes ;;
          -W|--worktree) block "git restore --worktree discards work in the tree, which is human-only." ;;
        esac
      done
      [ "$staged" = yes ] || block "git restore without --staged discards work in the tree; unstaging is git restore --staged." ;;
    reset)
      # Without a commit, or with HEAD itself, reset returns the index, or with --hard the tree,
      # to HEAD: the repository as it was. With any other commit, it moves the branch, as
      # update-ref does.
      local target=none
      for a in "$@"; do
        case "$a" in
          --) target=paths ;;
          -*) ;;
          *)
            if [ "$target" = none ]; then
              [ "$a" = HEAD ] || block "git reset to a commit moves the branch, which is human-only; git reset, git reset HEAD, or git reset -- <paths> unstage."
              target=head
            fi ;;
        esac
      done ;;
    remote)
      for a in "$@"; do
        case "$a" in
          add|remove|rm|rename|set-url|set-head|set-branches|prune) block "git remote $a rewrites the repository's remotes, which is human-only." ;;
        esac
      done ;;
    worktree)
      [ "${1:-list}" = list ] || block "git worktree $1 is human-only; only list is allowed." ;;
    reflog)
      # reflog with a ref, or none, shows; only expire and delete write.
      case "${1:-show}" in expire|delete) block "git reflog $1 rewrites the reflog, which is human-only." ;; esac ;;
    config)
      judge_config "$@" ;;
  esac
}

# judge_config allows reads: an explicit get or list, or one key with no value. Anything else writes.
judge_config() {
  local words=0 reads=no first=""
  for a in "$@"; do
    case "$a" in
      --add|--unset|--unset-all|--replace-all|--edit|-e|--remove-section|--rename-section|--fixed-value) block "git config $a writes configuration, which is human-only." ;;
      --get|--get-all|--get-regexp|--get-urlmatch|--list|-l) reads=yes ;;
      -*) ;;
      *) [ -n "$first" ] || first="$a"; words=$((words + 1)) ;;
    esac
  done
  case "$first" in
    set|unset|edit|add|replace-all|unset-all|rename-section|remove-section) block "git config $first writes configuration, which is human-only." ;;
    get|list) reads=yes ;;
  esac
  if [ "$reads" = no ] && [ "$words" -ge 2 ]; then
    block "git config with a value writes configuration, which is human-only."
  fi
}

# Program names that run another command: the command word is the one after them.
wrappers=" env sudo doas nice nohup time command exec xargs busybox "

judge_segment() {
  local -a tok=("$@")
  [ ${#tok[@]} -gt 0 ] || return 0
  local i=0 word
  # An environment the agent shapes is not one git or gpg may read, wherever the assignment stands.
  for word in "${tok[@]}"; do
    case "$word" in
      GIT_*=*|GNUPGHOME=*) block "$word in the environment redirects git or gpg, which is human-only." ;;
    esac
  done
  # Leading assignments precede the command word.
  while [ $i -lt ${#tok[@]} ]; do
    case "${tok[$i]}" in
      [A-Za-z_]*=*) i=$((i + 1)) ;;
      *) break ;;
    esac
  done
  # The command word, through any wrapper.
  while [ $i -lt ${#tok[@]} ]; do
    word="${tok[$i]}"
    if listed "$wrappers" "${word##*/}"; then
      i=$((i + 1))
      while [ $i -lt ${#tok[@]} ]; do
        case "${tok[$i]}" in -*|[A-Za-z_]*=*) i=$((i + 1)) ;; *) break ;; esac
      done
      continue
    fi
    break
  done
  [ $i -lt ${#tok[@]} ] || return 0
  word="${tok[$i]}"
  case "$word" in
    \$*) block "a command word chosen at run time ($word) cannot be read by the hook and is refused." ;;
    eval) block "eval runs text the hook cannot read and is refused." ;;
  esac
  # Every git, aspis, and go run in the simple command, wherever it stands, is judged.
  local j=0
  while [ $j -lt ${#tok[@]} ]; do
    word="${tok[$j]}"
    case "${word##*/}" in
      git) judge_git "${tok[@]:$((j + 1))}" ;;
      aspis)
        if [ "${tok[$((j + 1))]:-}" = commit ] && [ "$word" != /usr/local/bin/aspis ]; then
          block "only the installed proctor may commit: /usr/local/bin/aspis commit. A binary built in a writable tree is not a proctor."
        fi ;;
      go)
        if [ "${tok[$((j + 1))]:-}" = run ]; then
          local k
          for k in "${tok[@]:$((j + 2))}"; do
            [ "$k" = commit ] && block "the proctor is not run from source. Use /usr/local/bin/aspis commit."
          done
        fi ;;
    esac
    j=$((j + 1))
  done
  return 0
}

# Word splitting is wanted; pathname expansion is not, or a file in the working directory named
# like a flag would be judged in place of the word that was typed.
set -f
while IFS= read -r segment; do
  # shellcheck disable=SC2086 # word splitting is the point: the segment is judged as the shell would split it
  judge_segment $segment
done <<< "$cmd"

exit 0
