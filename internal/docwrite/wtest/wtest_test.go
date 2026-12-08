package wtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ReadBack returns the words beyond the model's, and SameWords holds them to a pinned list: an invented word standing
// where a list label was expected has the same COUNT and not the same words (/pending 941 #21).
func TestReadBackNamesTheExtraWordsAndAnInventedOneIsNotALabel(t *testing.T) {
	want := []string{"a", "b"}
	extra, ok := ReadBack("a 1. b", want)
	if !ok || !SameWords(extra, []string{"1."}) {
		t.Errorf("a label: ok=%v extra=%q", ok, extra)
	}
	extra, ok = ReadBack("a Z b", want)
	if !ok || SameWords(extra, []string{"1."}) {
		t.Errorf("an invented word passed for the label: ok=%v extra=%q", ok, extra)
	}
	if _, ok := ReadBack("b a", want); ok {
		t.Errorf("out of order passed")
	}
	if _, ok := ReadBack("a", want); ok {
		t.Errorf("a dropped word passed")
	}
	if extra, ok := ReadBack("\ufeffa b", want); !ok || len(extra) != 0 {
		t.Errorf("a byte-order mark is not a word: ok=%v extra=%q", ok, extra)
	}
	if SameWords([]string{"x"}, []string{"x", "y"}) || SameWords([]string{"x", "z"}, []string{"x", "y"}) || !SameWords(nil, nil) {
		t.Errorf("SameWords is wrong")
	}
}

// TestTheValidatorIsFoundOrNamedNotRun (PLAN-pdf-maths D12, P02.S01 T08): with no jar and nothing on PATH, with a jar
// but no java, and with a jar that is not there, FindEpubCheck says NOT RUN and why — never a validator that does not run.
func TestTheValidatorIsFoundOrNamedNotRun(t *testing.T) {
	java, javaErr := exec.LookPath("java") // before PATH is emptied
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	t.Setenv("NIB_EPUBCHECK_JAR", "")
	if v := FindEpubCheck(); !strings.Contains(v.NotRun, "no validator") {
		t.Errorf("no jar and nothing on PATH: %+v", v)
	}
	jar := filepath.Join(empty, "epubcheck.jar")
	if err := os.WriteFile(jar, []byte("not a jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NIB_EPUBCHECK_JAR", jar)
	if v := FindEpubCheck(); !strings.Contains(v.NotRun, "java is not installed") {
		t.Errorf("a jar and no java: %+v", v)
	}
	if javaErr != nil {
		t.Log("java is not installed: the jar-that-is-not-there and jar-that-is-not-EPUBCheck cases are NOT RUN")
	} else {
		t.Setenv("PATH", filepath.Dir(java))
		t.Setenv("NIB_EPUBCHECK_JAR", filepath.Join(empty, "absent.jar"))
		if v := FindEpubCheck(); !strings.Contains(v.NotRun, "names no file") {
			t.Errorf("a jar that is not there: %+v", v)
		}
		t.Setenv("NIB_EPUBCHECK_JAR", jar)
		if v := FindEpubCheck(); !strings.Contains(v.NotRun, "did not say its version") {
			t.Errorf("a jar that is not EPUBCheck: %+v", v)
		}
	}
	if _, err := (EpubValidator{argv: []string{"true"}, NotRun: "x"}).Check(jar, time.Second); err == nil || !strings.Contains(err.Error(), "NOT RUN") {
		t.Errorf("a validator that is not there checked a file: %v", err)
	}
}

// TestTheValidatorsCountsAreRead: EPUBCheck's summary line, in its plural and singular spellings.
func TestTheValidatorsCountsAreRead(t *testing.T) {
	for line, want := range map[string][3]int{
		"Messages: 0 fatals / 0 errors / 0 warnings / 0 infos": {0, 0, 0},
		"Messages: 1 fatal / 2 errors / 1 warning / 0 infos":   {1, 2, 1},
		"Messages: 0 fatals / 1 error / 3 warnings / 0 infos":  {0, 1, 3},
	} {
		f, e, w, ok := epubCheckCountsOf("Validating…\n" + line + "\n")
		if !ok || [3]int{f, e, w} != want {
			t.Errorf("%q read as %d %d %d (%v), want %v", line, f, e, w, ok, want)
		}
	}
	if _, _, _, ok := epubCheckCountsOf("no summary"); ok {
		t.Error("an output with no summary line was read as counts")
	}
	// The summary is a line of its own, and the last one counts: a message quoting the words mid-line is not it.
	quoted := "ERROR(RSC-005): text.xhtml(3,9): Messages: 0 fatals / 0 errors / 0 warnings / 0 infos\n"
	if _, _, _, ok := epubCheckCountsOf(quoted); ok {
		t.Error("a message quoting the summary mid-line was read as the summary")
	}
	if f, e, _, ok := epubCheckCountsOf("Messages: 0 fatals / 0 errors / 0 warnings / 0 infos\nERROR(X): y\nMessages: 0 fatals / 2 errors / 0 warnings / 0 infos\n"); !ok || f+e != 2 {
		t.Errorf("the last summary line was not the one read: %d fatals %d errors (%v)", f, e, ok)
	}
	// A validator that fails and counts no error is a failure, not a pass.
	failing := EpubValidator{argv: []string{"/bin/sh", "-c", "echo 'Messages: 0 fatals / 0 errors / 0 warnings / 0 infos'; exit 1"}}
	if _, err := failing.Check("book.epub", 10*time.Second); err == nil || !strings.Contains(err.Error(), "no error counted") {
		t.Errorf("a failed run with nothing counted: %v", err)
	}
}

// TestTheValidatorRunsCountsAndTimesOut runs the validator NIB_EPUBCHECK_JAR names (NOT RUN by name without one): it
// says its version, a file that is no EPUB is counted as errors rather than passed, and a run past its timeout is an
// error, never a pass.
func TestTheValidatorRunsCountsAndTimesOut(t *testing.T) {
	v := FindEpubCheck()
	if v.NotRun != "" {
		t.Skip("EPUBCheck NOT RUN: " + v.NotRun)
	}
	if !strings.HasPrefix(v.Version, "EPUBCheck v") {
		t.Errorf("version %q", v.Version)
	}
	bad := filepath.Join(t.TempDir(), "bad.epub")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := v.Check(bad, EpubCheckTimeout)
	if err != nil || r.Fatals+r.Errors == 0 {
		t.Errorf("a file that is no EPUB: %+v, %v", r, err)
	}
	if _, err := v.Check(bad, time.Millisecond); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("a run past its timeout: %v", err)
	}
}

