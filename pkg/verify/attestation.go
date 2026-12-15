// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package verify

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// StatementTypeV1 is the in-toto statement type accepted. Earlier versions are refused.
const StatementTypeV1 = "https://in-toto.io/Statement/v1"

// PredicateTypeSLSAProvenanceV1 is the predicate an artifact's attestation must carry.
const PredicateTypeSLSAProvenanceV1 = "https://slsa.dev/provenance/v1"

// Subject is one artifact an in-toto statement is about.
type Subject struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

// Statement is an in-toto statement. The predicate is carried, not interpreted: aspis binds
// and authenticates; a policy engine reads provenance.
type Statement struct {
	Type          string          `json:"_type"`
	PredicateType string          `json:"predicateType"`
	Subject       []Subject       `json:"subject"`
	Predicate     json.RawMessage `json:"predicate"`
}

// checkAttestation verifies the attestation's own detached signature, then its shape, then
// that its single subject is this artifact at this digest. A statement about another digest is
// a statement about another artifact and is refused.
func checkAttestation(truststore string, artifact string, sha string, attestation []byte) (err error) {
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
	err = stmt.Bind(sha)
	return err
}

// Bind checks that the statement is the accepted type and predicate, names exactly one
// subject, and that the subject's sha256 is sha. The subject's name is not compared: the
// digest already identifies the bytes, and install renames every artifact it places, the
// release binary to aspis and a house rule set to rules.yaml, so a name check would refuse
// exactly the attestations an operator went to the trouble of making.
func (s Statement) Bind(sha string) (err error) {
	if s.Type != StatementTypeV1 {
		err = fmt.Errorf("attestation type %q, want %s", s.Type, StatementTypeV1)
		return err
	}
	if s.PredicateType != PredicateTypeSLSAProvenanceV1 {
		err = fmt.Errorf("attestation predicate %q, want %s", s.PredicateType, PredicateTypeSLSAProvenanceV1)
		return err
	}
	if len(s.Subject) != 1 {
		err = fmt.Errorf("attestation names %d subjects, want exactly one", len(s.Subject))
		return err
	}
	subject := s.Subject[0]
	digest := subject.Digest["sha256"]
	if digest == "" {
		err = errors.New("attestation subject carries no sha256 digest")
		return err
	}
	if digest != sha {
		err = fmt.Errorf("attestation is bound to sha256 %s, artifact is %s", digest, sha)
		return err
	}
	return err
}
