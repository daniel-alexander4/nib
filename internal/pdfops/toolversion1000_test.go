package pdfops

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTheNewestOfSeveralInstallsIsTheOneRun — /pending 1000. Ghostscript on Windows lives in `gs\gs<version>\bin`, and
// the glob's matches were taken in lexical order: 10.02.1 ran beside 10.04.0, and 9.27 (refused too old) beside 9.56.
// Fake installs stand in for both pairs; the newest is found in each.
func TestTheNewestOfSeveralInstallsIsTheOneRun(t *testing.T) {
	for _, c := range []struct {
		versions []string
		want     string
	}{
		{[]string{"gs10.02.1", "gs10.04.0"}, "gs10.04.0"},
		{[]string{"gs9.27", "gs9.56"}, "gs9.56"},
		{[]string{"gs9.56", "gs10.02.1", "gs9.27"}, "gs10.02.1"},
	} {
		dir := t.TempDir()
		for _, v := range c.versions {
			bin := filepath.Join(dir, "gs", v, "bin")
			if err := os.MkdirAll(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bin, "gswin64c.exe"), []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		got := lookTool(nil, []string{filepath.Join(dir, "gs", "gs*", "bin", "gswin64c.exe")})
		if want := filepath.Join(dir, "gs", c.want, "bin", "gswin64c.exe"); got != want {
			t.Errorf("installs %v: found %s, want %s", c.versions, got, want)
		}
	}
	for _, c := range [][2]string{{"gs9.9", "gs9.10"}, {"a2b", "a10b"}, {"x", "x1"}} {
		if !versionLess(c[0], c[1]) || versionLess(c[1], c[0]) {
			t.Errorf("versionLess(%q, %q) is not the numeric order", c[0], c[1])
		}
	}
}
