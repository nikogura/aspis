#!/usr/bin/env bash
# Claude Code PreToolUse hook: the commit path is the installed proctor, and the gate's own files
# are the human's.
#
# A commit goes out under a human's identity. The agent may stage, diff, and write the message, but the
# only way it crosses that line is through the installed aspis, which commits only when the rules pass
# and never without a sign-off. And the files that decide what the gate accepts, a repository's
# .aspis.yaml and .aspis/ directory and the human's own ~/.aspis.yaml and ~/.aspis/, are not the agent's
# to write: the proctor refuses to commit them and refuses to run with them changed, and this hook
# refuses the write itself. The one exception is the aspis repository, where writing those files is the
# work and the human commits them.
#
# This hook is an allowlist. It splits the command text into the simple commands the shell would run,
# the way the shell reads it: a separator, pipe, subshell, brace group, or substitution boundary ends a
# simple command only where it is unquoted, quotes are removed from what they wrap, a backslash-newline
# joins its fragments, and a here-document's body is text, not commands. Every simple command is judged.
# A git invocation anywhere in one, by any path, through any wrapper, names one verb, and that verb is
# allowed only if it is on the list of reads and staging operations below; a verb not on the list is
# refused, whatever it is, including verbs git has not grown yet. A few listed verbs carry their own
# allowed flags, since branch, checkout, switch, restore, reset, config, remote, worktree, and reflog each
# read with some flags and write with others. Global git options are refused outright: -c and
# --config-env define configuration inline, where an alias stands in for any verb, and the rest redirect
# the repository. The proctor may commit only as /usr/local/bin/aspis; any other aspis, and the proctor
# run from source, may check, list rules, and verify, and nothing more.
#
# A command word the hook cannot read is refused on principle: a word that begins with $ is a program
# chosen at run time, and eval runs text the hook never saw.
#
# Gate files are judged by the word that names them. A gate file is written when a redirection targets
# it, when a program that is not a known reader names it, when git rm or git mv names it, when an
# assignment holds it for a later command, or when xargs carries it into a program that is not a reader.
# A reader is known by its bare name or its system path, not by a basename the agent can give a script;
# aspis is a reader only as the installed binary or the tree's own build. A reader given a flag that makes
# it write, or a sed or awk program that names a gate file, is not a reader. A gate file named in a form the
# hook cannot resolve, another user's tilde, a variable, a glob, a brace expansion, or a path with
# punctuation glued to it, is refused outright rather than guessed at. A cd earlier in the command moves
# the directory later relative words resolve against, and git -C names the directory its own words do.
#
# What this hook cannot see, and does not claim to: an alias or shell function defined earlier, a git
# alias already written into a configuration file, a script run by its own name, a write the command does
# not name (a patch applied with git apply, a program writing where its arguments do not say), or a
# program that commits on the agent's behalf. The wall is the commit path itself, which runs only from
# the installed, ownership-tested binary, with the identity, the signing key, and the keyring pinned by
# the system configuration, and the key's passphrase, which only the human can supply. The standing
# configuration is trusted with nothing a write could weaken, so a write that slips past this hook
# strengthens a judgement, refuses every judgement until the human removes it, or changes nothing.
#
# Allowed git verbs:
#   reads      status log diff show archive rev-parse ls-files ls-tree cat-file describe for-each-ref blame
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
# by root, not ~/.claude, registered for Bash and for the file-writing tools. See README.md, "Guarding
# the Guard".
set -uo pipefail

block() {
  echo "Blocked: $1" >&2
  exit 2
}

# Input that cannot be read is refused, not waved through: a hook that fails open guards nothing.
command -v jq >/dev/null 2>&1 || block "jq is required to read the hook input and is not installed"
input="$(cat)"
tool="$(printf '%s' "$input" | jq -r '.tool_name // empty' 2>/dev/null)" || block "the hook input could not be parsed"
cwd="$(printf '%s' "$input" | jq -r '.cwd // empty' 2>/dev/null)" || block "the hook input could not be parsed"
[ -n "$cwd" ] || cwd="$PWD"
# The human's home as the password database records it, not as HOME says.
home="$(getent passwd "$(id -u)" | cut -d: -f6)"

