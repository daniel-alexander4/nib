package server

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"nib/internal/pdfops"
)

// TestTheHelperPageLinksAreTheVendors — Settings → Helper Programs links each program to its site, written in the page
// (ADR-039: no response chooses where the page navigates). The page and `MissingTool.Vendor` are two spellings of one
// fact, so this holds them equal, and holds that the key the status sends (`toolKey`) names a section that exists
// (ADR-218).
func TestTheHelperPageLinksAreTheVendors(t *testing.T) {
	b, err := os.ReadFile("../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	// Every tool the refusals can name, by the enumeration itself, not a hand list (/pending 976): a constant with no
	// Key ends the walk, and is a defect of its own.
	n := 0
	for tool := pdfops.ToolNone + 1; tool.Key() != ""; tool++ {
		n++
		re := regexp.MustCompile(`(?s)<div class="setrow helper" id="helper-` + regexp.QuoteMeta(tool.Key()) + `">.*?<a href="([^"]+)"`)
		m := re.FindStringSubmatch(html)
		if m == nil {
			t.Errorf("the Helper Programs page has no section for %s (helper-%s)", tool.Name(), tool.Key())
			continue
		}
		if m[1] != tool.Vendor() {
			t.Errorf("the page links %s to %q, and its refusals to %q", tool.Name(), m[1], tool.Vendor())
		}
	}
	if n < 5 {
		t.Fatalf("the enumeration reached %d tools; at least five have sections", n)
	}
	if !regexp.MustCompile(`id="helper-scanner"`).MatchString(html) {
		t.Error("the page has no section for scanimage, which Scan… needs")
	}
}

// TestTheHelperFlagsAreStatusFields — /pending 976. `HELPERS` (web/app.js) names, for each Helper Programs section, the
// status answer's field that says the program was found; a renamed json tag leaves the indicator saying "Not found"
// for ever, and nothing else reads the pair. Every flag is a boolean field of the status answer, and every section key
// is a tool the refusals name or the scanner.
func TestTheHelperFlagsAreStatusFields(t *testing.T) {
	b, err := os.ReadFile("../../web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	checkHelperFlags(t, string(b))
}

func checkHelperFlags(t *testing.T, src string) {
	t.Helper()
	m := regexp.MustCompile(`(?m)^const HELPERS = \{([^}]*)\};`).FindStringSubmatch(src)
	if m == nil {
		t.Fatal("web/app.js has no `const HELPERS = { … };` line")
	}
	bools := map[string]bool{}
	st := reflect.TypeOf(statusResponse{})
	for i := 0; i < st.NumField(); i++ {
		f := st.Field(i)
		if f.Type.Kind() == reflect.Bool {
			bools[strings.Split(f.Tag.Get("json"), ",")[0]] = true
		}
	}
	keys := map[string]bool{"scanner": true}
	for tool := pdfops.ToolNone + 1; tool.Key() != ""; tool++ {
		keys[tool.Key()] = true
	}
	pairs := regexp.MustCompile(`(\w+):\s*'(\w+)'`).FindAllStringSubmatch(m[1], -1)
	if len(pairs) < len(keys) {
		t.Errorf("HELPERS names %d programs, and %d have sections", len(pairs), len(keys))
	}
	for _, p := range pairs {
		if !keys[p[1]] {
			t.Errorf("HELPERS names %q, which is no tool's key and not the scanner", p[1])
		}
		if !bools[p[2]] {
			t.Errorf("HELPERS reads %q for %s, which is no boolean field of the status answer", p[2], p[1])
		}
	}
}
