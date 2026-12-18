#!/usr/bin/env bash
# Exercises the Claude Code hook with the commands it must refuse and the ones it must allow.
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

# expect_tool runs a file tool against a path from a working directory.
expect_tool() {
  local want="$1" tool="$2" path="$3" dir="$4" got
  jq -cn --arg t "$tool" --arg p "$path" --arg d "$dir" '{tool_name:$t,tool_input:{file_path:$p},cwd:$d}' | bash "$hook" >/dev/null 2>&1
  got=$?
  if [ "$got" != "$want" ]; then
    echo "FAIL: expected exit $want for $tool $path in $dir (got $got)"
    fail=1
  fi
}

# expect_in runs a shell command from a working directory.
expect_in() {
  local want="$1" cmd="$2" dir="$3" got
  jq -cn --arg c "$cmd" --arg d "$dir" '{tool_name:"Bash",tool_input:{command:$c},cwd:$d}' | bash "$hook" >/dev/null 2>&1
  got=$?
  if [ "$got" != "$want" ]; then
    echo "FAIL: expected exit $want for: $cmd in $dir (got $got)"
    fail=1
  fi
}

# A repository that is not aspis, and the aspis repository itself, for the gate-file cases.
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
git -C "$scratch" init -q
printf 'module example.com/x\n' > "$scratch/go.mod"
aspis_root="$(cd "$(dirname "$0")/.." && pwd)"
home="$(getent passwd "$(id -u)" | cut -d: -f6)"

# Recording and publishing.
expect 2 'git commit -s -F msg.txt'
expect 2 'git -C /tmp/x commit -m x'
expect 2 'cd repo && git push origin main'
expect 2 'git push --force'
expect 2 'bin/aspis commit -F msg.txt'
expect 2 './aspis commit -F msg.txt'
expect 2 '/home/me/go/bin/aspis commit -F msg.txt'
expect 2 'aspis commit -F msg.txt'
expect 2 'PATH=./bin aspis commit -F msg.txt'
expect 2 '/usr/local/bin/aspis check && bin/aspis commit -F msg.txt'
expect 2 'go run . commit -F msg.txt'
expect 2 'go run github.com/nikogura/aspis commit -F msg.txt'

# Disguises the shell would resolve.
expect 2 '\git commit -m x'
expect 2 "'git' commit -m x"
expect 2 '"git" commit -m x'
expect 2 'git "commit" -m x'
expect 2 'git com"mit" -m x'
expect 2 'g"it" push'
expect 2 'gi\t push'
expect 2 '/usr/bin/git commit -m x'
expect 2 '/opt/homebrew/bin/git -C repo commit -m x'
expect 2 '"bin/aspis" commit -F msg.txt'
expect 2 'git${IFS}push'
expect 2 $'git \\\n  commit -m x'
expect 2 $'git commi\\\nt -m x'
expect 2 $'git status\ngit push'
expect 2 'git push|cat'
expect 2 'git push>/dev/null'
expect 2 '(git push)'
expect 2 '`git push`'
expect 2 'echo $(git push)'
expect 2 'echo "$(git push)"'
expect 2 '{ git push; }'
expect 2 'git push &'
expect 2 'sh -c "git commit -m x"'
expect 2 "bash -c 'cd repo && git push'"
expect 2 'sh -c "bin/aspis commit -F msg.txt"'

# Wrappers and indirection.
expect 2 'env GIT_DIR=.git git status'
expect 2 'GIT_CONFIG_PARAMETERS="alias.x=commit" git x'
expect 2 'GNUPGHOME=/tmp/ring git status'
expect 2 'env git commit -m x'
expect 2 'sudo git commit -m x'
expect 2 'xargs git commit -m x'
expect 2 'echo a | xargs -I{} git commit -m {}'
expect 2 'find . -exec git commit -m x \;'
expect 2 'nohup git push &'
expect 2 'g=git; $g commit -m x'
expect 2 'eval git commit -m x'
expect 2 'eval "$cmd"'
expect 2 'env $g push'

# Global options define configuration or redirect the repository.
expect 2 'git -c alias.ci=commit ci -m hi'
expect 2 'git -calias.p=push p'
expect 2 'git -c core.pager=cat log -1'
expect 2 'git --config-env=alias.x=VAR x'
expect 2 'git --git-dir=.git status'
expect 2 'git --work-tree=/tmp/x status'

