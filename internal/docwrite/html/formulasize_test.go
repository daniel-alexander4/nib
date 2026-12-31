package html

import (
	"context"
	"strings"
	"testing"

	"nib/internal/docmodel"
)

// TestAFormulaPictureIsSizedInEmsOfItsOwnTypeAndKeepsItsProportion is /pending 1024. A formula's picture was written in
// points with an inline height, so it did not follow the reader's text size, and on a screen narrower than it the
// style sheet's max-width shrank only its width: the inline height beat height:auto and squashed it. It is now as wide
// as it stood in ems of its own type size, an inline one lowered in ems too, and no height is written. The paired arm:
// a picture the read gave no type size keeps its points, still with no height.
func TestAFormulaPictureIsSizedInEmsOfItsOwnTypeAndKeepsItsProportion(t *testing.T) {
	pic := func(em float64) *docmodel.Math {
		return &docmodel.Math{Outcome: docmodel.MathOutcomePicture, EmPt: em, DepthPt: 3,
			Picture: &docmodel.Image{Data: []byte("\x89PNG"), Ext: "png", Width: 208, Height: 50, WidthPt: 50, HeightPt: 12}}
	}
	doc := func(m *docmodel.Math, display bool) docmodel.Document {
		b := docmodel.Block{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "before "}, {Text: "x+y", Math: m}, {Text: " after"}}}
		if display {
			b = docmodel.Block{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "x+y", Math: m}}}
		}
		return docmodel.Document{Meta: docmodel.Meta{Title: "F", Lang: "en", Dir: "ltr"}, Blocks: []docmodel.Block{b}}
	}
	for _, c := range []struct {
		name    string
		m       *docmodel.Math
		display bool
		want    string
	}{
		{"inline, 10 pt type", pic(10), false, `style="width:5.000em;vertical-align:-0.300em"`},
		{"display, 10 pt type", pic(10), true, `style="width:5.000em"`},
		{"inline, 12.5 pt type", pic(12.5), false, `style="width:4.000em;vertical-align:-0.240em"`},
		{"inline, no type size", pic(0), false, `style="width:50.00pt;vertical-align:-3.00pt"`},
	} {
		for _, xhtml := range []bool{false, true} {
			var out string
			if xhtml {
				body, _, _, err := wholeXHTML(context.Background(), doc(c.m, c.display))
				if err != nil {
					t.Fatal(err)
				}
				out = body
			} else {
				out = string(writeOK(doc(c.m, c.display)))
			}
			img := out[strings.Index(out, "<img"):]
			img = img[:strings.Index(img, ">")+1]
			if !strings.Contains(img, c.want) {
				t.Errorf("%s (xhtml %v): the picture is %s, want %s", c.name, xhtml, img, c.want)
			}
			if strings.Contains(img, "height") {
				t.Errorf("%s (xhtml %v): the picture writes a height (%s), which beats height:auto and squashes it", c.name, xhtml, img)
			}
		}
	}
	// The style sheet's half of the proportion: the height follows the width.
	if s := string(writeOK(doc(pic(10), false))); !strings.Contains(s, "img{max-width:100%;height:auto}") {
		t.Error("the page's style no longer sets img{max-width:100%;height:auto}: with no inline height, nothing keeps the proportion")
	}
}
