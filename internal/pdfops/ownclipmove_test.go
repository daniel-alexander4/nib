package pdfops

import (
	"testing"
)

// /pending 977, ADR-256: half the corpus's pictures sit under a clip drawn around each one alone —
// `q x y w h re W n q … cm /Im Do Q Q` — so the clip IS the picture's box. Such a picture moves, its clip moving with
// it, so it is still seen whole; any other clip narrower than the page still stops a move.

func TestAPictureUnderItsOwnClipMovesWithIt(t *testing.T) {
	for name, content := range map[string]string{
		"plain":                    "q 10 10 100 80 re W n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		"even-odd":                 "q 10 10 100 80 re W* n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		"under a scaled matrix":    "q 0.5 0 0 0.5 0 0 cm q 20 20 200 160 re W n q 200 0 0 160 20 20 cm /Im0 Do Q Q Q",
		"inside a page-sized clip": "0 0 600 800 re W n q 10 10 100 80 re W n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		// What the level drew before the clip is not under it.
		"after a line drawn first": "q 0 0 m 5 5 l S 10 10 100 80 re W n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
	} {
		t.Run(name, func(t *testing.T) {
			pdf := removeFixture(content, nil)
			want := MapRect{0.5, 0.5, 0.75, 0.6}
			out, res := moveObject(t, pdf, 1, 0, want)
			after := readObjects(t, out, 1).Objects[0]
			if !nearBox(after.Box, want) || len(res.Moved) != 1 {
				t.Fatalf("the moved picture reads at %v (answer %+v), asked %v", after.Box, res, want)
			}
			// The clip went with it: it is the moved picture's box, so the picture is seen whole and movable again.
			if !boxesAgree(after.clipBox, after.userBox) {
				t.Errorf("the clip stayed behind: clip %v, picture %v", after.clipBox, after.userBox)
			}
			if !after.Movable {
				t.Errorf("after the move the picture is not movable: %s", after.MoveWhy)
			}
		})
	}
}

func TestAClipThatIsNotThePicturesOwnStillStopsAMove(t *testing.T) {
	for name, content := range map[string]string{
		"a clip larger than the picture":     "q 0 0 300 300 re W n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		"a clip smaller than the picture":    "q 10 10 50 80 re W n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		"something else drawn under it":      "q 10 10 100 80 re W n q 100 0 0 80 10 10 cm /Im0 Do Q 0 0 m 5 5 l S Q",
		"something drawn before the picture": "q 10 10 100 80 re W n 0 0 m 5 5 l S q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		"a tighter clip around it":           "0 0 300 300 re W n q 10 10 100 80 re W n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		"no bracket of its own":              "10 10 100 80 re W n q 100 0 0 80 10 10 cm /Im0 Do Q",
		"a path that is more than the re":    "q 10 10 100 80 re 0 0 m h W n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		"an re closed before the clip":       "q 10 10 100 80 re h W n q 100 0 0 80 10 10 cm /Im0 Do Q Q",
		"a turned outer matrix":              "q 0 1 -1 0 600 0 cm q 10 10 80 100 re W n q 0 80 -100 0 110 10 cm /Im0 Do Q Q Q",
	} {
		t.Run(name, func(t *testing.T) {
			o := readObjects(t, removeFixture(content, nil), 1).Objects[0]
			if o.Movable {
				t.Fatalf("listed movable under %q", content)
			}
			if o.MoveWhy != WhyClipped && o.MoveWhy != WhyNotUpright {
				t.Fatalf("refused %q, want %q", o.MoveWhy, WhyClipped)
			}
		})
	}
}
