// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package verify

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

// signer is a throwaway identity with its armored public key block and a signing function.
type signer struct {
	entity *openpgp.Entity
	public string
}

func newSigner(t *testing.T, name string) (s signer) {
	t.Helper()
	entity, err := openpgp.NewEntity(name, "test", name+"@example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = entity.Serialize(w)
	if err != nil {
		t.Fatal(err)
	}
	err = w.Close()
	if err != nil {
		t.Fatal(err)
	}
	s = signer{entity: entity, public: buf.String()}
	return s
}

func (s signer) sign(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // test fixture
	if err != nil {
		t.Fatal(err)
	}
	var sig bytes.Buffer
	err = openpgp.ArmoredDetachSign(&sig, s.entity, bytes.NewReader(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(path+SignatureSuffix, sig.Bytes(), 0o600)
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path string, content string) {
	t.Helper()
	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatal(err)
	}
}

func digest(content string) (sha string) {
	sum := sha256.Sum256([]byte(content))
	sha = hex.EncodeToString(sum[:])
	return sha
}

func attestation(name string, sha string) (doc string) {
	doc = statement(`[{"name":"`+name+`","digest":{"sha256":"`+sha+`"}}]`, `{"buildType":"test"}`)
	return doc
}

// statement builds an in-toto statement of the accepted type and predicate around the given
// subjects and predicate JSON.
func statement(subjects string, predicate string) (doc string) {
	doc = `{"_type":"` + StatementTypeV1 + `","predicateType":"` + PredicateTypeSLSAProvenanceV1 +
		`","subject":` + subjects + `,"predicate":` + predicate + `}`
	return doc
}

// fixture lays out an artifact with every sidecar signed by the trusted identity.
func fixture(t *testing.T) (artifact string, policy Policy, trusted signer) {
	t.Helper()
	dir := t.TempDir()
	trusted = newSigner(t, "trusted")
	stranger := newSigner(t, "stranger")
	artifact = filepath.Join(dir, "tool")
	write(t, artifact, "binary bytes\n")
	write(t, artifact+ChecksumSuffix, digest("binary bytes\n")+"  tool\n")
	trusted.sign(t, artifact)
	write(t, artifact+AttestationSuffix, attestation("aspis-linux-amd64", digest("binary bytes\n")))
	trusted.sign(t, artifact+AttestationSuffix)
	truststore := filepath.Join(dir, "truststore.asc")
	write(t, truststore, stranger.public+trusted.public)
	policy = Policy{Truststore: truststore, Checksum: ModeRequired, Signature: ModeRequired, Attestation: ModeRequired}
	return artifact, policy, trusted
}

func TestVerifyAllLegsPass(t *testing.T) {
	t.Parallel()

	artifact, policy, _ := fixture(t)
	rep, err := Verify(artifact, KindBinary, policy)
	if err != nil {
		t.Fatalf("expected every leg to pass, got %v", err)
	}
	for name, leg := range map[string]Leg{"checksum": rep.Checksum, "signature": rep.Signature, "attestation": rep.Attestation} {
		if !leg.Present || !leg.OK {
			t.Errorf("%s: expected present and ok, got %+v", name, leg)
		}
	}
	if !strings.HasPrefix(rep.Signer, "trusted") {
		t.Errorf("expected the trusted identity as signer, got %q", rep.Signer)
	}
}

// TestAttestationBindsByDigestAndKind: the artifact is found among the subjects by digest,
// whatever the installer renamed it to, and the subject it matches must carry a name of the
// artifact's kind, so a rule set attested by the same key never verifies as the binary.
func TestAttestationBindsByDigestAndKind(t *testing.T) {
	t.Parallel()

	release := func(name string, sha string) (doc string) {
		// A release attestation names every asset at once; the artifact is one of them.
		doc = statement(`[{"name":"aspis-darwin-arm64","digest":{"sha256":"`+digest("other")+`"}},`+
			`{"name":"`+name+`","digest":{"sha256":"`+sha+`"}},`+
			`{"name":"checksums.txt","digest":{"sha256":"`+digest("sums")+`"}}]`, `{"buildType":"test"}`)
		return doc
	}
	cases := []struct {
		name string
		kind Kind
		doc  string
		want string
	}{
		{"binary among several subjects", KindBinary, release("aspis-linux-amd64", digest("binary bytes\n")), ""},
		{"binary under its installed name", KindBinary, attestation("aspis", digest("binary bytes\n")), ""},
		{"rules under the release name", KindRules, attestation("aspis-rules-nikogura.yaml", digest("binary bytes\n")), ""},
		{"rules attested as the binary", KindBinary, attestation("aspis-rules-nikogura.yaml", digest("binary bytes\n")), "not a name a binary"},
		{"binary attested as rules", KindRules, attestation("aspis-linux-amd64", digest("binary bytes\n")), "not a name a rules"},
		{"any yaml the key attested", KindRules, attestation("other-repo.yaml", digest("binary bytes\n")), "not a name a rules"},
		{"digest absent from every subject", KindBinary, release("aspis-linux-amd64", digest("other")), "no subject with sha256"},
		{"rules without an extension as the binary", KindBinary, attestation("aspis-rules-team", digest("binary bytes\n")), "not a name a binary"},
		{"an unknown target as the binary", KindBinary, attestation("aspis-plan9-mips", digest("binary bytes\n")), "not a name a binary"},
		{"rules with the short extension", KindRules, attestation("aspis-rules-team.yml", digest("binary bytes\n")), ""},
		{"same bytes under two names, the right one second", KindRules, statement(`[{"name":"nikogura.yaml","digest":{"sha256":"`+digest("binary bytes\n")+`"}},`+
			`{"name":"aspis-rules-nikogura.yaml","digest":{"sha256":"`+digest("binary bytes\n")+`"}}]`, `{"buildType":"test"}`), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			artifact, policy, trusted := fixture(t)
			write(t, artifact+AttestationSuffix, tc.doc)
			trusted.sign(t, artifact+AttestationSuffix)
			rep, err := Verify(artifact, tc.kind, policy)
			switch {
			case tc.want == "" && (err != nil || !rep.Attestation.OK):
				t.Fatalf("expected the attestation to verify, got %+v %v", rep.Attestation, err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("expected refusal mentioning %q, got %v", tc.want, err)
			}
		})
	}
}

// TestReleaseProvenanceBindsEveryAssetByKind runs Bind against the statement GitHub produced
// for an actual release of this repository: every binary verifies as the binary and refuses as
// rules, every rule set the reverse, the checksums file as neither, and the source check holds
// for the repository the release was built in.
func TestReleaseProvenanceBindsEveryAssetByKind(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("testdata", "release-provenance.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stmt Statement
	err = json.Unmarshal(data, &stmt)
	if err != nil {
		t.Fatal(err)
	}
	if len(stmt.Subject) < 7 {
		t.Fatalf("expected the release to attest binaries, rule sets, and checksums together, got %d subjects", len(stmt.Subject))
	}
	const source = "https://github.com/nikogura/aspis"
	for _, subject := range stmt.Subject {
		sha := subject.Digest["sha256"]
		asBinary := stmt.Bind(KindBinary, sha, source)
		asRules := stmt.Bind(KindRules, sha, source)
		switch {
		case strings.HasPrefix(subject.Name, "aspis-rules-"):
			if asRules != nil || asBinary == nil {
				t.Errorf("%s: expected rules only, got rules=%v binary=%v", subject.Name, asRules, asBinary)
			}
		case strings.HasPrefix(subject.Name, "aspis-"):
			if asBinary != nil || asRules == nil {
				t.Errorf("%s: expected binary only, got binary=%v rules=%v", subject.Name, asBinary, asRules)
			}
		default:
			if asBinary == nil || asRules == nil {
				t.Errorf("%s: expected neither kind, got binary=%v rules=%v", subject.Name, asBinary, asRules)
			}
		}
	}
	err = stmt.Bind(KindBinary, stmt.Subject[0].Digest["sha256"], "https://github.com/someone/fork")
	if err == nil || !strings.Contains(err.Error(), "records a build from") {
		t.Fatalf("expected the real provenance to refuse a foreign source, got %v", err)
	}
}

// TestAttestationBindsTheSourceWhenAsked: with source_repository set, the provenance must
// record a build from that repository; unset, the source is not read.
func TestAttestationBindsTheSourceWhenAsked(t *testing.T) {
	t.Parallel()

	from := func(repo string) (doc string) {
		doc = statement(`[{"name":"aspis-linux-amd64","digest":{"sha256":"`+digest("binary bytes\n")+`"}}]`,
			`{"buildDefinition":{"externalParameters":{"workflow":{"ref":"refs/heads/main","repository":"`+repo+`","path":".github/workflows/ci.yml"}}}}`)
		return doc
	}
	cases := []struct {
		name   string
		source string
		doc    string
		want   string
	}{
		{"from the named repository", "https://github.com/nikogura/aspis", from("https://github.com/nikogura/aspis"), ""},
		{"from another repository", "https://github.com/nikogura/aspis", from("https://github.com/someone/fork"), "records a build from"},
		{"no provenance to read", "https://github.com/nikogura/aspis", attestation("aspis-linux-amd64", digest("binary bytes\n")), "records a build from"},
		{"source not asked for", "", from("https://github.com/someone/fork"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			artifact, policy, trusted := fixture(t)
			policy.SourceRepository.Binary = tc.source
			// The rules' source is set to a repository the binary was not built in: a setting
			// for one kind must not reach the other.
			policy.SourceRepository.Rules = "https://github.com/someone/house-rules"
			write(t, artifact+AttestationSuffix, tc.doc)
			trusted.sign(t, artifact+AttestationSuffix)
			rep, err := Verify(artifact, KindBinary, policy)
			switch {
			case tc.want == "" && (err != nil || !rep.Attestation.OK):
				t.Fatalf("expected the attestation to verify, got %+v %v", rep.Attestation, err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("expected refusal mentioning %q, got %v", tc.want, err)
			}
		})
	}
}

func TestVerifyRefusesBrokenSidecars(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		break_ func(t *testing.T, artifact string, trusted signer)
		want   string
	}{
		{"wrong checksum", func(t *testing.T, a string, _ signer) {
			t.Helper()
			write(t, a+ChecksumSuffix, digest("other")+"\n")
		}, "does not match"},
		{"empty checksum", func(t *testing.T, a string, _ signer) {
			t.Helper()
			write(t, a+ChecksumSuffix, "\n")
		}, "empty"},
		{"signature by a stranger", func(t *testing.T, a string, _ signer) {
			t.Helper()
			newSigner(t, "stranger").sign(t, a)
		}, "not by an identity in the truststore"},
		{"artifact changed after signing", func(t *testing.T, a string, _ signer) {
			t.Helper()
			write(t, a, "tampered\n")
			write(t, a+ChecksumSuffix, digest("tampered\n")+"\n")
		}, "not by an identity"},
		{"attestation for another digest", func(t *testing.T, a string, trusted signer) {
			t.Helper()
			write(t, a+AttestationSuffix, attestation("aspis-linux-amd64", digest("other")))
			trusted.sign(t, a+AttestationSuffix)
		}, "no subject with sha256"},
		{"attestation unsigned", func(t *testing.T, a string, _ signer) {
			t.Helper()
			err := os.Remove(a + AttestationSuffix + SignatureSuffix)
			if err != nil {
				t.Fatal(err)
			}
		}, "attestation signature"},
		{"attestation wrong type", func(t *testing.T, a string, trusted signer) {
			t.Helper()
			write(t, a+AttestationSuffix, strings.Replace(attestation("aspis-linux-amd64", digest("binary bytes\n")), "Statement/v1", "Statement/v0.1", 1))
			trusted.sign(t, a+AttestationSuffix)
		}, "attestation type"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			artifact, policy, trusted := fixture(t)
			tc.break_(t, artifact, trusted)
			_, err := Verify(artifact, KindBinary, policy)
			if !errors.Is(err, ErrVerification) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected a verification error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestVerifyModes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bare := filepath.Join(dir, "bare")
	write(t, bare, "no sidecars\n")

	optional := DefaultPolicy()
	rep, err := Verify(bare, KindBinary, optional)
	if err != nil || rep.Checksum.Present || rep.Signature.Present || rep.Attestation.Present {
		t.Fatalf("expected an unadorned artifact to pass under optional, got %+v %v", rep, err)
	}

	off := Policy{Checksum: ModeOff, Signature: ModeOff, Attestation: ModeOff}
	write(t, bare+ChecksumSuffix, digest("wrong")+"\n")
	_, err = Verify(bare, KindBinary, off)
	if err != nil {
		t.Fatalf("expected off to ignore a broken sidecar, got %v", err)
	}
	_, err = Verify(bare, KindBinary, optional)
	if !errors.Is(err, ErrVerification) {
		t.Fatalf("expected optional to refuse a present broken sidecar, got %v", err)
	}

	required := Policy{Checksum: ModeOff, Signature: ModeRequired, Attestation: ModeOff}
	_, err = Verify(bare, KindBinary, required)
	if !errors.Is(err, ErrVerification) || !strings.Contains(err.Error(), "required and absent") {
		t.Fatalf("expected required to refuse an absent sidecar, got %v", err)
	}
}

func TestLoadPolicy(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	p, err := LoadPolicy(filepath.Join(dir, "absent.yaml"))
	if err != nil || p != DefaultPolicy() {
		t.Fatalf("expected the default policy for a missing file, got %+v %v", p, err)
	}

	cfg := filepath.Join(dir, "config.yaml")
	write(t, cfg, "verify:\n  truststore: /x/keys.asc\n  signature: required\n")
	p, err = LoadPolicy(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if p.Truststore != "/x/keys.asc" || p.Signature != ModeRequired || p.Checksum != ModeOptional {
		t.Fatalf("expected an overlay on the default, got %+v", p)
	}

	write(t, cfg, "verify:\n  attestation: requird\n")
	_, err = LoadPolicy(cfg)
	if !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected a typo to be refused, got %v", err)
	}

	write(t, cfg, "verify: [\n")
	_, err = LoadPolicy(cfg)
	if err == nil {
		t.Fatal("expected malformed yaml to be refused")
	}
}

func TestLoadConfigReadsTheCommitPolicy(t *testing.T) {
	t.Parallel()

	cfg := filepath.Join(t.TempDir(), "config.yaml")
	write(t, cfg, "commit:\n  require_signing: true\n")
	c, err := LoadConfig(cfg)
	if err != nil || !c.Commit.RequireSigning || c.Verify != DefaultPolicy() {
		t.Fatalf("expected signing required and default verification, got %+v %v", c, err)
	}

	write(t, cfg, "commit:\n  identity:\n    name: Nik Ogura\n    email: nik@example.com\n")
	c, err = LoadConfig(cfg)
	if err != nil || c.Commit.Identity != (Identity{Name: "Nik Ogura", Email: "nik@example.com"}) {
		t.Fatalf("expected the pinned identity, got %+v %v", c.Commit, err)
	}

	write(t, cfg, "commit:\n  identity:\n    name: Nik Ogura\n")
	_, err = LoadConfig(cfg)
	if !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected a half identity to be refused, got %v", err)
	}

	write(t, cfg, "commit:\n  signing_key: ABCDEF0123456789\ntools:\n  gnupg_home: /home/nik/.gnupg\n")
	c, err = LoadConfig(cfg)
	if err != nil || c.Commit.SigningKey != "ABCDEF0123456789" || c.Tools.GNUPGHome != "/home/nik/.gnupg" {
		t.Fatalf("expected the signing key and keyring to be read, got %+v %v", c, err)
	}

	write(t, cfg, "tools:\n  gnupg_home: .gnupg\n")
	_, err = LoadConfig(cfg)
	if !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected a relative keyring path to be refused, got %v", err)
	}

	write(t, cfg, "tools:\n  gh: gh\n")
	_, err = LoadConfig(cfg)
	if !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected a relative gh path to be refused, got %v", err)
	}

	write(t, cfg, "verify:\n  source_repository:\n    binary: https://github.com/nikogura/aspis\n")
	c, err = LoadConfig(cfg)
	if err != nil || c.Verify.SourceRepository.For(KindBinary) != "https://github.com/nikogura/aspis" || c.Verify.SourceRepository.For(KindRules) != "" {
		t.Fatalf("expected a per-kind source, got %+v %v", c.Verify.SourceRepository, err)
	}
}

func TestLoadConfigIsStrictAndPinsTools(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	write(t, cfg, "commit:\n  require-signing: true\n")
	_, err := LoadConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "require-signing") {
		t.Fatalf("expected the misspelled key to be refused by name, got %v", err)
	}

	write(t, cfg, "tools:\n  git: git\n")
	_, err = LoadConfig(cfg)
	if !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected a relative tool path to be refused, got %v", err)
	}

	c, err := LoadConfig(filepath.Join(dir, "absent.yaml"))
	if err != nil || c.Tools != DefaultTools() {
		t.Fatalf("expected default tools, got %+v %v", c.Tools, err)
	}
}

func TestLoadConfigTreatsAnEmptyFileAsDefaults(t *testing.T) {
	t.Parallel()

	cfg := filepath.Join(t.TempDir(), "config.yaml")
	write(t, cfg, "# comments only\n")
	c, err := LoadConfig(cfg)
	if err != nil || c.Verify != DefaultPolicy() || c.Tools != DefaultTools() {
		t.Fatalf("expected defaults from a comments-only file, got %+v %v", c, err)
	}
}

// TestLoadConfigIsOneDocument: a second document would drop require_signing and every setting
// beside it, so the system configuration is refused rather than read in part.
func TestLoadConfigIsOneDocument(t *testing.T) {
	t.Parallel()

	cfg := filepath.Join(t.TempDir(), "config.yaml")
	write(t, cfg, "tools:\n  git: /usr/bin/git\n---\ncommit:\n  require_signing: true\n")
	_, err := LoadConfig(cfg)
	if !errors.Is(err, ErrMultipleDocuments) {
		t.Fatalf("expected a second document to be refused, got %v", err)
	}
}