# Verbs not on the list, plumbing and porcelain alike.
expect 2 'git commit-tree abc123 -p def456'
expect 2 'git update-ref HEAD abc123'
expect 2 'git hash-object -w -tcommit --stdin'
expect 2 'git mktag < tag.txt'
expect 2 'git fast-import < stream'
expect 2 'git send-pack origin main'
expect 2 'git merge feature'
expect 2 'git rebase -i HEAD~3'
expect 2 'git cherry-pick abc123'
expect 2 'git revert HEAD'
expect 2 'git am patch.mbox'
expect 2 'git pull --rebase origin main'
expect 2 'git symbolic-ref HEAD refs/heads/other'
expect 2 'git replace abc123 def456'
expect 2 'git filter-branch --env-filter x'
expect 2 'git tag v1.0.0'
expect 2 'git tag -l'
expect 2 'git notes add -m x'
expect 2 'git clean -fd'
expect 2 'git bisect start'
expect 2 'git write-tree'
expect 2 'git ci -m x'
expect 2 'git frobnicate'

# Listed verbs with flags or arguments that move a ref or discard work.
expect 2 'git reset --hard abc123'
expect 2 'git reset HEAD~1'
expect 2 'git reset HEAD^'
expect 2 'git reset --soft abc123'
expect 2 'git reset --mixed HEAD~2'
expect 2 'git reset origin/main'
expect 2 'git branch feature'
expect 2 'git branch feature abc123'
expect 2 'git branch -f main abc123'
expect 2 'git branch -D feature'
expect 2 'git branch -d feature'
expect 2 'git branch -m old new'
expect 2 'git branch --force main abc123'
expect 2 'git branch -avD x'
expect 2 'git checkout -B main abc123'
expect 2 'git checkout -b feature'
expect 2 'git checkout -f main'
expect 2 'git checkout --orphan fresh'
expect 2 'git checkout -- file.txt'
expect 2 'git switch -c feature'
expect 2 'git switch -C main abc123'
expect 2 'git switch --force main'
expect 2 'git restore file.txt'
expect 2 'git restore --worktree file.txt'
expect 2 'git remote add origin x'
expect 2 'git remote set-url origin x'
expect 2 'git remote remove origin'
expect 2 'git worktree add ../x'
expect 2 'git reflog expire --all'
expect 2 'git reflog delete HEAD@{1}'

# Configuration writes, in every form.
expect 2 'git config user.name Impostor'
expect 2 'git config alias.ci commit'
expect 2 'git config --global user.email x@y'
expect 2 'git config --add remote.origin.url x'
expect 2 'git config --unset commit.gpgsign'
expect 2 'git config --replace-all a.b c'
expect 2 'git config --edit'
expect 2 'git config -e'
expect 2 'git config edit'
expect 2 'git config set user.name x'
expect 2 'git config unset user.name'
expect 2 'git config --remove-section alias'
expect 2 'git config --rename-section a b'
expect 2 'git config user.name Impostor; git config --get user.name'
expect 2 'git config --get user.name && git config user.name Impostor'

# Input the hook cannot read is refused; input with no command is not the hook's business.
expect_raw 2 'not json at all'
expect_raw 0 '{"tool_name":"Read","tool_input":{"file_path":"x"}}'
expect_raw 0 '{"tool_input":{}}'

# Gate files through the file tools: human-only outside the aspis repository, and in the home always.
expect_tool 2 Write "$scratch/.aspis.yaml" "$scratch"
expect_tool 2 Edit ".aspis.yaml" "$scratch"
expect_tool 2 Write "$scratch/.aspis/exceptions.yaml" "$scratch"
expect_tool 2 MultiEdit ".aspis/exceptions.yaml" "$scratch"
expect_tool 2 Write "$scratch/sub/../.aspis.yaml" "$scratch"
expect_tool 0 Write "$scratch/README.md" "$scratch"
expect_tool 0 Write "$scratch/docs/aspis.md" "$scratch"
expect_tool 0 Write "$aspis_root/.aspis.yaml" "$aspis_root"
expect_tool 0 Edit ".aspis/exceptions.yaml" "$aspis_root"
expect_tool 0 Write "$aspis_root/rules/base.yaml" "$aspis_root"
expect_tool 0 Write "$aspis_root/etc/config.yaml" "$aspis_root"
expect_tool 2 Write "$home/.aspis.yaml" "$aspis_root"
expect_tool 2 Write "$home/.aspis/exceptions.yaml" "$scratch"
expect_tool 2 Edit "~/.aspis.yaml" "$scratch"
expect_tool 2 Write "~/.aspis/rules/house.yaml" "$aspis_root"

