# Contributing to Aspis

Thank you for coming. Two things before anything else.

**With it, or on it.** Every change to this repository goes through Aspis itself. If the gate refuses your
change, the gate is right until you can show, as a finding with a location, a rule, and a reproduction, that it
is not. There is no path around it, including for the maintainer.

**The rule is the unit of contribution.** Most of the value in this project is in the rule set, not the
binary. A pull request that adds or sharpens one well-scoped rule, with its rationale and its test, is worth
more than a feature.

## Before You Start

Install the pinned tools and confirm the repository is green on your machine:

```bash
make deps
make lint
make test
```

`make deps` installs golangci-lint and namedreturns at the versions pinned in the Makefile into `bin/`. Nothing
in this repository installs a tool at a floating version, and nothing you add may either.

## Proposing a Rule

A rule is an identifier, a tier, a scope, a rationale, and a kind. Open with the rationale. If you cannot say
in two sentences what goes wrong without the rule, it is a preference, and preferences go in the taste tier of
your own rule set, not this one.

Two sets ship here, and they have different bars. `rules/base.yaml` is what aspis installs by default, so a
rule belongs there only when a repository with no opinion of its own would still want it; it carries
invariants and nothing else. `rules/nikogura.yaml` is the author's house set and the example of how to write
one; proposals to it are welcome where they sharpen a rule, and the right home for a different house style is
a set of your own.

Then place it:

- **Invariant** only if it holds in every language and ecosystem you can name. The bar is high on purpose.
- **Convention** if it belongs to one ecosystem. Prefer delegating to that ecosystem's own linter through the
  repository's `make lint` and recording the mapping here, over re-implementing the check.
- **Taste** if it is the author's preference. Taste rules in this repository are examples of the format. Fork
  them into your own set rather than arguing them here.

Give it a scope precise enough that it never fires where it does not belong. A rule that nags a legitimate
layout, as "no `hack/` directory" would nag a kubebuilder project, is wrong even when its intent is right. Scope
is how you say that.

A mechanical rule carries a `check` the binary runs and a test in `pkg/aspis` that shows the check firing and
not firing. A reader rule carries `guidance` and must constrain the reader to findings that can be reproduced.
Guidance that would let a reader report an opinion is rejected.

## Code

- Go, laid out as `cmd/` for views and `pkg/` for the model. Nothing goes under `internal/` without a recorded
  reason.
- Every function uses named returns and every return statement names them. The namedreturns linter enforces
  this and is not negotiable.
- Errors are wrapped with context on the way up and never discarded. No `panic` outside tests.
- Every `.go` file carries the Apache header.
- Tests accompany every change. A bug fix carries the regression test that would have caught it. Tests are
  table-driven where there is more than one case, deterministic, and run with `t.Parallel()`.
- Comments state the design, not the journey to it. Rationale for a control stays. Contrasts with an approach
  you abandoned go.

## Commits

- Subject in Conventional Commits form: `type(scope): subject`, lower-case subject, no trailing period.
- Body explains why. The diff already says what.
- Sign-off with `git commit -s`. The Developer Certificate of Origin applies.
- No attribution trailers naming a tool or an assistant. The commit is the human's, and the human owns it.

## Pull Requests

Small and single-purpose. A PR that adds a rule and refactors the loader is two PRs. Describe the change in the
body, link the rule identifier it touches, and expect the reviewer to run `make lint` and `make test` before
reading a line.

## Reporting a Finding Against Aspis

If Aspis misfires, file an issue in the same shape it demands of everyone else: the location, the rule, and a
reproduction. An issue with those three is actionable the day it arrives. One without them will be asked for
them first.
