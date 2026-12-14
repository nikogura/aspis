// Copyright 2026 Nik Ogura. Licensed under the Apache License, Version 2.0.
// See the LICENSE file for the full text.

// Command aspis is a proctor for changes: it runs a repository's own checks and the
// standards those checks cannot express, and commits only on green.
package main

import "github.com/nikogura/aspis/cmd"

func main() {
	cmd.Execute()
}
