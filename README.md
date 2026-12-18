<p align="center">
  <img src="docs/logo.svg" alt="Aspis" width="240">
</p>

# Aspis

**A proctor for changes.** Aspis stands between an author, human or agent, and the commit. It runs the
repository's own checks, then the standards the checks cannot express, and it commits only on green. The
author never certifies its own work. The standards it enforces are mounted into it as documents and policy,
never baked in, so one binary runs on a personal laptop, a company laptop, or an air-gapped site with a
different context each time.

## Why the Name

The aspis was the hoplite's shield: a metre of bronze-faced wood on the left arm. It was the one piece of kit a
hoplite could not drop with honour, because in the phalanx it covered the man beside you more than it
covered you. The line held because every shield held. That is the job this tool attempts to do. A check that passes
protects everyone downstream of the change, not just the person who wrote it.

The motto on the rim is *Molon Labe*: "come and take them." Leonidas answered Xerxes with it at
Thermopylae when told to lay down his arms. It is a personal principle here, and not only about arms. A
standard you will surrender under pressure was never a standard. The gate does not negotiate during the incident.

The other line that goes with the shield is the Spartan mother's charge as her son left for war: *Ē tàn ē
epì tâs*, "with it, or on it." Come back carrying your shield, or come back carried on it. A hoplite who ran
dropped the shield first, because it was heavy, so a man without one had fled. That is the rule for a change.
It comes back through the gate with its checks intact, or it comes back dead and is carried out. There is no
third way home, and in particular there is no way around the gate.

The device on the field is the lambda, the mark Lacedaemonian shields carried. It also happens to be an
arrow pointing up.

## What It Does

