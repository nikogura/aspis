GOLANGCI_LINT_VERSION ?= v2.16.0
NAMEDRETURNS_VERSION  ?= v0.2.3

BIN := bin
GOLANGCI_LINT := $(BIN)/golangci-lint
NAMEDRETURNS  := $(BIN)/namedreturns

.PHONY: all build test test-hook test-reproducible lint deps clean install install-hook checksums vendor release

all: lint test build

build:
	mkdir -p $(BIN)
	rm -f $(BIN)/aspis.sha256 $(BIN)/aspis.asc $(BIN)/aspis.att.json $(BIN)/aspis.att.json.asc
	GOTOOLCHAIN=local CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false -o $(BIN)/aspis .

test: test-hook test-reproducible
	GOTOOLCHAIN=local go test -mod=vendor -race -count=1 -cover ./...

# The Claude Code hook is code too.
test-hook:
	bash scripts/claude-code-hook_test.sh

lint: deps
	@echo "Running namedreturns linter..."
	$(NAMEDRETURNS) ./...
	@echo "Running golangci-lint..."
	$(GOLANGCI_LINT) run

deps: $(GOLANGCI_LINT) $(NAMEDRETURNS)

$(GOLANGCI_LINT):
	mkdir -p $(BIN)
	GOTOOLCHAIN=local GOBIN=$(abspath $(BIN)) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

$(NAMEDRETURNS):
	mkdir -p $(BIN)
	GOTOOLCHAIN=local GOBIN=$(abspath $(BIN)) go install github.com/nikogura/namedreturns@$(NAMEDRETURNS_VERSION)

clean:
	rm -rf $(BIN)

# Install the proctor where the author of a change cannot rewrite it: a root-owned binary, rule
# set, and configuration, mode 0755/0644. Run as root (sudo make install). RULES selects the
# rule set; the base set is the default, a house set is an explicit choice:
#   sudo make install RULES=rules/nikogura.yaml
# Sidecars beside the binary (bin/aspis.sha256, .asc, .att.json, .att.json.asc) and the rule set
# are installed when present; see README.md, "Verification". The config is installed only when
# absent, so an operator's policy survives a reinstall. The hook is installed separately.
# Sidecars left by a previous install are removed first: a replaced artifact never keeps the
# checksum or signature of the one it replaced.
#
# Install never builds. The operator builds as themselves (make build) and root only copies: a
# proctor compiled by the account that must be unable to rewrite it has the boundary backwards.
PREFIX ?= /usr/local
ETC ?= /etc/aspis
RULES ?= rules/base.yaml
# TERMS names an operator-supplied forbidden-terms list for the public gate; it is installed
# beside the rules and is never committed anywhere.
TERMS ?=
SIDECARS := .sha256 .asc .att.json .att.json.asc
install:
	@test -x $(BIN)/aspis || { echo "$(BIN)/aspis is missing: run make build as yourself first"; exit 1; }
	install -d $(PREFIX)/bin $(ETC)
	install -m 0755 $(BIN)/aspis $(PREFIX)/bin/aspis
	install -m 0644 $(RULES) $(ETC)/rules.yaml
	test -f $(ETC)/config.yaml || install -m 0644 etc/config.yaml $(ETC)/config.yaml
	test -z "$(TERMS)" || install -m 0644 $(TERMS) $(ETC)/forbidden-terms.txt
	for s in $(SIDECARS); do \
		rm -f $(PREFIX)/bin/aspis$$s $(ETC)/rules.yaml$$s; \
		if test -f $(BIN)/aspis$$s; then install -m 0644 $(BIN)/aspis$$s $(PREFIX)/bin/aspis$$s || exit 1; fi; \
		if test -f $(RULES)$$s; then install -m 0644 $(RULES)$$s $(ETC)/rules.yaml$$s || exit 1; fi; \
	done

# Write the checksum sidecars for the binary and the chosen rule set. Signing is the operator's
# act, with their own key:
#   gpg --armor --detach-sign bin/aspis
#   gpg --armor --detach-sign $(RULES)
checksums:
	@test -x $(BIN)/aspis || { echo "$(BIN)/aspis is missing: run make build as yourself first"; exit 1; }
	cd $(BIN) && sha256sum aspis > aspis.sha256
	cd $(dir $(RULES)) && sha256sum $(notdir $(RULES)) > $(notdir $(RULES)).sha256

