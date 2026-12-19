// Package testtool starts the outside programs a test drives (LibreOffice, Ghostscript, Poppler's pdftotext
// and pdftoppm) with a deadline. Tests only: nothing in a binary imports it.
//
// A bare exec.Command has none, so a tool that hangs holds its whole package until `go test`'s -timeout: on a
// loaded machine `internal/pdfops` sat 31 minutes in `soffice --convert-to` and two more runs died at 600 s and
// 3600 s with no named cause (/pending 959). Through Command the tool is killed when its test ends or after
// Limit, whichever is first, so the test fails on its own error and names the tool.
// `TestEveryOutsideToolATestStartsHasADeadline` (root package) refuses a bare start of these tools.
package testtool

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// Limit is the longest one outside tool may run under a test. The slowest measured call is a LibreOffice
// conversion at under a minute on a quiet machine; ten minutes leaves room for a loaded one.
const Limit = 10 * time.Minute

// waitDelay is how long the pipes are held open after the kill, for a tool whose children keep them.
const waitDelay = 10 * time.Second

// Command is exec.Command bounded by the test's context and Limit.
func Command(t testing.TB, name string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), Limit)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = waitDelay
	return cmd
}
