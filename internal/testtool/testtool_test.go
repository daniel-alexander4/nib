package testtool

import (
	"os/exec"
	"testing"
	"time"
)

// TestAToolStillRunningWhenItsTestEndsIsKilled — the deadline is the test's end, not only Limit: a tool left
// running by a test that returns is stopped before the test's cleanups wait on it.
func TestAToolStillRunningWhenItsTestEndsIsKilled(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("no sleep on PATH")
	}
	var waited error
	start := time.Now()
	t.Run("leaves a tool running", func(t *testing.T) {
		cmd := Command(t, "sleep", "30")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { waited = cmd.Wait() })
	})
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("the tool outlived its test by %v", d)
	}
	if waited == nil {
		t.Error("the tool exited cleanly: it was not stopped, it finished")
	}
}
