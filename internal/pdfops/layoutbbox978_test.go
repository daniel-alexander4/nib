package pdfops

import (
	"math"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"nib/internal/pdfread"
)

// layoutFigureFixture is objectFigureFixture's page with the Figure's attributes written as attr, and object 35 a
// Layout attribute object the P element shares when attr names it.
func layoutFigureFixture(attr string) []byte {
	return removeFixture(figureThenText, map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R /MarkInfo << /Marked true >> /StructTreeRoot 30 0 R >>",
		3:  "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] /Resources 9 0 R /Contents 4 0 R /StructParents 0 >>",
		30: "<< /Type /StructTreeRoot /K [31 0 R] /ParentTree 34 0 R /ParentTreeNextKey 1 >>",
		31: "<< /Type /StructElem /S /Document /P 30 0 R /K [32 0 R 33 0 R] >>",
		32: "<< /Type /StructElem /S /Figure /P 31 0 R /Pg 3 0 R /Alt (A cat on a mat) /A " + attr + " /K 0 >>",
		33: "<< /Type /StructElem /S /P /P 31 0 R /Pg 3 0 R /A 35 0 R /K 1 >>",
		34: "<< /Nums [0 [32 0 R 33 0 R]] >>",
		35: "<< /O /Layout /BBox [10 10 110 90] /Placement /Block >>",
	})
}

func bboxOfObject(t *testing.T, pdf []byte, nr int) [4]float64 {
	t.Helper()
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	d, err := ctx.DereferenceDict(*types.NewIndirectRef(nr, 0))
	if err != nil || d == nil {
		t.Fatalf("object %d: %v", nr, err)
	}
	b, ok := layoutBBoxOf(ctx, d["A"])
	if !ok {
		if b, ok = layoutBBoxOf(ctx, d); !ok {
			t.Fatalf("object %d holds no Layout /BBox: %v", nr, d)
		}
	}
	return b
}

func nearBBox(a, b [4]float64) bool {
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-6 {
			return false
		}
	}
	return true
}

// TestAMovedFigureCarriesItsLayoutBox — ADR-246, /pending 978. The picture is drawn at [10 10 110 90] and its
// Figure's Layout /BBox says so; moved to display (0.4, 0.4)-(0.6, 0.5) of a 600 by 800 page it is at
// [240 400 360 480], and the box must say that. Paired: an attribute object the P element shares is not written
// through (copy-on-write), and the Figure's other attributes stay.
func TestAMovedFigureCarriesItsLayoutBox(t *testing.T) {
	want := [4]float64{240, 400, 360, 480}
	for _, c := range []struct{ name, attr string }{
		{"a direct attribute", "<< /O /Layout /BBox [10 10 110 90] /Placement /Block >>"},
		{"an array of attributes", "[<< /O /Table /Scope /Row >> << /O /Layout /BBox [110 90 10 10] >>]"},
		{"a shared attribute object", "35 0 R"},
	} {
		out, _ := moveObject(t, layoutFigureFixture(c.attr), 1, 0, MapRect{0.4, 0.4, 0.6, 0.5})
		if got := bboxOfObject(t, out, 32); !nearBBox(got, want) {
			t.Errorf("%s: the Figure's Layout /BBox reads %v after the move, want %v", c.name, got, want)
		}
		if got := bboxOfObject(t, out, 35); !nearBBox(got, [4]float64{10, 10, 110, 90}) {
			t.Errorf("%s: the shared attribute object reads %v — written through, not copied", c.name, got)
		}
	}
}

// TestAMovedArtifactCarriesItsBox — ADR-246: an /Artifact opener's inline /BBox moves with the one picture it holds;
// one holding two pieces is left as it stands.
func TestAMovedArtifactCarriesItsBox(t *testing.T) {
	alone := "/Artifact <</Type /Layout /BBox [10 10 110 90]>> BDC q 100 0 0 80 10 10 cm /Im0 Do Q EMC"
	out, _ := moveObject(t, removeFixture(alone, nil), 1, 0, MapRect{0.4, 0.4, 0.6, 0.5})
	if src := string(pageContentOf(t, out, 1)); !strings.Contains(src, "/BBox [240 400 360 480]") {
		t.Errorf("the artifact's box did not move with its picture:\n%s", src)
	}
	two := "/Artifact <</Type /Layout /BBox [10 10 210 240]>> BDC q 100 0 0 80 10 10 cm /Im0 Do Q q 50 0 0 40 200 200 cm /Im1 Do Q EMC"
	out, _ = moveObject(t, removeFixture(two, nil), 1, 0, MapRect{0.4, 0.4, 0.6, 0.5})
	if src := string(pageContentOf(t, out, 1)); !strings.Contains(src, "/BBox [10 10 210 240]") {
		t.Errorf("an artifact holding two pictures had its box rewritten by one's move:\n%s", src)
	}
}

// TestAReplacedFigureCarriesItsLayoutBoxToTheFit — ADR-246: a 2:1 replacement fits the 100 × 80 box at (10, 10) as
// 100 × 50 centred, so the Figure's box shrinks with it, keeping its description.
func TestAReplacedFigureCarriesItsLayoutBoxToTheFit(t *testing.T) {
	pdf := layoutFigureFixture("<< /O /Layout /BBox [10 10 110 90] >>")
	out, _, err := replaceObject(t, pdf, 0, replacement(t, solidPNG(t, 40, 20, 0), "r.png"), ObjectEdit{KeepAlt: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := bboxOfObject(t, out, 32), [4]float64{10, 25, 110, 75}; !nearBBox(got, want) {
		t.Errorf("the Figure's Layout /BBox reads %v after the replace, want the fit %v", got, want)
	}
}

// TestAFigureHoldingMoreThanThePictureKeepsItsBox — ADR-246: a Figure whose box covers two pictures is not the one
// picture's to carry.
func TestAFigureHoldingMoreThanThePictureKeepsItsBox(t *testing.T) {
	content := "/Figure <</MCID 0>> BDC q 100 0 0 80 10 10 cm /Im0 Do Q EMC\n/Figure <</MCID 2>> BDC q 50 0 0 40 200 200 cm /Im1 Do Q EMC\n/P <</MCID 1>> BDC BT /F1 12 Tf 10 700 Td (Hello) Tj ET EMC"
	pdf := removeFixture(content, map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R /MarkInfo << /Marked true >> /StructTreeRoot 30 0 R >>",
		3:  "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] /Resources 9 0 R /Contents 4 0 R /StructParents 0 >>",
		30: "<< /Type /StructTreeRoot /K [31 0 R] /ParentTree 34 0 R /ParentTreeNextKey 1 >>",
		31: "<< /Type /StructElem /S /Document /P 30 0 R /K [32 0 R 33 0 R] >>",
		32: "<< /Type /StructElem /S /Figure /P 31 0 R /Pg 3 0 R /Alt (Two cats) /A << /O /Layout /BBox [10 10 250 240] >> /K [0 2] >>",
		33: "<< /Type /StructElem /S /P /P 31 0 R /Pg 3 0 R /K 1 >>",
		34: "<< /Nums [0 [32 0 R 33 0 R 32 0 R]] >>",
	})
	out, _ := moveObject(t, pdf, 1, 0, MapRect{0.4, 0.4, 0.6, 0.5})
	if got := bboxOfObject(t, out, 32); !nearBBox(got, [4]float64{10, 10, 250, 240}) {
		t.Errorf("a Figure holding two pictures had its box carried by one's move: %v", got)
	}
}