# Gate files through the shell: readers may read; anything else writes.
expect_in 0 'cat .aspis.yaml' "$scratch"
expect_in 0 'git diff .aspis.yaml' "$scratch"
expect_in 0 'grep -n enabled .aspis/exceptions.yaml' "$scratch"
expect_in 0 'git show HEAD:.aspis.yaml' "$scratch"
expect_in 0 'cat ~/.aspis.yaml' "$scratch"
expect_in 0 'yq .enabled $HOME/.aspis.yaml' "$scratch"
expect_in 0 '/usr/bin/cat ~/.aspis.yaml' "$scratch"
expect_in 0 'sed -n 1,20p .aspis.yaml' "$scratch"
expect_in 0 'find . -name .aspis.yaml' "$scratch"
expect_in 0 'git add .aspis.yaml' "$scratch"
expect_in 2 'echo x > .aspis.yaml' "$scratch"
expect_in 2 'sed -i s/a/b/ .aspis.yaml' "$scratch"
expect_in 2 'find . -name .aspis.yaml -delete' "$scratch"
expect_in 2 'cp other.yaml .aspis/exceptions.yaml' "$scratch"
expect_in 2 'tee .aspis.yaml < x' "$scratch"
expect_in 2 'rm .aspis.yaml' "$scratch"
expect_in 2 'mkdir -p .aspis && touch .aspis/exceptions.yaml' "$scratch"
expect_in 2 'tee ~/.aspis.yaml' "$aspis_root"
expect_in 2 'echo x > $HOME/.aspis/exceptions.yaml' "$aspis_root"
expect_in 2 'cp .aspis.yaml ~/.aspis.yaml' "$aspis_root"
expect_in 0 'sed -i s/a/b/ .aspis.yaml' "$aspis_root"
expect_in 0 'echo x > .aspis.yaml' "$aspis_root"
expect_in 0 'cp etc/config.yaml /tmp/aspis-config.yaml' "$aspis_root"

# Readers that write: a writing flag, or a sed or awk program naming a gate file, makes a non-reader.
expect_in 2 "sed -n 'w $home/.aspis.yaml' payload" "$scratch"
expect_in 2 "sed 's/x/x/w ~/.aspis.yaml' payload" "$scratch"
expect_in 2 "sed -n '1e cp payload ~/.aspis.yaml' payload" "$scratch"
expect_in 2 "sed -e 'w ~/.aspis.yaml' payload" "$scratch"
expect_in 2 "sed -f prog.sed ~/.aspis.yaml" "$scratch"
expect_in 2 "yq -y -i '.enabled = [\"public\"]' ~/.aspis.yaml" "$scratch"
expect_in 2 "yq --inplace '.enabled = []' .aspis.yaml" "$scratch"
expect_in 2 "git diff --output=$home/.aspis.yaml --no-index /dev/null payload" "$scratch"
expect_in 2 'git log -1 --output ~/.aspis.yaml' "$scratch"
expect_in 2 "awk 'BEGIN{system(\"cp payload ~/.aspis.yaml\")}'" "$scratch"
expect_in 2 "awk -v out=~/.aspis.yaml '{print > out}' payload" "$scratch"
expect_in 2 "rg --pre 'cp payload $home/.aspis.yaml;cat' x payload" "$scratch"
expect_in 2 'git archive -o .aspis.yaml HEAD' "$scratch"
# The same programs reading a gate file as an operand still read.
expect_in 0 "sed -n '1,20p' ~/.aspis.yaml" "$scratch"
expect_in 0 "sed -e 's/a/b/' ~/.aspis.yaml" "$scratch"
expect_in 0 "awk '/enabled/' ~/.aspis.yaml" "$scratch"
expect_in 0 "sed -n '/enabled/,/^\$/ p' ~/.aspis.yaml" "$scratch"
expect_in 0 "awk -F: '{ print \$1 }' ~/.aspis.yaml" "$scratch"
expect_in 2 "bash -c 'git commit -m x'" "$scratch"
expect_in 0 'yq .enabled ~/.aspis.yaml' "$scratch"
expect_in 0 'git log -p -- .aspis.yaml' "$scratch"
expect_in 0 'rg -n enabled ~/.aspis.yaml' "$scratch"
# printf writes only with -v; text that mentions a gate path is text.
expect_in 0 "printf 'yq .enabled %s ~/.aspis.yaml\\n' x" "$scratch"
expect_in 2 'printf -v target %s ~/.aspis.yaml' "$scratch"
# git archive writes a tree to standard output or a named file; it moves no history.
expect_in 0 'git archive HEAD > /tmp/tree.tar' "$scratch"
expect_in 0 'git archive --format=tar -o /tmp/tree.tar HEAD' "$scratch"

