// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package verify

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
)

// StatementTypeV1 is the in-toto statement type accepted. Earlier versions are refused.
const StatementTypeV1 = "https://in-toto.io/Statement/v1"

// PredicateTypeSLSAProvenanceV1 is the predicate an artifact's attestation must carry.
const PredicateTypeSLSAProvenanceV1 = "https://slsa.dev/provenance/v1"

// Kind is the role an artifact plays, and so the names its attestation may call it. The digest
// proves which bytes were attested; the name proves what they were attested as, so a rule set
// attested by the same key cannot be installed and verified as the binary, nor any attested
// YAML as the rules. Each kind accepts the names the release publishes that kind under.
type Kind string

const (
	// KindBinary is the proctor itself: aspis, or aspis-<os>-<arch> as the release names it.
	KindBinary Kind = "binary"
	// KindRules is a rule set: aspis-rules-<set>.yaml as the release names it. An operator's
	// own set is attested under the same shape.
	KindRules Kind = "rules"
)

//nolint:gochecknoglobals // fixed name shapes per kind
var kindNames = map[Kind]*regexp.Regexp{
	KindBinary: regexp.MustCompile(`^aspis(-[a-z0-9]+-[a-z0-9]+)?$`),
	KindRules:  regexp.MustCompile(`^aspis-rules-[A-Za-z0-9._-]+\.yaml$`),
}

// accepts reports whether name is one this kind of artifact is published under.
func (k Kind) accepts(name string) (ok bool) {
	re, known := kindNames[k]
	ok = known && re.MatchString(name)
	return ok
}

// Subject is one artifact an in-toto statement is about.
type Subject struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

// Statement is an in-toto statement. Of the predicate, only the source of the build is read,
// when the policy asks for it; the rest is carried for a policy engine to interpret.
type Statement struct {
	Type          string          `json:"_type"`
	PredicateType string          `json:"predicateType"`
	Subject       []Subject       `json:"subject"`
	Predicate     json.RawMessage `json:"predicate"`
}

// provenance is the part of a SLSA v1 predicate that names where the build came from, as
// GitHub's attestations record it.
type provenance struct {
	BuildDefinition struct {
		ExternalParameters struct {
			Workflow struct {
				Repository string `json:"repository"`
			} `json:"workflow"`
		} `json:"externalParameters"`
	} `json:"buildDefinition"`
}

// checkAttestation verifies the attestation's own detached signature, then its shape, then
// that the artifact is among its subjects at this digest under a name of this kind, and, when
// the policy names a source repository, that the build came from there.
func checkAttestation(truststore string, artifact string, kind Kind, sha string, source string, attestation []byte) (err error) {
	sigPath := artifact + AttestationSuffix + SignatureSuffix
	var signature []byte
	signature, err = os.ReadFile(sigPath) //nolint:gosec // sidecars sit beside the operator-supplied artifact
	if err != nil {
		err = fmt.Errorf("attestation signature %s: %w", sigPath, err)
		return err
	}
	_, err = checkSignature(truststore, attestation, signature)
	if err != nil {
		err = fmt.Errorf("attestation signature: %w", err)
		return err
	}
	var stmt Statement
	err = json.Unmarshal(attestation, &stmt)
	if err != nil {
		err = fmt.Errorf("attestation is not an in-toto statement: %w", err)
		return err
	}
	err = stmt.Bind(kind, sha, source)
	return err
}

// Bind checks that the statement is the accepted type and predicate, that one of its subjects
// carries sha256 sha, that the subject's name is one the kind is published under, and, when
// source is set, that the predicate records a build from that repository. A statement may name
// several subjects, as a release attestation names every asset at once; the artifact is found
// among them by digest, since that is the one thing about it the installer cannot rename.
func (s Statement) Bind(kind Kind, sha string, source string) (err error) {
	if s.Type != StatementTypeV1 {
		err = fmt.Errorf("attestation type %q, want %s", s.Type, StatementTypeV1)
		return err
	}
	if s.PredicateType != PredicateTypeSLSAProvenanceV1 {
		err = fmt.Errorf("attestation predicate %q, want %s", s.PredicateType, PredicateTypeSLSAProvenanceV1)
		return err
	}
	if len(s.Subject) == 0 {
		err = errors.New("attestation names no subject")
		return err
	}
	var found *Subject
	for i := range s.Subject {
		if s.Subject[i].Digest["sha256"] == sha {
			found = &s.Subject[i]
			break
		}
	}
	if found == nil {
		err = fmt.Errorf("attestation names no subject with sha256 %s; it is about other artifacts", sha)
		return err
	}
	if !kind.accepts(found.Name) {
		err = fmt.Errorf("attestation subject %q is not a name a %s is published under", found.Name, kind)
		return err
	}
	if source != "" {
		err = s.from(source)
	}
	return err
}

// from checks that the predicate records a build from the named repository.
func (s Statement) from(source string) (err error) {
	var p provenance
	err = json.Unmarshal(s.Predicate, &p)
	if err != nil {
		err = fmt.Errorf("attestation predicate is not readable provenance: %w", err)
		return err
	}
	got := p.BuildDefinition.ExternalParameters.Workflow.Repository
	if got != source {
		err = fmt.Errorf("attestation records a build from %q, want %q", got, source)
		return err
	}
	return err
}
