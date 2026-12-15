// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nikogura/aspis/pkg/verify"
)

func runVerifyCommand(t *testing.T, args ...string) (out string, err error) {
	resetCommandState()
	t.Helper()
	var buf bytes.Buffer
	rootCmd.SetOut(&buf)
	rootCmd.SetErr(&buf)
	rootCmd.SetArgs(append([]string{"verify"}, args...))
	err = rootCmd.Execute()
	out = buf.String()
	return out, err
}

func TestVerifyArtifactsUnderInstalledPolicy(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "tool")
	err := os.WriteFile(artifact, []byte("bytes\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("bytes\n"))
	err = os.WriteFile(artifact+verify.ChecksumSuffix, []byte(hex.EncodeToString(sum[:])+"\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	previous := installedConfig
	installedConfig = filepath.Join(dir, "absent.yaml")
	t.Cleanup(func() { installedConfig = previous })

	out, err := runVerifyCommand(t, artifact)
	if err != nil || !strings.Contains(out, "checksum=verified") || !strings.Contains(out, "signature=absent") {
		t.Fatalf("expected the checksum verified and the signature absent, got %v\n%s", err, out)
	}

	err = os.WriteFile(artifact+verify.ChecksumSuffix, []byte("0000\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = runVerifyCommand(t, artifact)
	if !errors.Is(err, verify.ErrVerification) {
		t.Fatalf("expected a broken checksum to fail verification, got %v", err)
	}
}

func TestVerifyInstalledProctorUsesTrustCheck(t *testing.T) {
	called := false
	previous := trustCheck
	trustCheck = func(_ context.Context, _ io.Writer) (rules []byte, cfg verify.Config, err error) {
		called = true
		return rules, cfg, err
	}
	t.Cleanup(func() { trustCheck = previous })
	out, err := runVerifyCommand(t)
	if err != nil || !called || !strings.Contains(out, "trusted") {
		t.Fatalf("expected the trust check to run and report, got %v\n%s", err, out)
	}
}
