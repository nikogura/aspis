// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

package repo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ErrUntrustedProctor is returned, wrapped, when a file the gate depends on is one the author
// of the change could have rewritten.
var ErrUntrustedProctor = errors.New("untrusted proctor")

// TrustedPath reports whether the file at path, which the gate depends on, may be trusted to
// judge a change rooted at root on behalf of the user uid. The file must not live inside the
// repository under judgement, must not be owned by the invoking user, and must not be writable
// by group or others. This holds for the binary, the rule set, the system configuration, and
// the truststore alike: a proctor the examinee can rebuild is no proctor.
func TrustedPath(path string, root string, uid int) (err error) {
	var resolved string
	resolved, err = filepath.EvalSymlinks(path)
	if err != nil {
		err = fmt.Errorf("%w: cannot resolve %s: %w", ErrUntrustedProctor, path, err)
		return err
	}
	var absRoot string
	absRoot, err = filepath.EvalSymlinks(root)
	if err != nil {
		err = fmt.Errorf("%w: cannot resolve %s: %w", ErrUntrustedProctor, root, err)
		return err
	}
	if resolved == absRoot || strings.HasPrefix(resolved, absRoot+string(filepath.Separator)) {
		err = fmt.Errorf("%w: %s is inside the repository under judgement", ErrUntrustedProctor, resolved)
		return err
	}
	var info os.FileInfo
	info, err = os.Stat(resolved)
	if err != nil {
		err = fmt.Errorf("%w: cannot stat %s: %w", ErrUntrustedProctor, resolved, err)
		return err
	}
	if info.Mode().Perm()&0o022 != 0 {
		err = fmt.Errorf("%w: %s is writable by group or others", ErrUntrustedProctor, resolved)
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		err = fmt.Errorf("%w: cannot read the owner of %s", ErrUntrustedProctor, resolved)
		return err
	}
	if int(stat.Uid) == uid {
		err = fmt.Errorf("%w: %s is owned by the invoking user and could be rewritten", ErrUntrustedProctor, resolved)
		return err
	}
	return err
}