# aspis_repo reports whether the repository holding dir is the aspis repository itself.
aspis_repo() {
  local top
  top="$(git -C "$1" rev-parse --show-toplevel 2>/dev/null)" || return 1
  [ -f "$top/go.mod" ] && [ "$(head -1 "$top/go.mod")" = "module github.com/nikogura/aspis" ]
}

# gate_token reports whether a word names a gate file anywhere in it, by any spelling, or could
# through a pattern the shell would resolve and the hook cannot.
gate_token() {
  case "$1" in
    *.aspis.yaml*|*.aspis/*|.aspis|*/.aspis|*.aspis.\{*|*.aspis\{*) return 0 ;;
    *.aspi*[\*\?\[]*|*[\*\?\[]*.aspi*|*[\*\?\[]*/.aspi*) return 0 ;;
  esac
  return 1
}

# gate_write judges a write to one word that names a gate file, given the directory relative paths
# resolve against. A word the hook cannot resolve to a path is refused rather than guessed at.
gate_write() {
  local path="$1" base="$2" resolved dir
  case "$path" in
    *[\*\?\[\{]*) block "$path names a gate file through a pattern or an expansion the hook cannot resolve and is refused." ;;
    *=*) path="${path##*=}" ;;
  esac
  case "$path" in
    "~"|"~/"*) path="$home${path#"~"}" ;;
    \$HOME|\$HOME/*) path="$home${path#\$HOME}" ;;
    "~"*|\$*) block "$path names a gate file through an expansion the hook cannot resolve and is refused." ;;
    /*) ;;
    *) path="$base/$path" ;;
  esac
  resolved="$(realpath -m -- "$path")"
  case "$resolved" in
    "$home/.aspis.yaml"|"$home/.aspis"|"$home/.aspis/"*)
      block "$resolved is the human's own aspis configuration and is never written by the agent." ;;
    */.aspis.yaml|*/.aspis|*/.aspis/*)
      dir="$(dirname "$resolved")"
      while [ ! -d "$dir" ] && [ "$dir" != / ]; do dir="$(dirname "$dir")"; done
      aspis_repo "$dir" || block "$resolved is the gate's own configuration and is human-only (INV-009); only the aspis repository's copy is the agent's to write." ;;
    *) block "$1 names a gate file in a form the hook cannot resolve to one and is refused." ;;
  esac
  return 0
}

# The file tools name their target directly.
case "$tool" in
  Edit|Write|MultiEdit|NotebookEdit)
    target="$(printf '%s' "$input" | jq -r '.tool_input.file_path // .tool_input.notebook_path // empty' 2>/dev/null)" || block "the hook input could not be parsed"
    [ -n "$target" ] || exit 0
    gate_token "$target" && gate_write "$target" "$cwd"
    exit 0 ;;
esac

cmd="$(printf '%s' "$input" | jq -r '.tool_input.command // empty' 2>/dev/null)" || block "the hook input could not be parsed"

# Nothing to guard if there is no shell command (non-Bash tools).
[ -n "$cmd" ] || exit 0

cmd="${cmd//$'\r'/}"
cmd="${cmd//'${IFS}'/ }"
cmd="${cmd//'$IFS'/ }"

# split reads the command one character at a time, as the shell does, and writes one simple command per
# line to the segments array: quotes removed from what they wrapped, a backslash-newline dropped, a
# here-document body skipped, and the text cut at every unquoted separator. Inside double quotes a
# command substitution still begins a new simple command, since the shell runs it there too.
#
# Every segment is also kept in words: the same text with whitespace inside quotes held as a unit
# separator, so a quoted program stays one word. The flat split is what most judgements read, since a
# quoted string can be a command run by another (bash -c, ssh, xargs); the words are read where the
# boundary of one argument decides the judgement, such as the program text of sed or awk.
segments=()
words=()
gwords=()
qsep=$'\x1f'
split() {
  local s="$1" n=${#1} i=0 c nx out="" q="" heredoc="" line_start=1 g=""
  emit() { segments+=("$out"); words+=("$g"); out=""; g=""; }
  while [ $i -lt $n ]; do
    c="${s:$i:1}"
    nx="${s:$((i + 1)):1}"
    if [ -n "$heredoc" ]; then
      # Inside a here-document: skip to the terminator line.
      local rest body
      rest="${s:$i}"
      body="${rest%%$'\n'*}"
      if [ "$body" = "$heredoc" ] || [ "${body#"${body%%[! 	]*}"}" = "$heredoc" ]; then
        heredoc=""
      fi
      i=$((i + ${#body} + 1))
      continue
    fi
    if [ -z "$q" ]; then
      case "$c" in
        \\)
          if [ "$nx" = $'\n' ]; then i=$((i + 2)); continue; fi
          out+="$nx"; g+="$nx"; i=$((i + 2)); continue ;;
        \'|\") q="$c"; i=$((i + 1)); continue ;;
        \`|';'|'|'|'&'|'('|')'|$'\n')
          emit; i=$((i + 1)); continue ;;
        '{')
          # A brace group opens a word of its own; a brace inside a word is an expansion and stays.
          case "$out" in ""|*" ") if [ "$nx" = ' ' ] || [ "$nx" = $'\n' ]; then emit; i=$((i + 1)); continue; fi ;; esac ;;
        '}')
          case "$out" in ""|*" "|*";") emit; i=$((i + 1)); continue ;; esac ;;
        '$')
          if [ "$nx" = '(' ]; then emit; i=$((i + 2)); continue; fi ;;
        '<')
          if [ "$nx" = '<' ]; then
            # A here-document: the word that follows names the terminator; its body is not commands.
            local j=$((i + 2)) w=""
            [ "${s:$j:1}" = '-' ] && j=$((j + 1))
            while [ "${s:$j:1}" = ' ' ]; do j=$((j + 1)); done
            while [ $j -lt $n ]; do
              c="${s:$j:1}"
              case "$c" in ' '|$'\n'|';'|'|'|'&'|')'|'<'|'>') break ;; \'|\") ;; *) w+="$c" ;; esac
              j=$((j + 1))
            done
            heredoc="$w"
            # The rest of this line is still the command; the body begins on the next.
            local rest tail
            rest="${s:$j}"
            tail="${rest%%$'\n'*}"
            out+=" $tail"; g+=" $tail"
            i=$((j + ${#tail} + 1))
            continue
          fi ;;
      esac
      out+="$c"; g+="$c"; i=$((i + 1)); continue
    fi
    # Inside quotes.
    if [ "$c" = "$q" ]; then q=""; i=$((i + 1)); continue; fi
    if [ "$q" = '"' ]; then
      case "$c" in
        \\) out+="$nx"; g+="$nx"; i=$((i + 2)); continue ;;
        \`) emit; i=$((i + 1)); continue ;;
        '$') if [ "$nx" = '(' ]; then emit; i=$((i + 2)); continue; fi ;;
      esac
    fi
    out+="$c"; case "$c" in ' '|$'\t'|$'\n') g+="$qsep" ;; *) g+="$c" ;; esac; i=$((i + 1))
  done
  emit
}
split "$cmd"

allowed_verbs=" status log diff show archive rev-parse ls-files ls-tree cat-file describe for-each-ref blame grep shortlog rev-list merge-base var interpret-trailers check-ignore name-rev count-objects diff-tree diff-index ls-remote show-ref cherry range-diff whatchanged annotate help version --version --help add rm mv apply restore reset stash fetch clone init checkout switch branch remote worktree reflog config "

# Programs that only read the files they are given. Not sort, uniq, or xxd, each of which writes to a
# file named on its command line; sed and find only without their writing flags, judged below.
readers=" cat less more head tail grep rg egrep fgrep diff cmp stat ls wc file jq yq git test [ sha256sum md5sum b2sum cksum od hexdump strings cut awk column nl tr base64 realpath readlink dirname basename echo printf sed find "

listed() {
  case "$1" in *" $2 "*) return 0 ;; esac
  return 1
}

# reader reports whether a command word, with its arguments, only reads. A reader is known by its bare
# name or its system path; a script named cat in a writable directory is not one. aspis reads only as
# the installed binary or the tree's own build.
reader() {
  local word="$1"; shift
  local name="${word##*/}"
  case "$word" in
    /usr/local/bin/aspis|bin/aspis) return 0 ;;
    */*) case "$word" in /usr/bin/*|/bin/*) ;; *) return 1 ;; esac ;;
  esac
  listed "$readers" "$name" || return 1
  local a
  case "$name" in
    sed)
      for a in "$@"; do case "$a" in -i*|--in-place*|-s|-f*|--file*) return 1 ;; esac; done
      script_names_gate sed "$@" && return 1 ;;
    awk)
      for a in "$@"; do case "$a" in -f*|--file*|-i*|--include*) return 1 ;; esac; done
      script_names_gate awk "$@" && return 1 ;;
    find) for a in "$@"; do case "$a" in -delete|-exec|-execdir|-ok|-okdir|-fprint*|-fls) return 1 ;; esac; done ;;
    yq) for a in "$@"; do case "$a" in -i|--inplace|--in-place|-i[a-zA-Z]*) return 1 ;; esac; done ;;
    git) for a in "$@"; do case "$a" in --output|--output=*|-o|-o?*) return 1 ;; esac; done ;;
    rg) for a in "$@"; do case "$a" in --pre|--pre=*) return 1 ;; esac; done ;;
  esac
  return 0
}

# script_names_gate reports whether the program text given to sed or awk names a gate file. Both
# languages write files and run commands from inside the program (sed's w and e, awk's print > and
# system()), so a gate path anywhere in the program is a write, while the same path as a file operand
# is the file being read. The program is every -e value, or for awk -v assignments too, and otherwise
# the first operand.
script_names_gate() {
  local lang="$1"; shift
  local explicit=no next=no a k
  # Read the arguments as words when the segment has them, so a quoted program is one argument.
  for k in "${!gwords[@]}"; do
    if [ "${gwords[$k]##*/}" = "$lang" ]; then set -- "${gwords[@]:$((k + 1))}"; break; fi
  done
  for a in "$@"; do
    if [ "$next" = yes ]; then
      gate_token "$a" && return 0
      next=no; continue
    fi
    case "$a" in
      -e|--expression|-v|--assign) explicit=yes; next=yes ;;
      -e?*|--expression=*|-v?*|--assign=*) explicit=yes; gate_token "$a" && return 0 ;;
    esac
  done
  [ "$lang" = awk ] && explicit=no
  [ "$explicit" = yes ] && return 1
  next=no
  for a in "$@"; do
    if [ "$next" = yes ]; then next=no; continue; fi
    case "$a" in
      -e|--expression|-v|--assign|-F|-l|--line-length) next=yes ;;
      -*) ;;
      *) gate_token "$a" && return 0; return 1 ;;
    esac
  done
  return 1
}

