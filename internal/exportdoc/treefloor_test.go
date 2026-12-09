package exportdoc

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/docmodel/read"
)

// TestATreeDoesNotLiftTheFloor — PLAN-pdf-maths P03.S01 (grill pin; D8 while no writer emits MathML — P04 not built, /pending 1011): a formula read to a tree keeps
// the outcome the crop door gave it, and every writer writes the same bytes with the tree as without it. The stimulus
// is asserted first: the read with trees on carries at least one tree, so "the same bytes" is a statement about
// formulas that were parsed.
func TestATreeDoesNotLiftTheFloor(t *testing.T) {
	pdf, err := os.ReadFile(filepath.Join("..", "pdfops", "testdata", "tex", "builtin.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	// Both floors: alt text only, and the picture (a writer that read the tree inside its picture branch would pass
	// the first alone).
	for _, pictures := range []bool{false, true} {
		t.Run(map[bool]string{false: "alt text", true: "pictures"}[pictures], func(t *testing.T) {
			if pictures {
				if _, err := exec.LookPath("pdftocairo"); err != nil {
					t.Skip("NOT RUN: pdftocairo is not on this machine, so no formula is a picture")
				}
			}
			treeKeepsTheFloor(t, pdf, pictures)
		})
	}
}

func treeKeepsTheFloor(t *testing.T, pdf []byte, pictures bool) {
	ctx := context.Background()
	without, err := read.Read(ctx, pdf, read.Options{Title: "Formulas", Pictures: pictures})
	if err != nil {
		t.Fatal(err)
	}
	with, err := read.Read(ctx, pdf, read.Options{Title: "Formulas", Pictures: pictures, Trees: true})
	if err != nil {
		t.Fatal(err)
	}
	if pictures {
		n := 0
		for _, m := range maths(without) {
			if m.Outcome == docmodel.MathOutcomePicture {
				n++
			}
		}
		if n == 0 {
			t.Fatal("stimulus: no formula became a picture")
		}
	}
	trees := 0
	for _, m := range maths(with) {
		if m.Tree != nil {
			trees++
		}
	}
	if trees == 0 {
		t.Fatal("stimulus: the read with trees on carries no tree")
	}
	for _, m := range maths(without) {
		if m.Tree != nil || m.Parse != "" {
			t.Fatalf("the read with trees off carries %+v", *m)
		}
	}
	a, b := maths(without), maths(with)
	if len(a) != len(b) {
		t.Fatalf("%d formulas without trees, %d with", len(a), len(b))
	}
	for i := range a {
		if a[i].Outcome != b[i].Outcome || a[i].Cause != b[i].Cause {
			t.Errorf("formula %d: %s/%s without a tree, %s/%s with one", i, a[i].Outcome, a[i].Cause, b[i].Outcome, b[i].Cause)
		}
	}
	var names []string
	for name, f := range Formats {
		if f.Write != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		w := Formats[name].Write
		x, err := w(ctx, without)
		if err != nil {
			t.Fatal(err)
		}
		again, err := w(ctx, without)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(x, again) {
			t.Logf("%s: control: two writes of one document differ, not compared", name)
			continue
		}
		y, err := w(ctx, with)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(x, y) {
			t.Errorf("%s: a tree changed what the writer wrote", name)
		}
	}
	// And the model differs in the tree alone.
	for _, m := range maths(with) {
		m.Tree, m.Parse = nil, ""
	}
	if !reflect.DeepEqual(without, with) {
		t.Error("the read with trees on differs from the read without them in more than the trees")
	}
}

// maths is every formula's Math in a document, in order.
func maths(d docmodel.Document) []*docmodel.Math {
	var out []*docmodel.Math
	spans := func(ss []docmodel.Span) {
		for i := range ss {
			if ss[i].Math != nil {
				out = append(out, ss[i].Math)
			}
		}
	}
	for _, b := range d.Blocks {
		spans(b.Spans)
		for _, row := range b.Rows {
			for _, c := range row {
				for _, p := range c.Paragraphs {
					spans(p)
				}
			}
		}
	}
	return out
}
