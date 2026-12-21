package pdfops

import (
	"errors"
	"fmt"
	"testing"
)

// nestedFormsDocument is one page drawing a Form XObject that draws another, `forms` deep, the innermost showing
// `text`. Each form costs the walk about four levels (stream, dictionary, /Resources, /XObject), so eight forms put the
// innermost content past the depth-16 cut rules 7 and 8 stop at.
func nestedFormsDocument(forms int, text string) []byte {
	stream := func(dict, body string) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(body), body)
	}
	objs := map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /XObject << /X 5 0 R >> >> /Contents 4 0 R >>",
		4: stream("", "/X Do"),
	}
	font := 5 + forms
	objs[font] = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"
	for i := 0; i < forms; i++ {
		n := 5 + i
		if i == forms-1 {
			objs[n] = stream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 612 792] /Resources << /Font << /F1 %d 0 R >> >>", font),
				fmt.Sprintf("BT /F1 12 Tf 72 700 Td (%s) Tj ET", text))
			continue
		}
		objs[n] = stream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 612 792] /Resources << /XObject << /X %d 0 R >> >>", n+1), "/X Do")
	}
	return assembleFixture(objs)
}

// TestRuleNineFollowsContentPastTheOldDepthCut — /pending 967. Rules 7 and 8 hashed `#depth` past 16 levels, so a
// change eight forms down did not move the digest; rule 9 follows it.
func TestRuleNineFollowsContentPastTheOldDepthCut(t *testing.T) {
	a, b := nestedFormsDocument(8, "pay 1000"), nestedFormsDocument(8, "pay 9000")
	digest := func(pdf []byte, rule int) string {
		t.Helper()
		d, _, err := contentDigestAt(pdf, rule)
		if err != nil {
			t.Fatalf("rule %d: %v", rule, err)
		}
		return d
	}
	if digest(a, 8) != digest(b, 8) {
		t.Fatal("stimulus: rule 8 moved with the innermost form's text, so it is not past rule 8's cut and shows nothing")
	}
	if digest(a, 7) != digest(b, 7) {
		t.Fatal("stimulus: rule 7 moved with the innermost form's text")
	}
	if digest(a, 9) == digest(b, 9) {
		t.Error("rule 9 did not move when the text eight forms deep changed")
	}
	if _, st, _ := contentDigestAt(a, 9); st.maxDepth <= 16 {
		t.Errorf("rule 9's walk reached depth %d, want past 16", st.maxDepth)
	}
	// And shallow content moves both, so the two rules agree where rule 8 could see.
	if digest(nestedFormsDocument(1, "pay 1000"), 8) == digest(nestedFormsDocument(1, "pay 9000"), 8) {
		t.Error("control: rule 8 did not move with one form's text")
	}
}

// TestRuleNineRefusesAWalkPastItsBounds — /pending 967. Past either bound the digest is refused, never computed over
// part of the document; under the bounds the same document digests (the paired positive, in the same run).
func TestRuleNineRefusesAWalkPastItsBounds(t *testing.T) {
	pdf := nestedFormsDocument(8, "pay 1000")
	_, st, err := contentDigestAt(pdf, 9)
	if err != nil {
		t.Fatalf("under the shipped bounds: %v", err)
	}
	for _, c := range []struct {
		name  string
		lower func() func()
	}{
		{"depth", func() func() {
			old := digestDepthCeiling
			digestDepthCeiling = st.maxDepth - 1
			return func() { digestDepthCeiling = old }
		}},
		{"nodes", func() func() {
			old := digestNodeBudget
			digestNodeBudget = st.nodes - 1
			return func() { digestNodeBudget = old }
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			restore := c.lower()
			defer restore()
			if d, _, err := contentDigestAt(pdf, 9); !errors.Is(err, ErrDigestUnaffordable) {
				t.Errorf("a walk one past its %s bound: digest %q, err %v — want ErrDigestUnaffordable", c.name, d, err)
			}
			// At the bound exactly, it digests.
			restore()
			if c.name == "depth" {
				digestDepthCeiling = st.maxDepth
			} else {
				digestNodeBudget = st.nodes
			}
			if _, _, err := contentDigestAt(pdf, 9); err != nil {
				t.Errorf("a walk exactly at its %s bound: %v", c.name, err)
			}
		})
	}
	// Rule 8 keeps its cut and no bound, byte for byte.
	old := digestNodeBudget
	digestNodeBudget = 1
	defer func() { digestNodeBudget = old }()
	if _, _, err := contentDigestAt(pdf, 8); err != nil {
		t.Errorf("rule 8 under a node budget of 1: %v — rule 8 is computed as it was", err)
	}
}