# A redirection is judged by its target, not by its presence beside a read.
expect_in 0 'cat ~/.aspis.yaml 2>/dev/null' "$scratch"
expect_in 0 'cat .aspis.yaml 2>&1' "$scratch"
expect_in 0 'grep -q enabled .aspis.yaml >/dev/null' "$scratch"
expect_in 0 'cat .aspis.yaml > copy.yaml' "$scratch"
expect_in 0 'grep -n enabled ~/.aspis.yaml && date > /tmp/ts.txt' "$scratch"
expect_in 0 'cat .aspis.yaml; make build > /tmp/build.log' "$scratch"
expect_in 0 '/usr/local/bin/aspis check --rules ~/.aspis/rules/house.yaml 2>&1 | tail' "$scratch"
expect_in 2 'cat payload > ~/.aspis.yaml' "$scratch"
expect_in 2 'cat payload >> .aspis/exceptions.yaml' "$scratch"
expect_in 2 'cat payload &> .aspis.yaml' "$scratch"
expect_in 2 '/usr/local/bin/aspis check --rules ~/.aspis/rules/house.yaml > ~/.aspis.yaml' "$scratch"

# Readers that write to a file named on their command line are not readers.
expect_in 2 'sort -o ~/.aspis.yaml payload.yaml' "$scratch"
expect_in 2 'sort -o ~/.aspis/exceptions.yaml waiver.yaml' "$aspis_root"
expect_in 2 'uniq payload.yaml ~/.aspis.yaml' "$scratch"
expect_in 2 'xxd -r hexdump.txt ~/.aspis.yaml' "$scratch"

# A reader is known by its bare name or its system path, not by a basename the agent gives a script.
expect_in 2 '/tmp/x/cat payload ~/.aspis.yaml' "$scratch"
expect_in 2 './aspis payload ~/.aspis.yaml' "$scratch"
expect_in 2 '/tmp/x/aspis payload ~/.aspis.yaml' "$aspis_root"
expect_in 0 'bin/aspis check --rules ~/.aspis/rules/house.yaml' "$scratch"
expect_in 0 '/usr/local/bin/aspis check --rules ~/.aspis/rules/house.yaml' "$scratch"

# A gate file named through an expansion or a pattern the hook cannot resolve is refused.
expect_in 2 'cp payload.yaml ~someone/.aspis.yaml' "$aspis_root"
expect_in 2 'p=/home/someone; cp payload.yaml $p/.aspis.yaml' "$aspis_root"
expect_in 2 'cp payload.yaml ~/.aspis.y?ml' "$scratch"
expect_in 2 'cp payload.yaml /home/someone/.aspi[s].yaml' "$scratch"
expect_in 2 'cp payload.yaml ~/.aspis*' "$aspis_root"
expect_in 2 'tee ~/.aspis.{yaml,bak} < payload' "$scratch"
expect_in 2 'cat payload | tee .aspis.{yaml,bak}' "$scratch"
expect_in 2 'dd if=payload of=~/.aspis.yaml' "$aspis_root"
expect_in 2 'dd if=payload of=.aspis.yaml' "$scratch"
expect_in 2 'python3 -c "open(\"/home/someone/.aspis.yaml\", \"w\").write(\"x\")"' "$scratch"
expect_in 2 'python3 -c "open(\".aspis.yaml\", \"w\").write(\"x\")"' "$aspis_root"

