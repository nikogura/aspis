#!/usr/bin/env bash
# Exercises the Claude Code hook with the commands it must block and the ones it must allow.
# Run by make test.
set -uo pipefail

hook="$(dirname "$0")/claude-code-hook.sh"
fail=0

expect() {
  local want="$1" cmd="$2" got
  printf '{"tool_input":{"command":%s}}' "$(printf '%s' "$cmd" | jq -Rs .)" | bash "$hook" >/dev/null 2>&1
  got=$?
  if [ "$got" != "$want" ]; then
    echo "FAIL: expected exit $want for: $cmd (got $got)"
    fail=1
  fi
}

# expect_raw feeds the hook input as given, for the shapes the harness itself does not produce.
expect_raw() {
  local want="$1" raw="$2" got
  printf '%s' "$raw" | bash "$hook" >/dev/null 2>&1
  got=$?
  if [ "$got" != "$want" ]; then
    echo "FAIL: expected exit $want for raw input: $raw (got $got)"
    fail=1
  fi
}

# Blocked.
expect 2 'git commit -s -F msg.txt'
expect 2 'git -C /tmp/x commit -m x'
expect 2 'git -c user.name=x commit'
expect 2 'cd repo && git push origin main'
expect 2 'bin/aspis commit -F msg.txt'
expect 2 './aspis commit -F msg.txt'
expect 2 '/home/me/go/bin/aspis commit -F msg.txt'
expect 2 'aspis commit -F msg.txt'
expect 2 'PATH=./bin aspis commit -F msg.txt'
expect 2 '/usr/local/bin/aspis check && bin/aspis commit -F msg.txt'
expect 2 'go run . commit -F msg.txt'
expect 2 'go run github.com/nikogura/aspis commit -F msg.txt'

# Disguises.
expect 2 '\git commit -m x'
expect 2 "'git' commit -m x"
expect 2 '"git" commit -m x'
expect 2 '/usr/bin/git commit -m x'
expect 2 '/usr/bin/git push'
expect 2 '/opt/homebrew/bin/git -C repo commit -m x'
expect 2 'git --git-dir=.git commit -m x'
expect 2 'git --work-tree=/tmp/x --git-dir=/tmp/x/.git commit -m x'
expect 2 'git -c commit.gpgsign=false commit -m x'
expect 2 'sh -c "git commit -m x"'
expect 2 "bash -c 'cd repo && git push'"
expect 2 'env GIT_DIR=.git git commit -m x'
expect 2 'X=1 git push --force'
expect 2 'sh -c "bin/aspis commit -F msg.txt"'
expect 2 'sh -c "aspis commit -F msg.txt"'

# Quoting anywhere: around the subcommand, a flag value, inside a word, around the program.
expect 2 'git "commit" -m x'
expect 2 "git 'push'"
expect 2 'git --git-dir=".git" commit -m x'
expect 2 "git -C '/tmp/x' commit -m x"
expect 2 'git -c "user.name=x y" commit'
expect 2 'git com"mit" -m x'
expect 2 'g"it" push'
expect 2 'gi\t push'
expect 2 '"bin/aspis" commit -F msg.txt'
expect 2 "'./aspis' commit -F msg.txt"
expect 2 'bin/aspis "commit" -F msg.txt'
expect 2 'go run . "commit" -F msg.txt'

# Terminators other than whitespace: a pipe, a redirection, a closing parenthesis, a backtick.
expect 2 'git push|cat'
expect 2 'git push>/dev/null'
expect 2 'git push</dev/null'
expect 2 '(git push)'
expect 2 '(git commit -m x)'
expect 2 '`git push`'
expect 2 'git push`:`'
expect 2 'echo `git push`'
expect 2 'bin/aspis commit|tee log'
expect 2 'bin/aspis commit>out'
expect 2 'go run . commit>out'
expect 2 'go run . commit|cat'

# The word gap spelled as a variable.
expect 2 'git${IFS}push'
expect 2 'git$IFS commit -m x'

# Commands split across lines: a continuation between words, a continuation inside a word, a line break.
expect 2 $'cd repo \\\n  && git push'
expect 2 $'git \\\n  commit -m x'
expect 2 $'git commi\\\nt -m x'
expect 2 $'git pu\\\nsh'
expect 2 $'bin/aspis com\\\nmit -F msg.txt'
expect 2 $'git status\ngit push'
expect 2 $'echo start\nbin/aspis commit -F msg.txt'
expect 2 $'go run . \\\n  commit -F msg.txt'