# judge_git takes the directory git runs in and the tokens after the word git, and refuses anything but
# an allowed verb with allowed flags.
judge_git() {
  local base="$1"; shift
  local verb=""
  while [ $# -gt 0 ]; do
    case "$1" in
      -C) base="$(realpath -m -- "${2:-$base}" 2>/dev/null || printf '%s' "$base")"; shift 2 || return 0; continue ;;
      -C*) base="$(realpath -m -- "${1#-C}")"; shift; continue ;;
      --no-pager) shift; continue ;;
      --version|--help) verb="$1"; shift; break ;;
      -*) block "git global option $1 is refused: configuration and repository redirection belong to the human." ;;
      *) verb="$1"; shift; break ;;
    esac
  done
  [ -n "$verb" ] || return 0
  listed "$allowed_verbs" "$verb" || block "git $verb is not an allowed verb. Recording, publishing, or moving history is human-only; prepare the change and hand it off, or commit through /usr/local/bin/aspis commit."
  # Staging verbs that rewrite the work tree are writes to any gate file they name.
  case "$verb" in
    rm|mv)
      for a in "$@"; do
        gate_token "$a" && gate_write "$a" "$base"
      done ;;
  esac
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
wrappers=" env sudo doas nice nohup time command exec busybox "

# The directory relative words resolve against; a cd in an earlier simple command moves it.
base="$cwd"
# Whether some simple command hands its input words to a program that writes: then a gate file named
# anywhere in the command is a write.
carried=no