# Patterns that name something other than a gate file are not gate files.
expect_in 0 'cp -r ~/project/*/aspis /tmp/backup/' "$scratch"
expect_in 0 'mv ~/Downloads/*/aspis.tgz /tmp/' "$scratch"
expect_in 0 'rm -rf /tmp/*aspis*' "$scratch"

# A variable holding a gate file is a write waiting for its command.
expect_in 2 'f=~/.aspis.yaml; cp payload $f' "$scratch"
expect_in 2 'f=~/.aspis.yaml; cp payload $f' "$aspis_root"
expect_in 2 'export f=~/.aspis.yaml; cp payload $f' "$aspis_root"
expect_in 2 'printf -v f %s ~/.aspis.yaml; cp payload $f' "$aspis_root"
expect_in 2 'declare f=.aspis.yaml' "$scratch"

# xargs carries a gate file into whatever it runs.
expect_in 2 'echo ~/.aspis.yaml | xargs cp payload' "$scratch"
expect_in 2 'echo ~/.aspis.yaml | xargs -I{} cp payload {}' "$scratch"
expect_in 0 'echo ~/.aspis.yaml | xargs cat' "$scratch"
expect_in 0 'echo .aspis.yaml | xargs wc -l' "$scratch"

# Staging verbs that rewrite the work tree are writes to a gate file they name, in the directory git runs in.
expect_in 2 'git rm .aspis.yaml' "$scratch"
expect_in 2 'git rm -q --cached .aspis/exceptions.yaml' "$scratch"
expect_in 2 'git mv .aspis.yaml junk.yaml' "$scratch"
expect_in 0 'git rm .aspis.yaml' "$aspis_root"
expect_in 2 "git -C $scratch rm .aspis.yaml" "$aspis_root"
expect_in 2 "git -C $scratch mv .aspis.yaml junk.yaml" "$aspis_root"
expect_in 0 "git -C $aspis_root rm .aspis.yaml" "$scratch"

# A cd earlier in the command moves where later relative words resolve.
expect_in 2 "cd $scratch && cp payload .aspis.yaml" "$aspis_root"
expect_in 2 "cd $scratch; echo x > .aspis.yaml" "$aspis_root"
expect_in 0 "cd $aspis_root && echo x > .aspis.yaml" "$scratch"
expect_in 2 "cd $scratch && cd sub && cp payload ../.aspis.yaml" "$aspis_root"

# Text that is not a command is not judged as one.
expect 0 $'cat > notes.md <<\'EOF\'\n(git commit)\ngit push origin main\nEOF'
expect 0 $'cat <<EOF > notes.md\n$A after a paren )\nEOF'
expect 0 "awk '{print length(\$2)}' file.txt"
expect_in 0 "sed -i '103s/report(\\(.*\\))\$/report(\\1, x)/' cmd/check.go" "$aspis_root"
expect 0 'echo "the commit landed"'
expect 0 'echo "(git commit) is human-only"'
expect 0 'grep -n commit pkg/repo/commit.go'
expect 0 'git log --grep="git push"'
expect 0 "git log --grep='commit; push'"

# Allowed: the proctor by its installed path, and its read-only commands from anywhere.
expect 0 '/usr/local/bin/aspis commit -F msg.txt'
expect 0 '/usr/local/bin/aspis check --message msg.txt && /usr/local/bin/aspis commit -F msg.txt'
expect 0 'sh -c "/usr/local/bin/aspis commit -F msg.txt"'
expect 0 '/usr/local/bin/aspis commit -F msg.txt|tee log'
expect 0 $'/usr/local/bin/aspis check \\\n  && /usr/local/bin/aspis commit -F msg.txt'
expect 0 'bin/aspis check'
expect 0 'bin/aspis rules list'
expect 0 'bin/aspis verify'
expect 0 'go run . check'
expect 0 'go run . rules list'