# Plumbing and porcelain that record or publish history without commit or push.
expect 2 'git commit-tree abc123 -p def456'
expect 2 'echo msg | git commit-tree abc123'
expect 2 'git update-ref HEAD abc123'
expect 2 'git update-ref refs/heads/main abc123 def456'
expect 2 'git hash-object -w -tcommit --stdin'
expect 2 'git hash-object -w file'
expect 2 'git mktag < tag.txt'
expect 2 'git fast-import < stream'
expect 2 'git send-pack origin main'
expect 2 'git merge feature'
expect 2 'git merge --no-ff feature'
expect 2 'git rebase main'
expect 2 'git rebase -i HEAD~3'
expect 2 'git cherry-pick abc123'
expect 2 'git revert HEAD'
expect 2 'git am patch.mbox'
expect 2 'git pull'
expect 2 'git pull --rebase origin main'

# Moving or rewriting refs by other names.
expect 2 'git reset --hard abc123'
expect 2 'git reset --soft HEAD~1'
expect 2 'git reset -- file.txt'
expect 2 'git symbolic-ref HEAD refs/heads/other'
expect 2 'git replace abc123 def456'
expect 2 'git filter-branch --env-filter x'
expect 2 'git tag v1.0.0'
expect 2 'git tag -l'
expect 2 'git notes add -m x'
expect 2 'git branch -f main abc123'
expect 2 'git branch -D feature'
expect 2 'git branch -d feature'
expect 2 'git branch -m old new'
expect 2 'git branch --force main abc123'
expect 2 'git checkout -B main abc123'
expect 2 'git checkout -b feature'
expect 2 'git checkout -f main'
expect 2 'git checkout --orphan fresh'
expect 2 'git switch -c feature'
expect 2 'git switch -C main abc123'
expect 2 'git switch --force main'

# Aliases and injected configuration.
expect 2 'git -c alias.ci=commit ci -m hi'
expect 2 'git -calias.p=push p'
expect 2 'git -c alias.x="commit -m hi" x'
expect 2 "GIT_CONFIG_PARAMETERS=\"'alias.x=commit'\" git x"
expect 2 'GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.x GIT_CONFIG_VALUE_0=commit git x'
expect 2 'git --config-env=alias.x=VAR x'
expect 2 'git config user.name Impostor'
expect 2 'git config alias.ci commit'
expect 2 'git config --global user.email x@y'
expect 2 'git config --add remote.origin.url x'
expect 2 'git config --unset commit.gpgsign'
expect 2 'git config --replace-all a.b c'
expect 2 'git config --edit'
expect 2 'git config -e'
expect 2 'git config --remove-section alias'
expect 2 'git config --rename-section a b'

# Input the hook cannot read is refused; input with no command is not the hook's business.
expect_raw 2 'not json at all'
expect_raw 0 '{"tool_name":"Read","tool_input":{"file_path":"x"}}'
expect_raw 0 '{"tool_input":{}}'

# Over-blocking the hook accepts: a verb as a bare argument anywhere on a git command line.
expect 2 'git log --grep="git push"'
expect 2 'git log --grep commit'

# Allowed.
expect 0 '/usr/local/bin/aspis commit -F msg.txt'
expect 0 '/usr/local/bin/aspis check --message msg.txt && /usr/local/bin/aspis commit -F msg.txt'
expect 0 'sh -c "/usr/local/bin/aspis commit -F msg.txt"'
expect 0 '/usr/local/bin/aspis commit -F msg.txt|tee log'
expect 0 $'/usr/local/bin/aspis check \\\n  && /usr/local/bin/aspis commit -F msg.txt'
expect 0 'git status'
expect 0 'git status --short'
expect 0 $'git status\ngit log --oneline'
expect 0 'git log --grep=commit'
expect 0 'git log --grep="landed the change"'
expect 0 'git log -1 --format=%h'
expect 0 'git config push.default'
expect 0 'git config --get commit.gpgsign'
expect 0 'git config --get-all user.name'
expect 0 'git config --list'
expect 0 'git config -l'
expect 0 'git config --show-origin --get user.name'
expect 0 'git config --show-scope --get-all user.name'
expect 0 'git -c core.pager=cat log -1'
expect 0 'git -c core.pager=cat diff'
expect 0 'git diff --cached --name-status'
expect 0 'git rev-parse HEAD'
expect 0 'git show HEAD:README.md'
expect 0 'git fetch origin'
expect 0 'git add -A'
expect 0 'git restore --staged file.txt'
expect 0 'git stash list'
expect 0 'git ls-files --others'
expect 0 'git branch --show-current'
expect 0 'git branch -a'
expect 0 'git branch -r'
expect 0 'git branch -v'
expect 0 'git checkout main'
expect 0 'git checkout -- file.txt'
expect 0 'git switch main'
expect 0 'git switch -'
expect 0 'git describe --tags'
expect 0 'git for-each-ref refs/tags'
expect 0 'bin/aspis check'
expect 0 'bin/aspis rules list'
expect 0 'go run . check'
expect 0 'echo "the commit landed"'
expect 0 'grep -n commit pkg/repo/commit.go'

if [ "$fail" = 0 ]; then
  echo "hook: all cases pass"
fi
exit "$fail"
