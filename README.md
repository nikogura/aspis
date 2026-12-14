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
covered you. The line held because every shield held. That is the job this tool does. A check that passes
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

The rules that ship with this repository are the author's. They are an example of the format, not a
requirement of the tool.

## Usage

Build with `make build`; the binary lands in `bin/aspis`. Run it from inside the repository whose staged
change is to be judged. The rule set defaults to `rules/aspis.yaml` or the path in `ASPIS_RULES`.

```
aspis check                          # judge the staged files
aspis check --message msg.txt -v     # also judge the commit message; list waived and skipped rules
aspis check --format json            # the same report as a document, for agents and tooling
aspis commit -F msg.txt              # judge, then commit with a sign-off only on green
aspis rules list                     # show the mounted rule set
```

`check` and `commit` exit 0 on a pass and 100 when a finding stands. `commit` never records a change that
did not pass, and always adds `Signed-off-by` under the operator's git identity; signing follows the
repository's git configuration.

Per-repository configuration lives in `.aspis.yaml` (gates to enable, such as `dco` or `public`) and
waivers in `.aspis/exceptions.yaml`, each with a rule, an optional path glob, a reason, and an optional
expiry. Waived findings are reported, never hidden.

## Status

Pre-release. `check` and `commit` work against the shipped rule set; the hook that routes an agent's
commits through them, the second reader, and the exemplar index are next.

## License

Apache 2.0. See [LICENSE](LICENSE).