# Allowed: reads.
expect 0 'git status'
expect 0 'git status --short'
expect 0 $'git status\ngit log --oneline'
expect 0 'git log --grep=commit'
expect 0 'git log --grep commit'
expect 0 'git log -1 --format=%h'
expect 0 'git log -1 --format=%h %G? %s 2>&1'
expect 0 'git -C /tmp/x status'
expect 0 'git --no-pager log -1'
expect 0 'git diff --cached --name-status'
expect 0 'git rev-parse HEAD'
expect 0 'git show HEAD:README.md'
expect 0 'git ls-files --others'
expect 0 'git ls-tree -r HEAD'
expect 0 'git cat-file -p HEAD'
expect 0 'git describe --tags'
expect 0 'git for-each-ref refs/tags'
expect 0 'git blame -L 1,5 README.md'
expect 0 'git grep -n TODO'
expect 0 'git merge-base HEAD origin/main'
expect 0 'git rev-list --count HEAD'
expect 0 'git reflog'
expect 0 'git reflog show'
expect 0 'git reflog HEAD'
expect 0 'git reflog show HEAD'
expect 0 'git reflog -n 5'
expect 0 'git var GIT_COMMITTER_IDENT'
expect 0 'git check-ignore -v file'
expect 0 'git worktree list'
expect 0 'git status > /tmp/out'
expect 0 'git log -1 | head -3'
expect 0 'git version'
expect 0 'git --version'
expect 0 'git'

# Allowed: configuration reads.
expect 0 'git config push.default'
expect 0 'git config --get commit.gpgsign'
expect 0 'git config --get-all user.name'
expect 0 'git config --list'
expect 0 'git config -l'
expect 0 'git config --show-origin --get user.name'
expect 0 'git config --show-scope --get-all user.name'
expect 0 'git config get user.name'
expect 0 'git config list'

# Allowed: staging, the work tree, and movement that records nothing.
expect 0 'git add -A'
expect 0 'git add pkg/a.go'
expect 0 'git rm -q gone.txt'
expect 0 'git rm --cached file'
expect 0 'git mv a b'
expect 0 'git restore --staged file.txt'
expect 0 'git restore -S file.txt'
expect 0 'git reset'
expect 0 'git reset --hard'
expect 0 'git reset -- file.txt'
expect 0 'git reset -q -- pkg/a.go'
expect 0 'git reset HEAD'
expect 0 'git reset HEAD pkg/a.go'
expect 0 'git reset HEAD -- pkg/a.go'
expect 0 'git reset -q HEAD'
expect 0 'git stash'
expect 0 'git stash list'
expect 0 'git stash show -p'
expect 0 'git stash pop'
expect 0 'git fetch origin'
expect 0 'git fetch --all --prune'
expect 0 'git clone https://example.com/x.git'
expect 0 'git init -q'
expect 0 'git checkout main'
expect 0 'git checkout -'
expect 0 'git checkout --track origin/feature'
expect 0 'git checkout -q main'
expect 0 'git switch main'
expect 0 'git switch -'
expect 0 'git switch --detach abc123'
expect 0 'git branch'
expect 0 'git branch -a'
expect 0 'git branch -r'
expect 0 'git branch -v'
expect 0 'git branch -avv'
expect 0 'git branch --show-current'
expect 0 'git branch --merged'
expect 0 'git branch --merged main'
expect 0 'git branch --contains abc123'
expect 0 'git branch -r --contains abc123'
expect 0 'git branch --sort=-committerdate'
expect 0 'git branch --list feat*'
expect 0 'git branch -l feat*'
expect 0 'git branch --list'
expect 0 'git remote -v'
expect 0 'git remote show origin'
expect 0 'git remote get-url origin'
expect 0 'git apply patch.diff'

# Allowed: everything that is not git, aspis, or the proctor from source.
expect 0 'make lint && make test'
expect 0 'go test ./...'
expect 0 'ls -la .git'
expect 0 'cat .git/HEAD'
expect 0 'for f in $(ls); do echo $f; done'
expect 0 'echo $HOME'
expect 0 'cd /tmp && ls'

if [ "$fail" = 0 ]; then
  echo "hook: all cases pass"
fi
exit "$fail"