# Install the Claude Code hook where the agent cannot rewrite it: the script under
# /etc/claude-code/hooks and a managed-settings.json that names it, both root-owned. Managed
# settings override user settings and merge with them, so the hook in ~/.claude may stay or go.
# Run as root (sudo make install-hook). When a managed-settings.json already exists it is left
# alone and the stanza to merge is printed instead.
CLAUDE_ETC ?= /etc/claude-code
install-hook:
	install -d $(CLAUDE_ETC)/hooks
	install -m 0755 scripts/claude-code-hook.sh $(CLAUDE_ETC)/hooks/aspis-commit-gate.sh
	@if [ ! -f $(CLAUDE_ETC)/managed-settings.json ]; then \
		install -m 0644 scripts/managed-settings.json $(CLAUDE_ETC)/managed-settings.json; \
		echo "installed $(CLAUDE_ETC)/managed-settings.json"; \
	elif ! jq -e --arg hook $(CLAUDE_ETC)/hooks/aspis-commit-gate.sh \
		'[.hooks.PreToolUse[]? | select(any(.hooks[]?; .command == $$hook)) | .matcher // ""] as $$m | ["Bash","Edit","Write","MultiEdit","NotebookEdit"] | all(. as $$t | $$m | any(. as $$r | $$t | test("^(" + $$r + ")$$")))' \
		$(CLAUDE_ETC)/managed-settings.json >/dev/null; then \
		echo "$(CLAUDE_ETC)/managed-settings.json exists and does not register the hook for every tool it guards."; \
		echo "A hook the file tools never reach guards nothing. Merge this stanza, or replace the file if it holds nothing else:"; \
		cat scripts/managed-settings.json; \
		exit 1; \
	else \
		echo "$(CLAUDE_ETC)/managed-settings.json already registers the hook"; \
	fi

# A rebuilt binary invalidates every sidecar beside it, so build removes them first; run make
# checksums and sign again before install.
# Dependencies are vendored. The build reads only vendor/, never the network or a module cache,
# so it is identical on a laptop, in CI, and in an air gap. Re-run after changing go.mod.
#
# -buildvcs=false: VCS stamping reads the working tree, and a dirty tree is not an input of the
# build; the provenance names the commit. Without it, a stray untracked file changes the binary.
vendor:
	go mod vendor

# Two builds of one commit are byte-identical, or the build is not reproducible and the test
# fails. Run on every make test, and again across two runners in CI.
test-reproducible:
	mkdir -p $(BIN)
	GOTOOLCHAIN=local CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false -o $(BIN)/aspis.first .
	GOTOOLCHAIN=local CGO_ENABLED=0 go build -mod=vendor -trimpath -buildvcs=false -o $(BIN)/aspis.second .
	@cmp $(BIN)/aspis.first $(BIN)/aspis.second && echo "reproducible: $$(sha256sum $(BIN)/aspis.first | cut -c1-64)"
	@rm -f $(BIN)/aspis.first $(BIN)/aspis.second

# Release binaries for every target, built the same hermetic way, into RELEASE_DIR with the
# shipped rule sets and a checksums file. The reusable build-and-attest workflow runs this; so
# can an operator. Rule sets are published as aspis-rules-<set>.yaml so that an attestation
# names what they are: the verifier accepts a rule set only under that name, and the binary
# only as aspis or aspis-<os>-<arch>, so neither can be installed and verified as the other.
RELEASE_DIR ?= release-assets
TARGETS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64
release:
	rm -rf $(RELEASE_DIR) && mkdir -p $(RELEASE_DIR)
	for target in $(TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; \
		GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build -mod=vendor -trimpath -buildvcs=false -o $(RELEASE_DIR)/aspis-$$os-$$arch . || exit 1; \
	done
	for set in rules/*.yaml; do \
		cp $$set $(RELEASE_DIR)/aspis-rules-$$(basename $$set) || exit 1; \
	done
	cd $(RELEASE_DIR) && sha256sum aspis-* > checksums.txt
