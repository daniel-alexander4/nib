package nib

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// /pending 959 — a test's outside tool starts with a deadline. A bare exec.Command of soffice held
// `internal/pdfops` for 31 minutes on a loaded machine, and two more runs died at the package's
// -timeout with no named cause. `internal/testtool.Command` kills the tool at its test's end or after
// testtool.Limit. This refuses a bare start of the tools that hang: LibreOffice, Ghostscript, and
// Poppler's pdftotext and pdftoppm. A start that holds no testing.TB says so on the line above with
// `//testtool:exempt — <why>`. veraPDF, node, python, git, go and the repo's own scripts are not
// covered (declared in the item).
var bareOutsideTool = regexp.MustCompile(`exec\.Command\((?:libreOfficePath\(\)|ghostscriptPath\(\)|soffice\b|"soffice"|"libreoffice"|"gs"|"pdftotext"|"pdftoppm"|txt\b)`)

func bareOutsideToolStarts(src string) []int {
	var lines []int
	all := strings.Split(src, "\n")
	for i, l := range all {
		if !bareOutsideTool.MatchString(l) {
			continue
		}
		if i > 0 && strings.Contains(all[i-1], "//testtool:exempt") {
			continue
		}
		lines = append(lines, i+1)
	}
	return lines
}

func TestEveryOutsideToolATestStartsHasADeadline(t *testing.T) {
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "dist", ".claude", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, "_test.go") || p == "outsidetooldeadline_test.go" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, n := range bareOutsideToolStarts(string(b)) {
			t.Errorf("%s:%d starts an outside tool with no deadline: use testtool.Command(t, …), or mark it //testtool:exempt with the reason", p, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheOutsideToolScanSeesABareStart(t *testing.T) {
	for _, c := range []struct {
		src  string
		want int
	}{
		{"\tout, err := exec.Command(\"pdftotext\", p, \"-\").Output()", 1},
		{"\tcmd := exec.Command(libreOfficePath(), \"--headless\")", 1},
		{"\tcmd := exec.Command(ghostscriptPath(), \"-dBATCH\")", 1},
		{"\tcmd := exec.Command(soffice, \"-env:x\")", 1},
		{"\tout, err := testtool.Command(t, \"pdftotext\", p, \"-\").Output()", 0},
		{"\t//testtool:exempt — no TB\n\tout, err := exec.Command(\"pdftoppm\", in).Output()", 0},
		{"\tout, err := exec.Command(\"git\", \"log\").Output()", 0},
	} {
		if got := len(bareOutsideToolStarts(c.src)); got != c.want {
			t.Errorf("%q: %d bare starts, want %d", c.src, got, c.want)
		}
	}
}
