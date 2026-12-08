//go:build !unix

package wtest

import "os/exec"

// ownGroup on a system with no POSIX process groups keeps exec's own cancel, which kills the program it started.
// Declared gap (ADR-009's platform split): a child that program started (java under an `epubcheck` wrapper) is not
// killed with it; the caller's WaitDelay still closes the pipes, so the test returns at its timeout.
func ownGroup(cmd *exec.Cmd) {}