// TestAValidatorPastItsTimeoutIsKilledWithWhatItStarted (W1): a wrapper that starts the real work and waits on it —
// `epubcheck` is often a script that starts java — is killed with its children at the timeout, and Check returns then,
// not when a child that held the output pipe gives up.
func TestAValidatorPastItsTimeoutIsKilledWithWhatItStarted(t *testing.T) {
	marker := "61.3" + strconv.Itoa(os.Getpid()%10)
	v := EpubValidator{argv: []string{"/bin/sh", "-c", "sleep " + marker + " & wait"}}
	start := time.Now()
	_, err := v.Check(filepath.Join(t.TempDir(), "book.epub"), 500*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("a run past its timeout: %v", err)
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("Check returned %s after a 0.5 s timeout: the child held its pipe", d)
	}
	time.Sleep(200 * time.Millisecond)
	procs, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, p := range procs {
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), "sleep\x00"+marker) {
			t.Errorf("the wrapper's child outlived the timeout (%s)", p)
		}
	}
}

// TestAToolsOutputIsKeptWithinItsBound (W14): a validator that writes without end keeps its first and last capHalf
// bytes and says how much it left out; the summary line, written last, is still read.
func TestAToolsOutputIsKeptWithinItsBound(t *testing.T) {
	c := newCapped()
	line := strings.Repeat("x", 1023) + "\n"
	for i := 0; i < 2048; i++ { // 2 MiB
		c.Write([]byte(line))
	}
	c.Write([]byte("Messages: 0 fatals / 3 errors / 0 warnings / 0 infos\n"))
	out := c.String()
	if len(out) > 2*capHalf+100 {
		t.Errorf("%d bytes kept, bound %d", len(out), 2*capHalf)
	}
	if !strings.Contains(out, "bytes of output left out") {
		t.Error("the cut is not said")
	}
	if _, e, _, ok := epubCheckCountsOf(out); !ok || e != 3 {
		t.Errorf("the summary after 2 MiB: %d errors (%v)", e, ok)
	}
	small := newCapped()
	small.Write([]byte("short"))
	if small.String() != "short" {
		t.Errorf("a short output reads %q", small.String())
	}
}

// TestAMissingValidatorSkipsOnlyItsOwnSubtest (W4): with no validator, EpubCheck's "epubcheck" subtest SKIPS and the
// caller does not — the checks it ran before stay a PASS rather than reading as skipped.
func TestAMissingValidatorSkipsOnlyItsOwnSubtest(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("NIB_EPUBCHECK_JAR", "")
	var caller *testing.T
	t.Run("caller", func(t *testing.T) {
		caller = t
		EpubCheck(t, []byte("not an epub"))
	})
	if caller.Skipped() || caller.Failed() {
		t.Errorf("the caller skipped %v, failed %v: only its epubcheck subtest may skip", caller.Skipped(), caller.Failed())
	}
}

// TestAnErrorTheValidatorCountsFailsTheCaller: EpubCheck fails its caller on any error the validator counts, not only
// on a fatal, and passes a clean count. Run in a child process against a stand-in validator on PATH, because a failed
// subtest fails the test that ran it.
func TestAnErrorTheValidatorCountsFailsTheCaller(t *testing.T) {
	if os.Getenv("NIB_WTEST_EPUBCHECK_CHILD") == "1" {
		EpubCheck(t, []byte("not an epub"))
		return
	}
	for _, c := range []struct {
		name, summary string
		exit          int
		fails         bool
	}{
		{"errors and no fatal", "Messages: 0 fatals / 2 errors / 0 warnings / 0 infos", 1, true},
		{"a fatal", "Messages: 1 fatal / 0 errors / 0 warnings / 0 infos", 1, true},
		{"nothing counted but a warning", "Messages: 0 fatals / 0 errors / 1 warning / 0 infos", 0, false},
	} {
		dir := t.TempDir()
		script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'EPUBCheck v0.0.0-standin'; exit 0; fi\necho '" +
			c.summary + "'\nexit " + strconv.Itoa(c.exit) + "\n"
		if err := os.WriteFile(filepath.Join(dir, "epubcheck"), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestAnErrorTheValidatorCountsFailsTheCaller$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "NIB_WTEST_EPUBCHECK_CHILD=1", "PATH="+dir, "NIB_EPUBCHECK_JAR=")
		out, err := cmd.CombinedOutput()
		if ran := strings.Contains(string(out), "EPUBCheck RUN"); (err != nil) != c.fails || !ran {
			t.Errorf("%s: the caller failed %v (want %v), the validator ran %v:\n%s", c.name, err != nil, c.fails, ran, out)
		}
	}
}
