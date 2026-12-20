package pdfops

import (
	"math"
	"strconv"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"nib/internal/contentstream"
)

// A picture that moves or is replaced takes the boxes that say where it is (ADR-246, /pending 978): its Figure's
// Layout `/BBox` (ISO 32000-1 14.8.5.4.3, default user space) and an `/Artifact` opener's inline `/BBox` (14.8.2.2.2),
// each carried by the map that takes the picture's old box onto its new one. Only a box the picture alone fills is
// carried — an element whose ONE kid is the picture, an artifact whose one piece it is, standing alone in the page's
// own stream with its properties written inline; any other is left as it stands (declared).

// carryBBoxes rewrites, for a picture drawn at im.box and now at to, its owner's Layout box and its artifact's box.
func carryBBoxes(ctx *model.Context, edit *contentstream.Edit, src []byte, pr pageRuns, im drawnImage, owner *structElem, to [4]float64) {
	carryLayoutBBox(ctx, owner, im.box, to)
	if im.art > 0 && im.art <= len(pr.artifacts) {
		if start, end, b, ok := artifactBBoxEdit(src, pr.artifacts[im.art-1], im.box, to); ok {
			edit.Replace(start, end, b)
		}
	}
}

// mappedBox is b carried by the axis-wise map that takes from onto to: a move translates, a resize or a fitted
// replacement scales. ok is false when from has no width or no height.
func mappedBox(b, from, to [4]float64) ([4]float64, bool) {
	b, from, to = normalBox(b), normalBox(from), normalBox(to)
	fw, fh := from[2]-from[0], from[3]-from[1]
	if fw < 1e-9 || fh < 1e-9 {
		return b, false
	}
	sx, sy := (to[2]-to[0])/fw, (to[3]-to[1])/fh
	return [4]float64{to[0] + (b[0]-from[0])*sx, to[1] + (b[1]-from[1])*sy,
		to[0] + (b[2]-from[0])*sx, to[1] + (b[3]-from[1])*sy}, true
}

func normalBox(b [4]float64) [4]float64 {
	return [4]float64{math.Min(b[0], b[2]), math.Min(b[1], b[3]), math.Max(b[0], b[2]), math.Max(b[1], b[3])}
}

// carryLayoutBBox writes e's Layout `/BBox` carried from→to, copy-on-write through withOwnedAttribute, when it has
// one. e is the picture's owner as `tagVerdict` gives it — only an element whose `/K` is the picture alone, so a box
// covering more than the picture never reaches here. It says whether it wrote.
func carryLayoutBBox(ctx *model.Context, e *structElem, from, to [4]float64) bool {
	if e == nil {
		return false
	}
	a, ok := e.dict["A"]
	if !ok {
		return false
	}
	old, ok := layoutBBoxOf(ctx, a)
	if !ok {
		return false
	}
	nb, ok := mappedBox(old, from, to)
	if !ok {
		return false
	}
	e.dict["A"] = withOwnedAttribute(ctx, a, "Layout", "BBox", types.NewNumberArray(nb[:]...))
	return true
}

// layoutBBoxOf is the `/BBox` of the first Layout attribute object in attrs, when it is four numbers.
func layoutBBoxOf(ctx *model.Context, attrs types.Object) ([4]float64, bool) {
	o, err := ctx.Dereference(attrs)
	if err != nil || o == nil {
		return [4]float64{}, false
	}
	entries, isArr := o.(types.Array)
	if !isArr {
		entries = types.Array{o}
	}
	for _, en := range entries {
		d, err := ctx.DereferenceDict(en)
		if err != nil || d == nil {
			continue
		}
		if n := d.NameEntry("O"); n == nil || *n != "Layout" {
			continue
		}
		arr, err := ctx.DereferenceArray(d["BBox"])
		if err != nil || len(arr) != 4 {
			return [4]float64{}, false
		}
		var b [4]float64
		for i, v := range arr {
			f, ok := numberOf(ctx, v)
			if !ok {
				return [4]float64{}, false
			}
			b[i] = f
		}
		return b, true
	}
	return [4]float64{}, false
}

func numberOf(ctx *model.Context, v types.Object) (float64, bool) {
	o, err := ctx.Dereference(v)
	if err != nil {
		return 0, false
	}
	switch n := o.(type) {
	case types.Integer:
		return float64(n), true
	case types.Float:
		return float64(n), true
	}
	return 0, false
}

// artifactBBoxEdit is the span of an `/Artifact` opener's inline `/BBox [a b c d]` and the bytes that replace it,
// carried from→to — only for a sequence in the page's own stream, standing alone, whose one piece is the picture.
func artifactBBoxEdit(src []byte, a artifactSeq, from, to [4]float64) (int, int, []byte, bool) {
	if a.inForm || a.nested || a.pieces != 1 || a.unboxed > 0 || a.opener.start < 0 || a.opener.end > len(src) {
		return 0, 0, nil, false
	}
	op := src[a.opener.start:a.opener.end]
	var t []contentstream.Token
	for _, k := range contentstream.Tokenize(op) {
		if k.Kind != contentstream.Whitespace {
			t = append(t, k)
		}
	}
	depth := 0
	for i, k := range t {
		switch k.Kind {
		case contentstream.DictOpen:
			depth++
		case contentstream.DictClose:
			depth--
		}
		if depth != 1 || k.Kind != contentstream.Operand || string(k.Bytes(op)) != "/BBox" || i+6 >= len(t) ||
			t[i+1].Kind != contentstream.ArrayOpen || t[i+6].Kind != contentstream.ArrayClose {
			continue
		}
		var b [4]float64
		for j := range 4 {
			n := t[i+2+j]
			v, err := strconv.ParseFloat(string(n.Bytes(op)), 64)
			if n.Kind != contentstream.Operand || err != nil {
				return 0, 0, nil, false
			}
			b[j] = v
		}
		nb, ok := mappedBox(b, from, to)
		if !ok {
			return 0, 0, nil, false
		}
		out := "[" + num(nb[0]) + " " + num(nb[1]) + " " + num(nb[2]) + " " + num(nb[3]) + "]"
		return a.opener.start + t[i+1].Start, a.opener.start + t[i+6].End, []byte(out), true
	}
	return 0, 0, nil, false
}