# redirect_targets prints the words a simple command redirects into.
redirect_targets() {
  printf '%s' "$1" | grep -oE '[0-9]*>>?[[:space:]]*[^[:space:]>&|;]+|&>>?[[:space:]]*[^[:space:]>&|;]+' | sed -E 's/^[0-9]*&?>>?[[:space:]]*//'
}

# command_word prints the index of the command word of a token list, past leading assignments and
# wrappers, or nothing when there is none.
command_word() {
  local -a tok=("$@")
  local i=0 word
  while [ $i -lt ${#tok[@]} ]; do
    case "${tok[$i]}" in [A-Za-z_]*=*) i=$((i + 1)) ;; *) break ;; esac
  done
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
  [ $i -lt ${#tok[@]} ] && printf '%s' "$i"
}

# First pass: does any simple command carry words into a writer through xargs?
for segment in "${segments[@]}"; do
  seg="${segment//>/ }"; seg="${seg//</ }"
  # shellcheck disable=SC2086 # word splitting is the point
  set -f; set -- $seg; set +f
  [ $# -gt 0 ] || continue
  idx="$(command_word "$@")"
  [ -n "$idx" ] || continue
  if [ "${!idx//*\//}" = xargs ] || [ "${*:$((idx + 1)):1}" = xargs ]; then
    shift $((idx + 1))
    while [ $# -gt 0 ]; do case "$1" in -*|'{}') shift ;; *) break ;; esac; done
    [ $# -gt 0 ] && ! reader "$@" && carried=yes
  fi
done

judge_segment() {
  local raw="$1" grouped="${2:-}"
  local -a tok
  local seg="${raw//>/ }"; seg="${seg//</ }"
  # shellcheck disable=SC2086 # word splitting is the point: the segment is judged as the shell would split it
  set -f; tok=($seg); set +f
  # The same segment in words, each quoted argument one word with its whitespace restored.
  gwords=()
  local gw
  set -f
  # shellcheck disable=SC2086 # word splitting is the point: quoted whitespace is held as qsep
  for gw in $grouped; do gwords+=("${gw//$qsep/ }"); done
  set +f
  [ ${#tok[@]} -gt 0 ] || return 0
  local word
  # An environment the agent shapes is not one git or gpg may read, wherever the assignment stands, and
  # an assignment that holds a gate file is a write waiting for its command.
  for word in "${tok[@]}"; do
    case "$word" in
      GIT_*=*|GNUPGHOME=*) block "$word in the environment redirects git or gpg, which is human-only." ;;
      [A-Za-z_]*=*) gate_token "${word#*=}" && gate_write "${word#*=}" "$base" ;;
    esac
  done
  # Redirection targets are written whatever the program.
  local t
  while IFS= read -r t; do
    [ -n "$t" ] && gate_token "$t" && gate_write "$t" "$base"
  done < <(redirect_targets "$raw")
  local idx
  idx="$(command_word "${tok[@]}")"
  [ -n "$idx" ] || return 0
  word="${tok[$idx]}"
  case "$word" in
    \$*) block "a command word chosen at run time ($word) cannot be read by the hook and is refused." ;;
    eval) block "eval runs text the hook cannot read and is refused." ;;
    cd)
      local dir="${tok[$((idx + 1))]:-$home}"
      case "$dir" in "~"|"~/"*) dir="$home${dir#"~"}" ;; /*) ;; *) dir="$base/$dir" ;; esac
      base="$(realpath -m -- "$dir")"
      return 0 ;;
    printf)
      # printf writes only to standard output unless -v names a variable to hold its result.
      for t in "${tok[@]:$((idx + 1))}"; do
        case "$t" in
          -v*) for t in "${tok[@]:$((idx + 1))}"; do gate_token "$t" && gate_write "$t" "$base"; done; break ;;
          --) break ;;
          -*) ;;
          *) break ;;
        esac
      done ;;
    export|declare|local|readonly|typeset)
      for t in "${tok[@]:$((idx + 1))}"; do gate_token "$t" && gate_write "$t" "$base"; done ;;
  esac
  # A gate file named by a program that is not a reader, or carried into one, is a write.
  local j=0
  if [ "$carried" = yes ] || ! reader "${tok[@]:$idx}"; then
    while [ $j -lt ${#tok[@]} ]; do
      gate_token "${tok[$j]}" && gate_write "${tok[$j]}" "$base"
      j=$((j + 1))
    done
  fi
  # Every git, aspis, and go run in the simple command, wherever it stands, is judged.
  j=0
  while [ $j -lt ${#tok[@]} ]; do
    word="${tok[$j]}"
    case "${word##*/}" in
      git) judge_git "$base" "${tok[@]:$((j + 1))}" ;;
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

for n in "${!segments[@]}"; do
  judge_segment "${segments[$n]}" "${words[$n]}"
done

exit 0