Aspis is the laptop-scale form of a larger design: [declarative, deterministic, continuously reconciled
infrastructure](https://nikogura.com/blog/ddcri/), with every change carrying signed attestations through
change control, and independent evaluators checking each proposal. The security property of that design is
[the one reproducible builds have](https://nikogura.com/blog/before-there-was-slsa/). An attacker must subvert
every evaluator, and one honest result is enough to blow the whistle.

The first increment is the door:

- `aspis check` runs the repository's oracle (`make lint`, `make test`), then the mounted rules, and prints
  findings as *location, rule, reproduction*. Anything that cannot be stated that way is an opinion and does
  not block.
- `aspis commit` runs `check` and, only on green, commits under the human's identity with their sign-off. An
  agent never runs `git commit`. It runs this.
- A per-repository exceptions file records waived rules and the reason. Exceptions are recorded, never taken.

Later increments add a second reader (a fresh model, no shared context with the author, bound to the same
findings format), an exemplar index that admits only gate-passed work, and attestations in place of the
gate's exit code.

## Standards as Data

A rule has an identifier, a tier, a scope, a rationale, and a kind:

- **Invariants** hold in any language: nothing secret in the tree, every change attributable, tests exist and
  pass, inputs pinned, non-deterministic steps outside the boundary.
- **Conventions** are scoped by ecosystem and delegated to that ecosystem's own linters through the
  repository's Makefile. Aspis never knows the language. It knows exit codes and a findings format.
- **Taste** is the owning organisation's, labelled as such and separable, so another organisation adopts the
  first two tiers and writes its own third.

Two rule sets ship with this repository:

- `rules/base.yaml` is what any maintainer would accept without argument: the repository's own checks pass,
  no secrets in the tree, the gate's configuration is human-only, DCO where the repository enables it, and
  state is read, not remembered. That last one is the condition under which a gate means anything: a claim
  of "passes", "installed", or "committed" carries the read that produced it, or it is a guess in the voice
  of a fact. The base set is the default `make install` puts in place.
- `rules/nikogura.yaml` is the author's complete house set, and what this repository is held to. It is an
  example of how to write one, not a requirement of the tool. Nothing in the binary knows a license header,
  a commit subject form, or a forbidden path; every one of those is a regex or a glob in a rule, and the set
  installed on a machine is the operator's choice.

## Installation

Dependencies are vendored and the build reads only `vendor/`: no network, no module cache, the same binary
on a laptop, in CI, and in an air gap. `make vendor` refreshes the tree after a change to `go.mod`. Build as
yourself; `make install` never builds, it only copies what you built, because a proctor compiled by the
account that must be unable to rewrite it has the boundary backwards.

```
make build                                    # bin/aspis, for development; commit refuses to run from here
sudo make install                             # the base rule set
sudo make install RULES=rules/nikogura.yaml   # a house rule set
sudo make install-hook                        # the Claude Code hook, under managed settings
```

Install places the root-owned binary at `/usr/local/bin/aspis`, the rule set at `/etc/aspis/rules.yaml`, and,
if none exists yet, the configuration at `/etc/aspis/config.yaml`. The binary and the rule set are installed
together, always: a newer binary refuses an older set's shape, correctly, and says so, and the cure is the
same `make install` with the matching `RULES`. `check` reads rules from `/etc/aspis/rules.yaml`
or the path in `--rules` or `ASPIS_RULES`; `commit` reads only the installed set. The working tree is never
a default. During development pass `--rules rules/nikogura.yaml` to `check`.

## Usage

Run aspis from inside the repository whose staged change is to be judged.

```
aspis check                          # judge the staged files
aspis check --message msg.txt -v     # also judge the commit message; list waived and skipped rules
aspis check --format json            # the same report as a document, for agents and tooling
aspis commit -F msg.txt              # judge, then commit with a sign-off only on green
aspis rules list                     # show the mounted rule set
aspis verify                         # prove the installed proctor: ownership, checksum, signature, attestation
```

`check` and `commit` exit 0 on a pass and 100 when a finding stands. `commit` never records a change that
did not pass, and always adds `Signed-off-by` under the operator's git identity; signing follows the
repository's git configuration.

Per-repository configuration lives in `.aspis.yaml`:

```yaml
enabled: [dco]              # optional gates this repository turns on
checks:                     # the repository's own oracle; every command must exit zero
  - name: lint
    run: make lint
  - name: test
    run: make test
```

A repository that configures no checks falls back to `make lint` and `make test` when it has a Makefile,
and is refused when it has neither: a check that is not run is a comment. Waivers live in
`.aspis/exceptions.yaml`, each with a rule, an optional path glob, a reason, and an optional expiry. Waived
findings are reported, never hidden: `check` lists them with `--verbose`, and `commit` lists them always,
since a rule that fired and was waived is something the human is about to certify.

The human's standing configuration lives in `~/.aspis.yaml`, with the same shape, and is read on every
repository beneath the repository's own. It may strengthen a judgement and never weaken one, because the
author of a change can write the home directory, and only one thing in the configuration can do nothing
but strengthen: an enabled gate brings rules into force. So enabled gates are the union of the two scopes
and nothing else crosses. Ecosystems come from the repository alone, since a rule can be scoped out of an
ecosystem as well as into one; the oracle and the waivers come only from the repository's committed files.
A `checks:` or `ecosystems:` entry in the standing file is refused by name, and so is a
`~/.aspis/exceptions.yaml`, rather than ignored; anything in place of the file that is not a regular file,
a symbolic link or a named pipe, is refused as well. In either scope, a gate no rule in the installed set
is enabled by is refused by name, with the file that enabled it, since a misspelled gate would leave the
rule it meant off in silence; under a narrower set named with `check --rules` it is advice. Every gate
file, and the rule set and system configuration, is one YAML document, and a second is refused rather
than dropped. The home directory is the one the password database
records for the uid, looked up by id with no fallback to `HOME`, which is the author's to set; a user the
binary cannot find there, as on a host that resolves users through a directory service, has no standing
configuration, and the commit preview says so. There is no HEAD to read the home scope from, and a
root-owned file inside a home the user can write would still fail the ownership walk, rightly, since it
could be renamed aside; so the scope is trusted with nothing that could weaken a judgement, and the Claude
Code hook's refusal of the agent's writes to it is hygiene, not a wall. Standing waivers across every
repository would belong in a root-owned file under `/etc/aspis` held to the ownership test; that is not
built. Rule sets kept under `~/.aspis/rules/` are usable with `check --rules` and never by `commit`, which
reads only the installed set.

Fixtures that look like secrets, such as a test that proves the secrets rule fires, are generated at run time,
not checked in. Keys are cheap. The secrets rule carries no inline allow marker, since the author of a change
could put one beside a real key; the one channel for material that cannot be generated is the exceptions file,
which is human-only. Never widen the rule's scope to skip test files: that is where real secrets leak.

## Verification

Before `commit` records anything, the binary and the installed rule set are verified the way
[dbt](https://github.com/nikogura/dbt) verifies the tools it fetches: by checksum, by detached PGP signature
against a truststore, and by a signed in-toto attestation bound to the artifact's sha256 and to its role. The
artifact is found among the attestation's subjects by digest, since a release attestation names every asset
at once and install renames what it places; the subject it matches must then carry a name of the artifact's
kind, `aspis` or `aspis-<os>-<arch>` for the binary and `aspis-rules-<set>.yaml` for a rule set, the names
the release publishes them under. The digest proves which bytes were attested; the name proves what they
were attested as, so a rule set attested by the same key never verifies as the binary, nor any other YAML
as the rules. With a `source_repository` set for a kind, that kind's provenance must also record a build from
that repository; the binary and a house rule set are built in different places by nature, so each has its own
entry. Each leg looks for
a sidecar beside the artifact (`.sha256`, `.asc`, `.att.json` with its own `.asc`), and each is switchable in
`/etc/aspis/config.yaml`:

```yaml
verify:
  truststore: /etc/aspis/truststore.asc   # armored public key blocks, as gpg --export --armor writes them
  checksum: optional
  signature: optional
  attestation: optional
```

`off` never looks. `optional`, the default, verifies a sidecar when present, refuses when it is present and
broken, and passes when it is absent. `required` refuses when it is absent. A typo in the policy is refused,
never relaxed. `make checksums RULES=rules/nikogura.yaml` writes the checksum sidecars for the binary and that rule set, so
pass the same `RULES` to both it and `make install`; signing is the operator's act with their own key, and
`make install` carries any sidecars it finds along. Sidecars are install-time artifacts and are not committed. `aspis verify` runs the same checks and reports
them, so an installation can be proven before it is relied on.

## Guarding the Guard

A proctor the examinee can rebuild is no proctor. The trust boundary is the write boundary of the user the
agent runs as, and every piece of the gate sits on the far side of it:

- **The binary** is root-owned at `/usr/local/bin/aspis`, mode 0755. `aspis commit` verifies this itself before
  it records anything: the executable must be outside the repository under judgement, owned by another user,
  and not writable by group or others. A `bin/aspis` built in the tree can `check`, but never `commit`.
- **The rule set** is root-owned at `/etc/aspis/rules.yaml`. `commit` reads only that set: no flag and no
  environment variable redirects it, since a path the author chooses is a path the author can write. The
  configuration and truststore are held to the same ownership test.
- **The gate's own configuration** is human-only (INV-009). A change touching `.aspis.yaml` or `.aspis/`
  is refused by `aspis commit` and lands only by a human running git directly; the house set extends the
  rule to `rules/*.yaml`, the rule sources of this repository. A change to the standard is not a change
  under it. The Claude Code hook refuses the write itself, through the file tools or the shell, in every
  repository but aspis, where writing those files is the work and the human commits them; and it refuses
  `~/.aspis.yaml` and `~/.aspis/` everywhere, so that the home scope reads as the human's standing
  configuration. The gate reads those files from HEAD, the last version a
  human committed, never from the work tree: a work tree that disagrees with HEAD is refused outright, so an
  unstaged exceptions file waives nothing.
- **The judgement window is closed.** The index is hashed when the change is loaded and hashed again before
  the commit; the oracle runs arbitrary commands in between, and anything it stages is content no rule saw,
  so it does not land. HEAD is recorded at the same moment and must still be there: the judged tree is the
  whole index as it stood on that HEAD, and committed onto a HEAD that moved while the oracle ran it would
  also undo whatever landed in between, a human's own fix in their own window among them. A moved HEAD
  refuses the commit, and the change is judged again. The message committed is the message judged, passed to
  git from memory rather than re-read from the file. The sign-off is added by git's own trailer handling,
  which reads the repository's configuration, where `trailer.*.cmd` can substitute any command's output
  into a trailer after judgement; so the result is held to one invariant, the judged message plus exactly
  the expected `Signed-off-by` line, and anything else is refused. Trust in the binary and the rule set is established before the rules are parsed,
  and the bytes verified are the bytes parsed.
- **Rule files live beside the rules.** A `patterns_from` list resolves only inside the rules directory:
  never an absolute path, never a parent, never the environment. The forbidden-terms list for the `public`
  gate is the operator's own file, installed beside the rules with `sudo make install TERMS=path/to/terms.txt`,
  and is held to the same ownership test as the rules before any rule reads it. It is never committed, and
  the `public` gate only works against the installed copy: a development run with `--rules rules/nikogura.yaml`
  would look for `rules/forbidden-terms.txt` inside the repository, which `.gitignore` keeps out of the tree.
- **The programs are pinned.** Git, gpg, and gh run by absolute path from `/etc/aspis/config.yaml`, never by
  a name looked up on `PATH`, and each passes the ownership test; a shimmed gh would otherwise forge the
  green CI notes the human reads before approving. The ownership test walks every directory above
  a file as well, since a file nobody can write can still be renamed aside if its directory is writable. The commit itself is built from plumbing:
  `commit-tree` on the judged tree and `update-ref` against the HEAD recorded at judgement, which is atomic,
  runs no hook, and never consults the index at the moment of commit. The commit object is read back and
  compared to the judged tree and message before the ref moves, so a mismatch refuses with nothing
  published. The signing decision is read from the trusted scopes first, and the repository's own
  configuration may ask for a signature but may not refuse one, since that configuration is the author's
  to write. With `commit.require_signing` on, signing is forced
  regardless of the repository's own git configuration, which the author can write. The signing decision is
  binding in both directions: when a signature is made, the format is forced to OpenPGP and the program to the
  pinned gpg, so `gpg.format` and any program the repository names play no part; when none is made, git is told
  so explicitly. Aspis never calls gpg itself; git does, and go-crypto verifies the proctor's own signatures.
- **The identity is not the repository's to name, nor the environment's.** A commit the proctor records is
  a claim about who certified the change, so the author, committer, and sign-off come from `commit.identity`
  in the system configuration when it is set, and otherwise from git's system configuration, which root
  owns. Neither the repository's own `user.name` and `user.email`, which the author of the change writes, nor
  the global file, which the invoking user owns and `HOME` selects, is read on any git call the proctor makes.
  The identity is set in the environment of the one git call that records it. The preview names the identity
  and where it came from before the commit is made.
- **The environment is set, not inherited.** The invoking environment is the author's as much as the
  repository is, and git and gpg read it before any configuration, so it is not passed through. Every
  `GIT_*` variable is dropped: `GIT_DIR` and `GIT_INDEX_FILE` would redirect the repository, and
  `GIT_CONFIG_PARAMETERS` would inject configuration. `GIT_CONFIG_GLOBAL` is set so that no global file is
  read. `GNUPGHOME` is dropped and set to `tools.gnupg_home`, or to `.gnupg` under the home directory the
  password database records, never the one `HOME` names, so a planted keyring holding a passphrase-free key
  in the human's name is never consulted. The signing key is `commit.signing_key`, pinned, and a signature
  is refused without it: `user.signingkey` in the repository is the author's to write, and a keyring the
  author can write holds whatever keys the author imports. With the global file out of reach, the signing
  decision lives in `commit.require_signing`, not in the user's own git configuration.
- **Every state git knows is named.** The staged change is read by state with rename detection off, so a
  rename is an addition and a deletion and the old path is seen; a file replaced by a symbolic link is content
  to be read; a deletion is a path every path rule sees; and a state this tool does not name, such as an
  unresolved merge, refuses the change rather than passing it. An intent-to-add entry is refused by name,
  since no rule sees it and no tree carries it. A merge, rebase, cherry-pick, revert, or bisect in progress,
  resolved or not, refuses the change before judgement: a plumbing commit records one parent and clears no
  state, so a resolved merge would land with its history lost, and those operations are human work.
  Removing or renaming away a rule file is refused by INV-009 the same as editing one. A change that only
  deletes is still judged and committed.
- **The oracle judges what lands.** The repository's own checks run in the work tree and the commit lands the
  index, so the two must agree: unstaged modifications to tracked files, or untracked files that are not
  ignored, are refused before the oracle runs. Stage everything or stash it. Materialising the index into a
  temporary work tree would remove the dependency instead of refusing it, and would also hide every ignored
  build input a repository relies on; the refusal is the honest form.
- **The configuration is tested before it is read.** Nothing in `/etc/aspis/config.yaml` is believed, and no
  program it names runs, until the file itself has passed the ownership test.
- **The Claude Code hook** in `scripts/claude-code-hook.sh` is an allowlist. The command text is split into
  the simple commands the shell would run, the way the shell reads it: separators and substitutions end a
  command only where they are unquoted, quotes are removed from what they wrap, a continuation joins its
  fragments, and a here-document's body is text, not commands. Every simple command is judged. A git
  invocation anywhere in one, by any path and through any wrapper, names one
  verb, and the verb must be on the list of reads and staging operations; anything else is refused, `commit`
  and `push` and every plumbing verb and every verb git has not grown yet. A few listed verbs carry their own
  allowed flags, so `branch --merged` passes and `branch -f` does not, `restore --staged` passes and
  `restore` does not, `reset` passes and `reset <commit>` does not, `config --get` passes and `config` with
  a value does not. The work tree is not in the hook's custody: `stash`, like `add` and `rm`, disturbs
  uncommitted work and records nothing, so it is allowed. Global git options are
  refused outright, since `-c` defines configuration inline, where an alias stands in for any verb. A command
  word that begins with `$`, and `eval`, are refused because the hook cannot read them. Input it cannot parse
  is refused, not waved through. It allows `commit` only as `/usr/local/bin/aspis commit` by absolute path:
  not through `PATH`, not from a binary in a writable tree, not from source. It also guards the gate's own
  files: a write to `.aspis.yaml` or `.aspis/` outside the aspis repository, or to `~/.aspis.yaml` or
  `~/.aspis/` anywhere, is refused whether it comes through a file tool or a shell command. A gate file is
  written when a redirection targets it, when a program that is not a known reader names it, when `git rm`
  or `git mv` names it, when an assignment holds it for a later command, or when `xargs` carries it into a
  program that is not a reader; a reader is known by its bare name or its system path, never by a basename
  the agent can give a script, and `aspis` reads only as the installed binary or the tree's own build. A
  `cd` earlier in the command moves the directory later relative names resolve against, and `git -C` names
  the directory its own words do. A gate file named in a form the hook cannot resolve, another user's tilde,
  a variable, a glob, a brace expansion, or punctuation glued to the path, is refused outright rather than
  guessed at. A write the command does not name, a patch applied or a program writing where its arguments
  do not say, is outside the hook's sight and inside the proctor's: a repository's gate files changed in
  the work tree refuse the run, and the standing configuration is trusted with nothing a write could weaken. `sudo make install-hook` places it under `/etc/claude-code`, root-owned, with a managed
  `settings` file that registers it for Bash and for the file-writing tools; managed settings override
  `~/.claude`, which the agent can write. It is a tripwire, and it states what it cannot see: an
  alias or function defined earlier, a script run by name, a here-document fed to a shell, or a program that
  commits on the agent's behalf. The cost of the allowlist is the honest one: a verb the agent needs is
  refused until a human adds it. The hook has its own test cases, run by `make test`.

What remains inside the boundary is the repository's own oracle: `Makefile`, the linter configuration, and
the tests, which the author can edit along with the code. That is what the second reader is for.

## Releases

Every release is built by the reusable workflow in `.github/workflows/build-attest.yml`: `make release` runs twice,
anything that is not byte-identical both times is refused, and every artifact is attested with GitHub artifact
attestations from inside that workflow, which is what makes the provenance SLSA Build Level 3. The publish job
verifies each artifact against the signer workflow before it tags and releases, so a release that reaches you
has already been checked once. Check it again before trusting it:

```
gh attestation verify aspis-linux-amd64 --repo nikogura/aspis
sha256sum -c checksums.txt
```

Other repositories get the same provenance by calling the reusable workflow, pinned by commit, with a
`make release` of their own.

## Status

Pre-release. `check` and `commit` work against the shipped rule set; the hook that routes an agent's
commits through them, the second reader, and the exemplar index are next.

## License

Apache 2.0. See [LICENSE](LICENSE).
