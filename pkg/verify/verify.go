// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package verify

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"
)

// Sidecar suffixes. The checksum, signature, and attestation of an artifact sit beside it,
// named after it, as dbt publishes them.
const (
	ChecksumSuffix    = ".sha256"
	SignatureSuffix   = ".asc"
	AttestationSuffix = ".att.json"
)

// ErrVerification is returned, wrapped, when an artifact fails any leg.
var ErrVerification = errors.New("verification failed")

// Leg is the outcome of one verification leg.
type Leg struct {
	Mode    Mode
	Present bool
	OK      bool
}

// Report is the outcome of verifying one artifact.
type Report struct {
	Artifact    string
	SHA256      string
	Checksum    Leg
	Signature   Leg
	Attestation Leg
	// Signer is the identity that signed the artifact, when the signature leg verified.
	Signer string
}

// Verify runs every leg the policy enables against the artifact at path, which plays the role
// kind. It returns an error when a required sidecar is absent or any present sidecar fails. The
// report is filled as far as verification got.
func Verify(path string, kind Kind, policy Policy) (rep Report, err error) {
	var data []byte
	data, err = os.ReadFile(path) //nolint:gosec // the artifact path is operator-supplied by design
	if err != nil {
		err = fmt.Errorf("%w: cannot read %s: %w", ErrVerification, path, err)
		rep.Artifact = path
		return rep, err
	}
	rep, err = VerifyBytes(path, data, kind, policy)
	return rep, err
}

// VerifyBytes verifies data as the artifact at path, whose sidecars sit beside path, in the
// role kind. A caller that goes on to use the bytes passes the same buffer it verified, so what
// was checked is what is used.
func VerifyBytes(path string, data []byte, kind Kind, policy Policy) (rep Report, err error) {
	rep.Artifact = path
	sum := sha256.Sum256(data)
	rep.SHA256 = hex.EncodeToString(sum[:])

	rep.Checksum, err = runLeg(policy.Checksum, path+ChecksumSuffix, func(sidecar []byte) (legErr error) {
		legErr = checkChecksum(sidecar, rep.SHA256)
		return legErr
	})
	if err != nil {
		return rep, err
	}
	rep.Signature, err = runLeg(policy.Signature, path+SignatureSuffix, func(sidecar []byte) (legErr error) {
		rep.Signer, legErr = checkSignature(policy.Truststore, data, sidecar)
		return legErr
	})
	if err != nil {
		return rep, err
	}
	rep.Attestation, err = runLeg(policy.Attestation, path+AttestationSuffix, func(sidecar []byte) (legErr error) {
		legErr = checkAttestation(policy.Truststore, path, kind, rep.SHA256, policy.SourceRepository.For(kind), sidecar)
		return legErr
	})
	if err != nil {
		return rep, err
	}
	return rep, err
}

// runLeg applies the mode: off never reads the sidecar; optional and required read it and
// run the check; required also refuses its absence.
func runLeg(mode Mode, sidecar string, check func(sidecar []byte) (err error)) (leg Leg, err error) {
	leg.Mode = mode
	if mode == ModeOff {
		return leg, err
	}
	var data []byte
	data, err = os.ReadFile(sidecar) //nolint:gosec // sidecars sit beside the operator-supplied artifact
	if errors.Is(err, os.ErrNotExist) {
		err = nil
		if mode == ModeRequired {
			err = fmt.Errorf("%w: %s is required and absent", ErrVerification, sidecar)
		}
		return leg, err
	}
	if err != nil {
		err = fmt.Errorf("%w: cannot read %s: %w", ErrVerification, sidecar, err)
		return leg, err
	}
	leg.Present = true
	err = check(data)
	if err != nil {
		err = fmt.Errorf("%w: %s: %w", ErrVerification, sidecar, err)
		return leg, err
	}
	leg.OK = true
	return leg, err
}

// checkChecksum accepts the sha256sum formats: a bare hex digest, or digest followed by a
// filename.
func checkChecksum(sidecar []byte, want string) (err error) {
	fields := strings.Fields(string(sidecar))
	if len(fields) == 0 {
		err = errors.New("checksum file is empty")
		return err
	}
	got := strings.ToLower(fields[0])
	if got != want {
		err = fmt.Errorf("checksum %s does not match artifact %s", got, want)
		return err
	}
	return err
}

// checkSignature verifies an armored detached signature over data by an identity in the
// truststore and returns that identity's name. The truststore holds any number of armored
// public key blocks; each is read on its own, since a combined keyring is not checked across
// blocks.
func checkSignature(truststore string, data []byte, signature []byte) (signer string, err error) {
	var blocks []string
	blocks, err = readTruststore(truststore)
	if err != nil {
		return signer, err
	}
	var lastErr error
	for _, block := range blocks {
		var entities openpgp.EntityList
		entities, err = openpgp.ReadArmoredKeyRing(strings.NewReader(block))
		if err != nil {
			err = fmt.Errorf("truststore %s holds an unreadable key block: %w", truststore, err)
			return signer, err
		}
		entity, checkErr := openpgp.CheckArmoredDetachedSignature(entities, bytes.NewReader(data), bytes.NewReader(signature), nil)
		if checkErr == nil && entity != nil {
			signer = primaryName(entity)
			return signer, err
		}
		lastErr = checkErr
	}
	err = fmt.Errorf("signature is not by an identity in the truststore (last: %w)", lastErr)
	return signer, err
}

func primaryName(entity *openpgp.Entity) (name string) {
	for _, id := range entity.Identities {
		name = id.Name
		return name
	}
	return name
}

// readTruststore splits the armored file into its public key blocks.
func readTruststore(path string) (blocks []string, err error) {
	if path == "" {
		err = errors.New("no truststore configured")
		return blocks, err
	}
	var data []byte
	data, err = os.ReadFile(path) //nolint:gosec // the truststore path is operator-supplied by design
	if err != nil {
		err = fmt.Errorf("cannot read truststore %s: %w", path, err)
		return blocks, err
	}
	// Blocks are split on the END marker as a substring, so a truststore assembled by
	// concatenating exported keys without newlines between them still reads correctly.
	const end = "-----END PGP PUBLIC KEY BLOCK-----"
	for _, part := range strings.SplitAfter(string(data), end) {
		if !strings.Contains(part, end) {
			continue
		}
		blocks = append(blocks, strings.TrimSpace(part)+"\n")
	}
	if len(blocks) == 0 {
		err = fmt.Errorf("truststore %s holds no public key block", path)
		return blocks, err
	}
	return blocks, err
}
