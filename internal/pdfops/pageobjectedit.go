package pdfops

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"nib/internal/contentstream"
	"nib/internal/pdfread"
)

// The page objects' edit door (PLAN-image-edit P01.S02, D2-D5, L1-L5).
//
// `EditPageObjects` is the ONE function that changes a page's content for an object; `internal/objedit` is the only
// caller outside this package, and it holds the two refusals this package cannot (a signed document, a ceremony
// record: `pdfops` imports neither `sign` nor `ceremony`). `TestEveryPageObjectEditRoutesThroughTheDoor` holds both.
//
// A removal cuts the painting operator and nothing around it (D3): `q`, `cm` and `Q` stay. A picture a structure
// element owns goes with its element, in the same rewrite (D4's pin), or is refused by name. The page's resources
// are then pruned to what its drawing still names (`pruneKeptResources`, redaction's prune), so the picture's bytes
// leave the file unless another page or form still names them (`SharedWith`); the writer frees what it no longer
// reaches, an image's `/SMask` with it. The written output is read back and must be the page minus exactly what
// was removed, or the edit is refused (`rewrite-differs`).

// ObjectEditDelete removes a picture (P01); ObjectEditMove places it in a new box (P02, D8).
const (
	ObjectEditDelete = "delete"
	ObjectEditMove   = "move"
)

// maxObjectEdits bounds one request's edits: a person selecting pictures one page at a time is nowhere near it,
// and every edit is a re-read of its page.
const maxObjectEdits = 64

// ObjectPicture and ObjectDrawing are the two listings an address counts in (PLAN-image-edit P03.S03): a picture's
// ordinal counts pictures and a drawing's counts drawings, so picture 3 and drawing 3 are two objects.
const (
	ObjectPicture = "picture"
	ObjectDrawing = "drawing"
)

// ObjectEdit names one picture or drawing by the address a read handed out (D2) and what to do to it.
type ObjectEdit struct {
	Kind string `json:"kind"`
	// Object is ObjectPicture ("" reads as one) or ObjectDrawing: which listing Ordinal counts in.
	Object  string `json:"object,omitempty"`
	Page    int    `json:"page"`
	Ordinal int    `json:"ordinal"`
	Digest  string `json:"digest"`
	// Box is a move's target, as fractions of the displayed page (the listing's space, ADR-088); nil for a removal.
	Box *MapRect `json:"box,omitempty"`
	// With is a replace's picture: `Import`'s one-page PDF of it, made by the caller (never on the wire). Alt is the
	// new description for a described picture, KeepAlt the choice to keep the one it has (P03.S01: a description
	// of the old picture is never kept silently).
	With    []byte `json:"-"`
	Alt     string `json:"alt,omitempty"`
	KeepAlt bool   `json:"keepAlt,omitempty"`
}

// The refusal causes besides `objectEditability`'s (`WhyFormDrawn` and the rest), each a stable string.
const (
	// CauseSigned and CauseCeremony are `internal/objedit`'s: the document carries a signature, or a ceremony record.
	CauseSigned   = "signed"
	CauseCeremony = "ceremony"
	// WhyTaggedShared: the picture's element, or its marked-content sequence, holds other content too.
	WhyTaggedShared = "tagged-shared"
	// WhyTaggedLast: the picture's element is the last of the structure tree (ADR-031: a claim over an empty tree).
	WhyTaggedLast = "tagged-last"
	// CauseObjectChanged: the address no longer names the operator it named (D2) — 409, the window reads again.
	CauseObjectChanged = "object-changed"
	// CauseRewriteDiffers: the written page is not the page minus exactly what was removed.
	CauseRewriteDiffers = "rewrite-differs"
	// CauseNotRewritable: the document does not survive a rewrite through this path.
	CauseNotRewritable = "not-rewritable"
	// CauseBadRequest: no edit, too many, an unknown kind or one picture named twice.
	CauseBadRequest = "bad-request"
)

// objectCauseWords is every cause an edit of a page object can be refused with, in the words the CLI prints and the
// window shows (plan-review pin: wording). `TestEveryObjectCauseHasItsWords` pins the count and that every cause
// the code names is here.
var objectCauseWords = map[string]string{
	CauseSigned:         "This document is signed. Changing it would break the signature.",
	CauseCeremony:       "This document is part of a signing ceremony; edit before you start one.",
	WhyFormDrawn:        "This is part of a repeated page element, such as a letterhead, so editing it would change other pages.",
	WhyTagged:           "This is tagged in a way Nib cannot take apart safely, so it is left as it is.",
	WhyTaggedShared:     "This picture's tag also holds other content, so removing it would leave that tag describing something that is gone.",
	WhyTaggedLast:       "This picture's tag is the only one in the document; to start again, remove all tags first.",
	WhyNotIsolated:      "This picture is drawn without the bracket that keeps its settings apart from the rest of the page, so removing it could change how the rest is drawn.",
	WhyUnreadableBox:    "Nib cannot work out where this is drawn.",
	WhyOffPage:          "This is drawn outside the page, where it cannot be seen.",
	CauseObjectChanged:  "The page changed since you selected this. Select it again.",
	CauseRewriteDiffers: "Nib checked the page after the change and it was not the page it expected, so nothing was changed.",
	CauseNotRewritable:  "Nib cannot write this document back without changing it, so it cannot make the change.",
	CauseBadRequest:     "The request to change the page could not be read.",
	WhyNotAlone:         "This picture is placed together with other drawing, so moving it on its own could move or change that too.",
	WhyNotUpright:       "This picture is turned, mirrored or slanted on the page; Nib moves only pictures that sit straight.",
	WhyPartlyOffPage:    "Part of this is outside the page, so Nib cannot show all of it to move.",
	WhyClipped:          "This is drawn under a clip that hides part of the page, so moving it could hide some of it; Nib leaves it where it is.",
	WhyImageMask:        "This is a shape painted in one colour, not a photo or a drawing; Nib does not replace it.",
	WhyObjectReferenced: "This picture's object is referred to from the document's tags, so Nib does not replace it.",
	WhyOrientation:      "The new picture is a turned photo, and this picture is placed in a way Nib cannot turn; turn the photo upright first.",
	CauseAltUnanswered:  "This picture has a description. Give the new picture its own description, or choose to keep the old one.",
	CauseNotOneImage:    "The new picture could not be read as one picture.",
	WhyClips:            "This drawing also sets a clip that hides part of what is drawn after it, so removing or moving it would change other things on the page.",
	WhyPatterned:        "This drawing is painted with a pattern laid on the page, so moving it would change what it shows; Nib leaves it where it is.",
	WhyNotAPicture:      "This is a drawing, not a picture; Nib replaces only pictures.",
	WhyTurnedSlot:       "This picture is drawn turned or mirrored where it cannot be moved, so a new picture put in its place would show turned; Nib leaves it as it is.",
	WhyNotPathOnly:      "This drawing has other settings written inside it, so removing or moving it could change what is drawn after it.",
}

// ObjectCauseWords is the sentence a refusal with cause says, or "" for a cause there is none for.
func ObjectCauseWords(cause string) string { return objectCauseWords[cause] }

// objectCauses lists every refusal cause, sorted.
func objectCauses() []string {
	out := make([]string, 0, len(objectCauseWords))
	for c := range objectCauseWords {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// ObjectRefusal is an edit of a page object refused with a cause. Its text is the cause's sentence, then what
// was refused; Page and Ordinal name the picture (0 and -1 when the refusal is the document's or the request's).
type ObjectRefusal struct {
	Cause   string
	Page    int
	Ordinal int
	Detail  string
	err     error
}

// Error is the cause's sentence, then the picture and whatever caused the refusal.
func (r *ObjectRefusal) Error() string {
	s := objectCauseWords[r.Cause]
	if r.Page > 0 && r.Ordinal >= 0 {
		s += fmt.Sprintf(" (page %d, picture %d)", r.Page, r.Ordinal+1)
	}
	if r.Detail != "" {
		s += " " + r.Detail
	}
	if r.err != nil {
		s += ": " + r.err.Error()
	}
	return s
}

// Unwrap is what caused the refusal, when something did.
func (r *ObjectRefusal) Unwrap() error { return r.err }

// RefuseObject is a refusal with cause; err, when not nil, is what caused it.
func RefuseObject(cause string, page, ordinal int, err error) *ObjectRefusal {
	return &ObjectRefusal{Cause: cause, Page: page, Ordinal: ordinal, err: err}
}

// badObjectRequest is a request the door cannot read as edits, with what is wrong with it.
func badObjectRequest(detail string) *ObjectRefusal {
	return &ObjectRefusal{Cause: CauseBadRequest, Ordinal: -1, Detail: detail}
}

// RemovedObject is what removing one picture or drawing did.
type RemovedObject struct {
	Page int `json:"page"`
	// Object is ObjectPicture or ObjectDrawing, as the edit named it.
	Object  string `json:"object"`
	Ordinal int    `json:"ordinal"`
	Kind    string `json:"kind"`
	// ElementRemoved says the structure element that owned it went with it; Alt is that element's description.
	ElementRemoved bool   `json:"elementRemoved"`
	Alt            string `json:"alt"`
	// LinksOver counts the page's link annotations whose rectangle lies inside the picture's box: kept, and said.
	LinksOver int `json:"linksOver"`
	// SharedWith lists the pages that still name the image, so its bytes stay in the file. Empty for an inline image.
	SharedWith []int `json:"sharedWith"`
	// StaysInFile says the image's bytes are still in the file: a page in SharedWith draws it, or the form's default
	// resources (`/AcroForm /DR`) name it, which are the form's and are not pruned for a page's edit.
	StaysInFile bool `json:"staysInFile"`
}

// ObjectEditResult is what an edit did, one entry per removed picture in the order asked.
type ObjectEditResult struct {
	Removed []RemovedObject `json:"removed"`
	// Moved is one entry per moved picture, in the order asked.
	Moved []MovedObject `json:"moved"`
	// Replaced is one entry per replaced picture, in the order asked.
	Replaced []ReplacedObject `json:"replaced"`
}

// MovedObject is what a move did: the picture's address before it, the box it was placed in as the written page
// reads it, and the links over where it was, which stay there (a link is the page's, not the picture's).
type MovedObject struct {
	Page      int     `json:"page"`
	Object    string  `json:"object"`
	Ordinal   int     `json:"ordinal"`
	Box       MapRect `json:"box"`
	LinksOver int     `json:"linksOver"`
}

// EditPageObjects applies edits to pdf as ONE rewrite and answers what it did. Every refusal is an
// `*ObjectRefusal`; nothing is written unless every edit applies.
func EditPageObjects(pdf []byte, edits []ObjectEdit) ([]byte, ObjectEditResult, error) {
	pages, err := groupObjectEdits(edits)
	if err != nil {
		return nil, ObjectEditResult{}, err
	}
	var plans []pageRemoval
	out, err := writeMutated(pdf, func(ctx *model.Context) error {
		var ferr error
		plans, ferr = removeObjects(ctx, pages)
		return ferr
	})
	if err != nil {
		var ref *ObjectRefusal
		if errors.As(err, &ref) {
			return nil, ObjectEditResult{}, err
		}
		return nil, ObjectEditResult{}, RefuseObject(CauseNotRewritable, 0, -1, err)
	}
	if err := verifyWritten(out, plans); err != nil {
		return nil, ObjectEditResult{}, err
	}
	res := ObjectEditResult{Removed: []RemovedObject{}, Moved: []MovedObject{}, Replaced: []ReplacedObject{}}
	byAddr := map[objectAddr]RemovedObject{}
	movedAt := map[objectAddr]MovedObject{}
	replacedAt := map[objectAddr]ReplacedObject{}
	for _, p := range plans {
		for _, r := range p.removed {
			byAddr[objectAddr{r.Page, r.Object, r.Ordinal}] = r
		}
		for _, m := range p.movedAnswers {
			movedAt[objectAddr{m.Page, m.Object, m.Ordinal}] = m
		}
		for _, r := range p.replacedAnswers {
			replacedAt[objectAddr{r.Page, ObjectPicture, r.Ordinal}] = r
		}
	}
	for _, e := range edits {
		at := objectAddr{e.Page, objectOf(e), e.Ordinal}
		switch e.Kind {
		case ObjectEditMove:
			res.Moved = append(res.Moved, movedAt[at])
		case ObjectEditReplace:
			res.Replaced = append(res.Replaced, replacedAt[at])
		default:
			res.Removed = append(res.Removed, byAddr[at])
		}
	}
	return out, res, nil
}

// objectAddr is an address without its digest: the page, the listing, the ordinal in it.
type objectAddr struct {
	page    int
	object  string
	ordinal int
}

// objectOf is the listing an edit names: ObjectPicture when it names none.
func objectOf(e ObjectEdit) string {
	if e.Object == "" {
		return ObjectPicture
	}
	return e.Object
}

// groupObjectEdits checks the request and groups it by page, pages ascending.
func groupObjectEdits(edits []ObjectEdit) ([][]ObjectEdit, error) {
	switch {
	case len(edits) == 0:
		return nil, badObjectRequest("It names nothing on a page to edit.")
	case len(edits) > maxObjectEdits:
		return nil, badObjectRequest(fmt.Sprintf("It names %d things on a page, and one request edits at most %d.", len(edits), maxObjectEdits))
	}
	seen := map[objectAddr]bool{}
	byPage := map[int][]ObjectEdit{}
	for _, e := range edits {
		switch e.Object {
		case "", ObjectPicture:
		case ObjectDrawing:
			if e.Kind == ObjectEditReplace {
				return nil, RefuseObject(WhyNotAPicture, e.Page, e.Ordinal, nil)
			}
		default:
			return nil, badObjectRequest(fmt.Sprintf("%q is not something on a page Nib edits: it is a picture or a drawing.", e.Object))
		}
		switch e.Kind {
		case ObjectEditDelete:
			if e.Box != nil {
				return nil, badObjectRequest("A removal takes no box.")
			}
		case ObjectEditReplace:
			if e.Box != nil {
				return nil, badObjectRequest("A replacement takes no box: the new picture goes where the old one is.")
			}
			if len(e.With) == 0 {
				return nil, badObjectRequest("A replacement names the picture to put in its place.")
			}
		case ObjectEditMove:
			if e.Box == nil {
				return nil, badObjectRequest(fmt.Sprintf("A move names the box to place the %s in.", objectOf(e)))
			}
			if why := moveBoxProblem(*e.Box); why != "" {
				return nil, badObjectRequest(why)
			}
		default:
			return nil, badObjectRequest(fmt.Sprintf("%q is not an edit Nib makes to a %s.", e.Kind, objectOf(e)))
		}
		if e.Page < 1 || e.Ordinal < 0 {
			return nil, badObjectRequest(fmt.Sprintf("Page %d, %s %d is not an address: pages and %ss count from 1.", e.Page, objectOf(e), e.Ordinal+1, objectOf(e)))
		}
		k := objectAddr{e.Page, objectOf(e), e.Ordinal}
		if seen[k] {
			return nil, badObjectRequest(fmt.Sprintf("It names %s %d of page %d twice.", objectOf(e), e.Ordinal+1, e.Page))
		}
		seen[k] = true
		byPage[e.Page] = append(byPage[e.Page], e)
	}
	nrs := make([]int, 0, len(byPage))
	for nr := range byPage {
		nrs = append(nrs, nr)
	}
	sort.Ints(nrs)
	out := make([][]ObjectEdit, len(nrs))
	for i, nr := range nrs {
		out[i] = byPage[nr]
	}
	return out, nil
}

// pageRemoval is one page's edits as applied: what was removed, and what the written page must read as.
type pageRemoval struct {
	page    int
	removed []RemovedObject
	// want is the page's pictures' digests, in order, minus exactly the removed; text its runs' text, in order.
	want []string
	text []string
	// objNrs is each removed picture's image XObject object number, 0 for an inline image.
	objNrs []int
	// moved holds, by index into want, what a moved picture must read as: its box, drawn straight, by the same
	// operator bytes; its want entry is "" because a move rewrites the `cm` its operator digest covers. movedAnswers
	// is what the moves answer.
	moved        map[int]movedWant
	movedAnswers []MovedObject
	// replaced holds, by index into want, what a replaced picture must read as; replacedObjNrs the old image's object
	// number (0 inline), pruned from every page as a removal's is; replacedAnswers what the replaces answer.
	replaced        map[int]replacedWant
	replacedObjNrs  []int
	replacedAnswers []ReplacedObject
	// paths is what every painted path the written page draws must read as, in the walk's order: the paths it drew
	// minus a removed drawing's, a moved drawing's with its box translated (PLAN-image-edit P03.S03).
	paths []pathWant
	// movedDrawings holds, by ordinal, a moved drawing's translation and the box it was asked into (user space).
	movedDrawings map[int]drawingMove
}

// drawingMove is one drawing's move: the box it lands in, in the page's user space.
type drawingMove struct {
	box [4]float64
}

// pathWant is what the after-check holds one painted path to: the same bytes, or, for a moved drawing's path, the
// same number of construction operators with its box where the translation put it.
type pathWant struct {
	bytes [32]byte
	moved bool
	box   [4]float64
	ops   int
}

// pathsAsTheyStand is every painted path as it must read when nothing is done to it.
func pathsAsTheyStand(paths []drawnPath) []pathWant {
	out := make([]pathWant, len(paths))
	for i, p := range paths {
		out[i] = pathWant{bytes: sha256.Sum256(p.bytes)}
	}
	return out
}

// objectTagging is what the structure tree says about one marked picture: the verdict (`objectEditability`'s
// tagged cause, "" when it may go), and when it may, the element that owns it (nil when none does) and the
// marked-content sequence around it (nil when it is left in place).
type objectTagging struct {
	why   string
	owner *structElem
	seq   *markedSeq
	// alt is the owner's `/Alt`, read while the tree is in hand.
	alt string
	// altUnknown says the structure tree did not read, so whether the picture is described cannot be said: a replace
	// is refused rather than keep a description silently (ADR-223 §5; P03 phase-close review).
	altUnknown bool
}

// taggingOf answers objectTagging for every marked picture pr lists, by image index; src is the page's content. tree nil with treeErr nil
// means the document has no structure tree; with treeErr set, a tree nib could not read — every marked picture is
// then `tagged`.
func taggingOf(ctx *model.Context, tree *structTree, treeErr error, pgObj int, pr pageRuns, src []byte) map[int]objectTagging {
	out := map[int]objectTagging{}
	for i, im := range pr.images {
		if !im.marked || im.inForm {
			continue
		}
		t := tagVerdict(ctx, tree, treeErr, pgObj, pr, i, src)
		// The description is read from every element naming the picture's MCID, whatever the verdict: a replace keeps
		// the element, so a shared or doubly-claimed tag's description would otherwise describe the new picture unasked.
		if t.alt == "" && tree != nil {
			t.alt = ownersAlt(ctx, tree, pgObj, im.mcid)
		}
		t.altUnknown = treeErr != nil
		out[i] = t
	}
	return out
}

// ownersAlt is the descriptions of the elements whose kids name mcid on page pgObj's own stream, distinct ones joined.
func ownersAlt(ctx *model.Context, tree *structTree, pgObj, mcid int) string {
	var alts []string
	seen := map[string]bool{}
	for _, e := range tree.elems {
		for _, k := range e.kids {
			if (k.kind == kidMCID || k.kind == kidMCR) && k.mcid == mcid && k.pgObj == pgObj && k.stm == 0 {
				if a := elementAlt(ctx, e); a != "" && !seen[a] {
					seen[a] = true
					alts = append(alts, a)
				}
				break
			}
		}
	}
	return strings.Join(alts, " / ")
}

// tagVerdict is taggingOf's answer for picture i.
func tagVerdict(ctx *model.Context, tree *structTree, treeErr error, pgObj int, pr pageRuns, i int, src []byte) objectTagging {
	im := pr.images[i]
	seq := sequenceAround(pr.sequences, im)
	if seq == nil || treeErr != nil {
		return objectTagging{why: WhyTagged}
	}
	if seq.drawsForm || seq.inForm || sequencePaintsMore(src, *seq, im.span) {
		return objectTagging{why: WhyTaggedShared}
	}
	if tree == nil {
		return objectTagging{seq: seq}
	}
	var owners []*structElem
	for _, e := range tree.elems {
		for _, k := range e.kids {
			if (k.kind == kidMCID || k.kind == kidMCR) && k.mcid == im.mcid && k.pgObj == pgObj && k.stm == 0 {
				owners = append(owners, e)
				break
			}
		}
	}
	switch {
	case len(owners) == 0:
		return objectTagging{seq: seq}
	case len(owners) > 1:
		return objectTagging{why: WhyTagged}
	}
	e := owners[0]
	if e.objNr == 0 || (e.parent != nil && e.parent.objNr == 0) {
		return objectTagging{why: WhyTagged}
	}
	if entries, _ := kidsArray(ctx, e.dict); len(entries) != 1 {
		return objectTagging{why: WhyTaggedShared}
	}
	if e.parent == nil && !otherTopLevelElement(ctx, tree, e) {
		return objectTagging{why: WhyTaggedLast}
	}
	return objectTagging{owner: e, seq: seq, alt: elementAlt(ctx, e)}
}

// sequenceAround is the innermost marked-content sequence with the picture's MCID that encloses its operator in
// the same stream, or nil.
func sequenceAround(seqs []markedSeq, im drawnImage) *markedSeq {
	var best *markedSeq
	for j := range seqs {
		s := &seqs[j]
		if s.mcid != im.mcid || s.stm != im.stm || s.opener.end > im.span.start {
			continue
		}
		if s.close != (opSpan{}) && s.close.start < im.span.end {
			continue
		}
		if best == nil || s.opener.start > best.opener.start {
			best = s
		}
	}
	return best
}

// paintingOperators are the operators that put marks on a page: text shows, path paints, a shading, an XObject or an
// inline image. `n` ends a path without painting and is not one.
var paintingOperators = map[string]bool{"Tj": true, "TJ": true, "'": true, "\"": true, "f": true, "F": true, "f*": true,
	"B": true, "B*": true, "b": true, "b*": true, "S": true, "s": true, "sh": true, "Do": true, "BI": true}

// sequencePaintsMore says the bytes of seq in src paint something besides the picture whose operator is at im: read
// from the tokens, not from the reader's lists, because the lists keep no span for a shading (`sh` is only counted)
// and a sequence that also draws anything is not the picture's alone (code-review 2026-11-09).
func sequencePaintsMore(src []byte, seq markedSeq, im opSpan) bool {
	end := len(src)
	if seq.close != (opSpan{}) {
		end = seq.close.start
	}
	if seq.opener.end > end || end > len(src) {
		return true
	}
	for _, tok := range contentstream.Tokenize(src[seq.opener.end:end]) {
		at := seq.opener.end + tok.Start
		if at >= im.start && at < im.end {
			continue
		}
		if tok.Kind == contentstream.Operator && paintingOperators[string(tok.Bytes(src[seq.opener.end:end]))] {
			return true
		}
	}
	return false
}

// otherTopLevelElement says the root holds an element besides e.
func otherTopLevelElement(ctx *model.Context, tree *structTree, e *structElem) bool {
	rootKids, _ := kidsArray(ctx, tree.root)
	for _, en := range rootKids {
		if ir, ok := en.(types.IndirectRef); ok && ir.ObjectNumber.Value() == e.objNr {
			continue
		}
		if isElementEntry(ctx, en) {
			return true
		}
	}
	return false
}

// topLevelLeft counts the elements the root keeps once every owner in owners that sits at the top is deleted — the
// last-element refusal for several pictures on one page, which each verdict alone cannot see (each counts the others).
func topLevelLeft(ctx *model.Context, tree *structTree, owners []objectTagging) int {
	going := map[int]bool{}
	for _, t := range owners {
		if t.owner.parent == nil {
			going[t.owner.objNr] = true
		}
	}
	if len(going) == 0 {
		return 1
	}
	rootKids, _ := kidsArray(ctx, tree.root)
	n := 0
	for _, en := range rootKids {
		if ir, ok := en.(types.IndirectRef); ok && going[ir.ObjectNumber.Value()] {
			continue
		}
		if isElementEntry(ctx, en) {
			n++
		}
	}
	return n
}

// readTreeForEdit reads the structure tree, nil and no error when the document has none.
func readTreeForEdit(ctx *model.Context, live map[int]bool) (*structTree, error) {
	tree, err := readStructTree(ctx, live)
	if errors.Is(err, errNoStructTree) {
		return nil, nil
	}
	return tree, err
}

// removeObjects applies the grouped edits to ctx: the content, the structure, the page's `/Thumb` and resources.
func removeObjects(ctx *model.Context, pages [][]ObjectEdit) ([]pageRemoval, error) {
	live := livePageObjects(ctx)
	tree, treeErr := readTreeForEdit(ctx, live)
	already := map[string]bool{}
	if tree != nil {
		for _, d := range checkStructConsistency(ctx, tree) {
			already[d.key] = true
		}
	}
	structureTouched := false
	walked := pdfread.Pages(ctx)
	plans := make([]pageRemoval, 0, len(pages))
	for _, edits := range pages {
		nr := edits[0].Page
		if nr > len(walked) {
			return nil, &ObjectRefusal{Cause: CauseBadRequest, Ordinal: -1, Detail: fmt.Sprintf("It names page %d, and the document has %d.", nr, len(walked))}
		}
		if structureTouched {
			if tree, treeErr = readTreeForEdit(ctx, live); treeErr != nil {
				return nil, treeErr
			}
		}
		plan, touched, err := removeOnPage(ctx, tree, treeErr, pageAt(ctx, walked, nr), nr, edits)
		if err != nil {
			return nil, err
		}
		structureTouched = structureTouched || touched
		plans = append(plans, plan)
	}
	if structureTouched {
		after, err := readTreeForEdit(ctx, live)
		if err != nil {
			return nil, err
		}
		if after != nil {
			for _, d := range checkStructConsistency(ctx, after) {
				if !already[d.key] {
					return nil, &ObjectRefusal{Cause: WhyTagged, Ordinal: -1, Detail: "Removing it would leave the tags contradicting themselves: " + d.what}
				}
			}
		}
	}
	// A page that names a removed image through a shared or inherited `/Resources` without drawing it would keep
	// its bytes in the file: each such page's resources are pruned to what it draws, as the edited page's were
	// (and as every read's optimize pass already does where it can), and only then is a page that still names
	// the image one that draws it.
	pruned := map[int]bool{}
	var extra []pageRemoval
	for _, p := range plans {
		pruned[p.page] = true
	}
	for i := range plans {
		for j := range plans[i].removed {
			objNr := plans[i].removedObj(j)
			if objNr == 0 {
				continue
			}
			for _, nr := range pagesNamingXObject(ctx, walked, objNr) {
				if pruned[nr] {
					continue
				}
				pruned[nr] = true
				pg := pageAt(ctx, walked, nr)
				kept, err := pageAsItStands(ctx, pg, nr)
				if err != nil {
					return nil, err
				}
				if err := pruneOnePage(ctx, pg, nr); err != nil {
					return nil, err
				}
				// A page whose resources were pruned and whose content was not touched must read as it did:
				// the after-check holds it too (code-review 2026-11-09).
				extra = append(extra, kept)
			}
			r := &plans[i].removed[j]
			r.SharedWith, r.StaysInFile = pictureResidue(ctx, walked, objNr)
		}
		for k, objNr := range plans[i].replacedObjNrs {
			if objNr == 0 {
				continue
			}
			for _, nr := range pagesNamingXObject(ctx, walked, objNr) {
				if pruned[nr] {
					continue
				}
				pruned[nr] = true
				pg := pageAt(ctx, walked, nr)
				kept, err := pageAsItStands(ctx, pg, nr)
				if err != nil {
					return nil, err
				}
				if err := pruneOnePage(ctx, pg, nr); err != nil {
					return nil, err
				}
				extra = append(extra, kept)
			}
			a := &plans[i].replacedAnswers[k]
			a.SharedWith, a.StaysInFile = pictureResidue(ctx, walked, objNr)
		}
	}
	return append(plans, extra...), nil
}

// pictureResidue is where a picture's old image object still is once the pages naming it were pruned: the pages that still
// name it, and whether its bytes stay in the file (those pages, or the form's default resources). With no holder it is
// taken off the page tree's own resources too. The ONE answer for a removal and a replace (P03 phase-close review: a
// replace said nothing of the old picture staying).
func pictureResidue(ctx *model.Context, walked []pdfread.Page, objNr int) ([]int, bool) {
	shared := pagesNamingXObject(ctx, walked, objNr)
	if len(shared) == 0 {
		dropFromPageTreeNodes(ctx, objNr)
	}
	return shared, len(shared) > 0 || formDefaultsName(ctx, objNr)
}

// formDefaultsName says the form's default resources (`/AcroForm /DR`) name the object objNr — measured on the corpus
// (2026-11-09): eight removed pictures were held only there. They are the form's, used to build field appearances, so
// a page's edit leaves them and says the picture stays in the file.
func formDefaultsName(ctx *model.Context, objNr int) bool {
	cat, err := ctx.XRefTable.Catalog()
	if err != nil {
		return false
	}
	af, err := ctx.DereferenceDict(cat["AcroForm"])
	if err != nil || af == nil {
		return false
	}
	return resourcesName(ctx, af["DR"], objNr, map[int]bool{}, 0)
}

// dropFromPageTreeNodes takes objNr out of the `/Resources` of every intermediate page-tree node that names it, once
// no page names it. A page with its own `/Resources` does not inherit its parent's, and a page that inherited was
// given its own when it was pruned (`pruneOnePage`), so no page reads what is taken here — yet the writer still
// reaches the node, and the image with it (measured on the corpus, code-review 2026-11-09: 27 pictures held only by
// a `/Pages` node's resources). The node's dictionaries are copied before the entry goes, so a dictionary shared with
// anything else is never changed under it.
func dropFromPageTreeNodes(ctx *model.Context, objNr int) {
	cat, err := ctx.XRefTable.Catalog()
	if err != nil {
		return
	}
	seen := map[int]bool{}
	var walk func(o types.Object, depth int)
	walk = func(o types.Object, depth int) {
		if depth > 64 {
			return
		}
		if ir, ok := o.(types.IndirectRef); ok {
			if seen[ir.ObjectNumber.Value()] {
				return
			}
			seen[ir.ObjectNumber.Value()] = true
		}
		node, err := ctx.DereferenceDict(o)
		if err != nil || node == nil {
			return
		}
		if t, _ := node["Type"].(types.Name); t != "Pages" {
			return
		}
		if res, err := ctx.DereferenceDict(node["Resources"]); err == nil && res != nil {
			if xo, err := ctx.DereferenceDict(res["XObject"]); err == nil && xo != nil {
				kept := types.Dict{}
				dropped := false
				for k, v := range xo {
					if ir, ok := v.(types.IndirectRef); ok && ir.ObjectNumber.Value() == objNr {
						dropped = true
						continue
					}
					kept[k] = v
				}
				if dropped {
					fresh := types.Dict{}
					for k, v := range res {
						fresh[k] = v
					}
					fresh["XObject"] = kept
					node["Resources"] = fresh
				}
			}
		}
		kids, _ := ctx.DereferenceArray(node["Kids"])
		for _, k := range kids {
			walk(k, depth+1)
		}
	}
	walk(cat["Pages"], 0)
}

// pageAsItStands is a page's pictures and text as the after-check must find them when nothing on it is removed.
func pageAsItStands(ctx *model.Context, pg pdfread.Page, nr int) (pageRemoval, error) {
	pr, err := readPageDrawings(ctx, pg)
	if err != nil {
		return pageRemoval{}, err
	}
	keep := pageRemoval{page: nr, paths: pathsAsTheyStand(pr.paths)}
	for _, o := range pageObjectsOf(nr, newDisplaySpace(pg), pr, nil).Objects {
		keep.want = append(keep.want, o.operator)
	}
	for _, r := range pr.runs {
		keep.text = append(keep.text, r.text)
	}
	return keep, nil
}

// pruneOnePage gives page nr a direct `/Resources` of its own, holding only what its drawing names.
func pruneOnePage(ctx *model.Context, pg pdfread.Page, nr int) error {
	if pg.Dict == nil {
		return nil
	}
	if _, own := pg.Dict["Resources"]; !own && pg.Attrs != nil && pg.Attrs.Resources != nil {
		pg.Dict["Resources"] = pg.Attrs.Resources
	}
	return pruneKeptResources(ctx.XRefTable, []types.Dict{pg.Dict}, []int{nr}, keepUnreadable)
}

// removedObj is the image XObject's object number removal j took off the page, 0 for an inline image.
func (p pageRemoval) removedObj(j int) int { return p.objNrs[j] }

// removeOnPage applies one page's edits to ctx and answers its plan, and whether the structure tree changed.
func removeOnPage(ctx *model.Context, tree *structTree, treeErr error, pg pdfread.Page, nr int, edits []ObjectEdit) (pageRemoval, bool, error) {
	if pg.Err != nil || pg.Dict == nil || pg.Ref == nil {
		return pageRemoval{}, false, RefuseObject(CauseNotRewritable, nr, -1, fmt.Errorf("page %d does not resolve: %v", nr, pg.Err))
	}
	pr, err := readPageDrawings(ctx, pg)
	if err != nil {
		return pageRemoval{}, false, err
	}
	pgObj := pg.Ref.ObjectNumber.Value()
	src, err := pdfread.PageContent(ctx, pg.Dict, nr)
	if err != nil {
		return pageRemoval{}, false, err
	}
	tagging := taggingOf(ctx, tree, treeErr, pgObj, pr, src)
	objs := pageObjectsOf(nr, newDisplaySpace(pg), pr, tagging)
	objs.Drawings, objs.DrawingsUngrouped = drawingsOf(nr, newDisplaySpace(pg), pr.paths)
	edit := contentstream.NewEdit(src)
	plan := pageRemoval{page: nr}
	gone := map[int]bool{}
	var owners []objectTagging
	// unowned are the MCIDs of removed marked pictures no element lists: a stale `/ParentTree` slot for one is cleared.
	var unowned []int
	sp := newDisplaySpace(pg)
	moved := map[int][4]float64{}
	clipMoved := map[int]bool{}
	replaced := map[int]replacedWant{}
	type newName struct {
		name string
		ref  types.IndirectRef
	}
	var names []newName
	taken := map[string]bool{}
	// taken are the drawings' paths removed or rewritten, by their index in the walk's list (`pr.paths`).
	pathsTaken := map[int]takenPath{}
	for _, e := range edits {
		if objectOf(e) == ObjectDrawing {
			d, ok := DrawingAt(objs, e.Ordinal, e.Digest)
			if !ok {
				return pageRemoval{}, false, RefuseObject(CauseObjectChanged, nr, e.Ordinal, nil)
			}
			if e.Kind == ObjectEditMove {
				if !d.Movable {
					return pageRemoval{}, false, RefuseObject(d.MoveWhy, nr, e.Ordinal, nil)
				}
				target := sp.unrect(*e.Box)
				dx, dy := target[0]-d.userBox[0], target[1]-d.userBox[1]
				if !sameSize(target, d.userBox) {
					return pageRemoval{}, false, &ObjectRefusal{Cause: CauseBadRequest, Page: nr, Ordinal: e.Ordinal,
						Detail: "A drawing is moved, never resized: the box must be the size the drawing is."}
				}
				for k, p := range d.members {
					b, ok := translatedPath(p, dx, dy)
					if !ok {
						return pageRemoval{}, false, RefuseObject(WhyNotPathOnly, nr, e.Ordinal, nil)
					}
					edit.Replace(p.span.start, p.span.end, b)
					pathsTaken[d.memberAt[k]] = takenPath{moved: true, bytes: b, dx: dx, dy: dy}
				}
				if plan.movedDrawings == nil {
					plan.movedDrawings = map[int]drawingMove{}
				}
				plan.movedDrawings[e.Ordinal] = drawingMove{box: [4]float64{d.userBox[0] + dx, d.userBox[1] + dy, d.userBox[2] + dx, d.userBox[3] + dy}}
				plan.movedAnswers = append(plan.movedAnswers, MovedObject{Page: nr, Object: ObjectDrawing, Ordinal: e.Ordinal,
					LinksOver: linksInside(ctx, pg.Dict, d.userBox)})
				continue
			}
			if !d.Editable {
				return pageRemoval{}, false, RefuseObject(d.Why, nr, e.Ordinal, nil)
			}
			for k, p := range d.members {
				edit.Replace(p.span.start, p.span.end, nil)
				pathsTaken[d.memberAt[k]] = takenPath{}
			}
			plan.removed = append(plan.removed, RemovedObject{Page: nr, Object: ObjectDrawing, Ordinal: e.Ordinal, Kind: d.Kind,
				SharedWith: []int{}, LinksOver: linksInside(ctx, pg.Dict, d.userBox)})
			plan.objNrs = append(plan.objNrs, 0)
			continue
		}
		o, ok := ObjectAt(objs, e.Ordinal, e.Digest)
		if !ok {
			return pageRemoval{}, false, RefuseObject(CauseObjectChanged, nr, e.Ordinal, nil)
		}
		if e.Kind == ObjectEditMove {
			im := pr.images[e.Ordinal]
			if !o.Movable {
				return pageRemoval{}, false, RefuseObject(o.MoveWhy, nr, e.Ordinal, nil)
			}
			target := sp.unrect(*e.Box)
			cm, ok := placementFor(target, im.outer)
			if !ok {
				return pageRemoval{}, false, RefuseObject(WhyUnreadableBox, nr, e.Ordinal, nil)
			}
			edit.Replace(im.place.start, im.place.end, cm)
			// A clip that is the picture's own box goes with it (/pending 977, ADR-256): its `re` is rewritten to the
			// target, so the moved picture is seen whole; the after-check reads the clip back at the new box.
			if !clipLeavesPageOpen(sp.box, im.clipBox) {
				ops, ok := ownClipMoved(target, im.outer)
				if !ok || !ownClipFollows(im, sp) {
					return pageRemoval{}, false, RefuseObject(WhyClipped, nr, e.Ordinal, nil)
				}
				for k, s := range im.ownClip {
					edit.Replace(s.start, s.end, ops[k])
				}
				clipMoved[e.Ordinal] = true
			}
			carryBBoxes(ctx, edit, src, pr, im, tagging[e.Ordinal].owner, target)
			moved[e.Ordinal] = target
			plan.movedAnswers = append(plan.movedAnswers, MovedObject{Page: nr, Object: ObjectPicture, Ordinal: e.Ordinal,
				LinksOver: linksInside(ctx, pg.Dict, im.box)})
			continue
		}
		if e.Kind == ObjectEditReplace {
			im := pr.images[e.Ordinal]
			// The element stays, so a removal's tag causes do not apply; every other cause does (`Replaceable`).
			if !o.Replaceable {
				return pageRemoval{}, false, RefuseObject(o.ReplaceWhy, nr, e.Ordinal, nil)
			}
			if why := replaceBlocked(ctx, o, src); why != "" {
				return pageRemoval{}, false, RefuseObject(why, nr, e.Ordinal, nil)
			}
			t := tagging[e.Ordinal]
			alt := o.Alt
			switch {
			case e.KeepAlt && strings.TrimSpace(e.Alt) != "":
				return pageRemoval{}, false, &ObjectRefusal{Cause: CauseBadRequest, Page: nr, Ordinal: e.Ordinal, Detail: "It both keeps the old description and gives a new one."}
			case o.Alt != "" && !e.KeepAlt && strings.TrimSpace(e.Alt) == "":
				return pageRemoval{}, false, RefuseObject(CauseAltUnanswered, nr, e.Ordinal, nil)
			case strings.TrimSpace(e.Alt) != "" && !e.KeepAlt:
				if t.owner == nil {
					why := WhyTaggedShared
					if !im.marked {
						why = CauseBadRequest
					}
					return pageRemoval{}, false, &ObjectRefusal{Cause: why, Page: nr, Ordinal: e.Ordinal, Detail: "Nib cannot give this picture a description of its own."}
				}
				v, err := escapedAlt(e.Alt)
				if err != nil {
					return pageRemoval{}, false, RefuseObject(CauseBadRequest, nr, e.Ordinal, err)
				}
				t.owner.dict["Alt"] = v
				alt = strings.TrimSpace(e.Alt)
			}
			l, err := liftImage(ctx, e.With)
			if err != nil {
				return pageRemoval{}, false, err
			}
			box, cm, turned, fitted, stretched, why := replacementPlacement(im, o, l, sp.rot)
			if why != "" {
				return pageRemoval{}, false, RefuseObject(why, nr, e.Ordinal, nil)
			}
			if err := carryLayer(ctx, o, l.ref); err != nil {
				return pageRemoval{}, false, RefuseObject(CauseNotRewritable, nr, e.Ordinal, err)
			}
			name := freshXObjectName(ctx, pg, taken)
			if cm != nil {
				edit.Replace(im.place.start, im.place.end, cm)
			}
			carryBBoxes(ctx, edit, src, pr, im, t.owner, box)
			op := doOperator(name)
			edit.Replace(o.span.start, o.span.end, op)
			names = append(names, newName{name, l.ref})
			replaced[e.Ordinal] = replacedWant{box: box, painter: sha256.Sum256(op), raw: l.raw}
			plan.replacedAnswers = append(plan.replacedAnswers, ReplacedObject{Page: nr, Ordinal: e.Ordinal, SharedWith: []int{},
				Fitted: fitted, Stretched: stretched, Turned: turned, Alt: alt})
			plan.replacedObjNrs = append(plan.replacedObjNrs, o.objNr)
			continue
		}
		if !o.Editable {
			return pageRemoval{}, false, RefuseObject(o.Why, nr, e.Ordinal, nil)
		}
		gone[e.Ordinal] = true
		edit.Replace(o.span.start, o.span.end, nil)
		r := RemovedObject{Page: nr, Object: ObjectPicture, Ordinal: e.Ordinal, Kind: o.Kind, SharedWith: []int{},
			LinksOver: linksInside(ctx, pg.Dict, pr.images[e.Ordinal].box)}
		if t, marked := tagging[e.Ordinal]; marked {
			if t.seq != nil {
				unbracket(edit, t.seq.opener, t.seq.close)
			}
			if t.owner != nil {
				r.ElementRemoved = true
				r.Alt = elementAlt(ctx, t.owner)
				owners = append(owners, t)
			} else if t.seq != nil {
				unowned = append(unowned, t.seq.mcid)
			}
		}
		plan.removed = append(plan.removed, r)
		plan.objNrs = append(plan.objNrs, o.objNr)
	}
	edited, err := edit.Apply()
	if err != nil {
		return pageRemoval{}, false, err
	}
	if err := setPageContent(ctx, pg.Dict, edited); err != nil {
		return pageRemoval{}, false, err
	}
	key := pageRowKey(ctx, pgObj)
	if tree != nil && topLevelLeft(ctx, tree, owners) == 0 {
		return pageRemoval{}, false, RefuseObject(WhyTaggedLast, nr, -1, nil)
	}
	for _, mcid := range unowned {
		if tree != nil && key >= 0 {
			if err := clearParentTreeSlot(ctx, tree, key, mcid); err != nil {
				return pageRemoval{}, false, err
			}
		}
	}
	for _, t := range owners {
		delete(t.owner.dict, "K")
		t.owner.kids = nil
		if err := clearParentTreeSlot(ctx, tree, key, t.seq.mcid); err != nil {
			return pageRemoval{}, false, err
		}
		if err := deleteElement(ctx, tree, t.owner); err != nil {
			return pageRemoval{}, false, &ObjectRefusal{Cause: WhyTagged, Page: nr, Ordinal: -1, err: err}
		}
	}
	delete(pg.Dict, "Thumb")
	// A move names no new resource and drops none, so only a removal or a replace prunes. A replace's new name is
	// entered after the prune, in the fresh dictionary the prune gave the page, so no page sharing the old one sees it.
	if len(gone) > 0 || len(names) > 0 {
		if err := pruneOnePage(ctx, pg, nr); err != nil {
			return pageRemoval{}, false, err
		}
	}
	for _, n := range names {
		if err := addXObjectName(ctx, pg.Dict, n.name, n.ref); err != nil {
			return pageRemoval{}, false, RefuseObject(CauseNotRewritable, nr, -1, err)
		}
	}
	for i, o := range objs.Objects {
		if gone[i] {
			continue
		}
		if r, ok := replaced[i]; ok {
			if plan.replaced == nil {
				plan.replaced = map[int]replacedWant{}
			}
			plan.replaced[len(plan.want)] = r
			plan.want = append(plan.want, "")
			continue
		}
		if b, ok := moved[i]; ok {
			if plan.moved == nil {
				plan.moved = map[int]movedWant{}
			}
			plan.moved[len(plan.want)] = movedWant{box: b, painter: o.painter, clip: clipMoved[i]}
			plan.want = append(plan.want, "")
			continue
		}
		plan.want = append(plan.want, o.operator)
	}
	for _, r := range pr.runs {
		plan.text = append(plan.text, r.text)
	}
	// Every path the page draws is held — an empty record too, so a page left with none is checked for none.
	plan.paths = make([]pathWant, 0, len(pr.paths))
	for i, p := range pr.paths {
		t, was := pathsTaken[i]
		switch {
		case !was:
			plan.paths = append(plan.paths, pathWant{bytes: sha256.Sum256(p.bytes)})
		case t.moved:
			// The rewrite's own bytes, and the box the translation puts it in.
			plan.paths = append(plan.paths, pathWant{bytes: sha256.Sum256(t.bytes), moved: true, ops: p.ops,
				box: [4]float64{p.box[0] + t.dx, p.box[1] + t.dy, p.box[2] + t.dx, p.box[3] + t.dy}})
		}
	}
	return plan, len(owners) > 0, nil
}

// takenPath is what an edit did to one path of a drawing: removed it, or moved it by (dx, dy) as bytes.
type takenPath struct {
	moved  bool
	bytes  []byte
	dx, dy float64
}

// sameSize says two user-space boxes are one size, to moveTolerance.
func sameSize(a, b [4]float64) bool {
	return math.Abs((a[2]-a[0])-(b[2]-b[0])) <= moveTolerance && math.Abs((a[3]-a[1])-(b[3]-b[1])) <= moveTolerance
}

// elementAlt is the element's `/Alt`, or "".
func elementAlt(ctx *model.Context, e *structElem) string {
	if v, ok := e.dict["Alt"]; ok {
		if s, err := ctx.DereferenceStringOrHexLiteral(v, model.V10, nil); err == nil {
			return s
		}
	}
	return ""
}

// linksInside counts the page's link annotations whose rectangle lies inside box (user space, half a point of
// slack): what a person may have meant to go with the picture, kept and said.
func linksInside(ctx *model.Context, page types.Dict, box [4]float64) int {
	x0, y0, x1, y1 := box[0], box[1], box[2], box[3]
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	annots, err := ctx.DereferenceArray(page["Annots"])
	if err != nil {
		return 0
	}
	n := 0
	const slack = 0.5
	for _, a := range annots {
		d, err := ctx.DereferenceDict(a)
		if err != nil || d == nil {
			continue
		}
		if st, ok := d["Subtype"].(types.Name); !ok || st.Value() != "Link" {
			continue
		}
		llx, lly, urx, ury, ok := rectOf(ctx, d["Rect"])
		if ok && llx >= x0-slack && lly >= y0-slack && urx <= x1+slack && ury <= y1+slack {
			n++
		}
	}
	return n
}

// pagesNamingXObject lists the pages whose resources — their own, inherited, or a form's they name — still name
// the object objNr, so its bytes stay in the file.
func pagesNamingXObject(ctx *model.Context, walked []pdfread.Page, objNr int) []int {
	out := []int{}
	for _, pg := range walked {
		if pg.Dict == nil {
			continue
		}
		res := pg.Dict["Resources"]
		if res == nil && pg.Attrs != nil && pg.Attrs.Resources != nil {
			res = pg.Attrs.Resources
		}
		if resourcesName(ctx, res, objNr, map[int]bool{}, 0) {
			out = append(out, pg.Nr)
		}
	}
	return out
}

// resourcesName says the resources dictionary res names objNr as an XObject, itself or through a form it names.
func resourcesName(ctx *model.Context, res types.Object, objNr int, seen map[int]bool, depth int) bool {
	if depth > maxFormDepth {
		return false
	}
	rd, err := ctx.DereferenceDict(res)
	if err != nil || rd == nil {
		return false
	}
	xo, err := ctx.DereferenceDict(rd["XObject"])
	if err != nil || xo == nil {
		return false
	}
	for _, v := range xo {
		ir, ok := v.(types.IndirectRef)
		if !ok {
			continue
		}
		n := ir.ObjectNumber.Value()
		if n == objNr {
			return true
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		sd, _, err := ctx.DereferenceStreamDict(ir)
		if err != nil || sd == nil {
			continue
		}
		if st, ok := sd.Dict["Subtype"].(types.Name); ok && st.Value() == "Form" {
			if resourcesName(ctx, sd.Dict["Resources"], objNr, seen, depth+1) {
				return true
			}
		}
	}
	return false
}

// verifyWritten reads out back and holds every edited page to its plan (D2's pin).
func verifyWritten(out []byte, plans []pageRemoval) error {
	ctx, err := inspectionRead(out)
	if err != nil {
		return RefuseObject(CauseNotRewritable, 0, -1, err)
	}
	walked := pdfread.Pages(ctx)
	budget := newFormWalkBudget(len(plans))
	for _, p := range plans {
		if p.page > len(walked) {
			return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d is not in the written document", p.page))
		}
		pg := pageAt(ctx, walked, p.page)
		pr, err := readPageDrawings(ctx, pg, budget)
		if err != nil {
			return RefuseObject(CauseRewriteDiffers, p.page, -1, err)
		}
		got := pageObjectsOf(p.page, newDisplaySpace(pg), pr, nil)
		var text []string
		for _, r := range pr.runs {
			text = append(text, r.text)
		}
		if err := rewriteAgrees(p, got.Objects, text); err != nil {
			return err
		}
		if err := pathsAgree(p, pr.paths); err != nil {
			return err
		}
		// A moved drawing's paths were each found where the translation put them, so its box is the box it was asked into.
		for k := range p.movedAnswers {
			if m := &p.movedAnswers[k]; m.Object == ObjectDrawing {
				m.Box, _ = pieceRect(newDisplaySpace(pg), p.movedDrawings[m.Ordinal].box)
			}
		}
		// A replaced slot's `Do` names the lifted stream: its bytes, read back, are the bytes lifted.
		for i, r := range p.replaced {
			if i >= len(got.Objects) || got.Objects[i].objNr == 0 {
				return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d's new picture %d is not an image object", p.page, i+1))
			}
			sd, _, err := ctx.DereferenceStreamDict(*types.NewIndirectRef(got.Objects[i].objNr, 0))
			if err != nil || sd == nil || sha256.Sum256(sd.Raw) != r.raw {
				return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d's new picture %d is not the picture put there", p.page, i+1))
			}
		}
		for k := range p.replacedAnswers {
			a := &p.replacedAnswers[k]
			if at := movedIndex(p, a.Ordinal); at >= 0 && at < len(got.Objects) {
				a.Box = got.Objects[at].Box
			}
		}
		for k := range p.movedAnswers {
			m := &p.movedAnswers[k]
			if m.Object == ObjectDrawing {
				continue
			}
			if at := movedIndex(p, m.Ordinal); at >= 0 && at < len(got.Objects) {
				m.Box = got.Objects[at].Box
			}
		}
	}
	return nil
}

// rewriteAgrees holds a written page's pictures and text to what removing exactly p.removed leaves.
func rewriteAgrees(p pageRemoval, got []PageObject, text []string) error {
	if len(got) != len(p.want) {
		return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d draws %d pictures, and %d were expected", p.page, len(got), len(p.want)))
	}
	for i, o := range got {
		if r, ok := p.replaced[i]; ok {
			// Where it was put, and drawn by a `Do` of the new name; turned by the placement only where it was asked to.
			if !boxesAgree(o.userBox, r.box) || o.painter != r.painter {
				return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d's picture %d is not the picture put there, where it was put", p.page, i+1))
			}
			continue
		}
		if m, moved := p.moved[i]; moved {
			// Where it was asked, drawn straight (a turned or mirrored matrix can fill the same box), and by the
			// same operator bytes (a different picture can sit in the same box).
			if !boxesAgree(o.userBox, m.box) || !o.plain || o.painter != m.painter || (m.clip && !boxesAgree(o.clipBox, m.box)) {
				return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d's picture %d is not the picture it moved, where it was moved to", p.page, i+1))
			}
			continue
		}
		if o.operator != p.want[i] {
			return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d's picture %d is not the one that was there", p.page, i+1))
		}
	}
	if len(text) != len(p.text) {
		return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d has %d runs of text, and %d were expected", p.page, len(text), len(p.text)))
	}
	for i := range text {
		if text[i] != p.text[i] {
			return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d's text changed", p.page))
		}
	}
	return nil
}

// pathsAgree holds a written page's painted paths to p.paths: every path the edit did not touch is there by the same
// bytes, in the same order; a moved drawing's path has its construction count and the box the translation asked; a
// removed drawing's is gone. Both builders of a plan (`removeOnPage`, `pageAsItStands`) record every path, so a plan
// with none recorded is a page that must draw none.
func pathsAgree(p pageRemoval, got []drawnPath) error {
	if len(got) != len(p.paths) {
		return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d paints %d paths, and %d were expected", p.page, len(got), len(p.paths)))
	}
	for i, w := range p.paths {
		g := got[i]
		if sha256.Sum256(g.bytes) != w.bytes {
			return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d's path %d is not the one that was there", p.page, i+1))
		}
		if w.moved && (g.ops != w.ops || !boxesAgree(g.box, w.box)) {
			return RefuseObject(CauseRewriteDiffers, p.page, -1, fmt.Errorf("page %d's path %d is not where the drawing was moved to", p.page, i+1))
		}
	}
	return nil
}

// movedWant is what the after-check holds a moved picture to.
type movedWant struct {
	box     [4]float64
	painter [32]byte
	clip    bool // its own clip moved with it, so the clip read back must be the new box (ADR-256)
}

// moveTolerance is how far, in user-space units (points unless the page sets `/UserUnit`), a moved picture's edges may
// read from the box asked: the `cm` is written
// exactly (`num`), so only the round trip through an inverse matrix and the reader's parse are left.
const moveTolerance = 1e-3

// boxesAgree says two user-space boxes have every edge within moveTolerance.
func boxesAgree(a, b [4]float64) bool {
	for i := range a {
		if math.Abs(a[i]-b[i]) > moveTolerance {
			return false
		}
	}
	return true
}

// movedIndex is where the picture at ordinal reads on the written page: its ordinal less the picture removals before
// it (a drawing's ordinal counts drawings, ADR-224).
func movedIndex(p pageRemoval, ordinal int) int {
	before := 0
	for _, r := range p.removed {
		if r.Object == ObjectPicture && r.Ordinal < ordinal {
			before++
		}
	}
	return ordinal - before
}

// moveBoxProblem is why box cannot be a move's target, or "": four numbers, inside the displayed page, with room.
func moveBoxProblem(b MapRect) string {
	for _, v := range b {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "The box is not four numbers."
		}
	}
	if b[0] < 0 || b[1] < 0 || b[2] > 1 || b[3] > 1 {
		return "The box reaches outside the page."
	}
	if b[2]-b[0] < regionMinSide || b[3]-b[1] < regionMinSide {
		return "The box has no width or no height."
	}
	return ""
}

// placementFor is the `cm` that places the unit square at target (user space) when outer is the matrix in force
// before it: the picture's new matrix [w 0 0 h x y] followed by outer undone, so cm × outer is that matrix (PDF's
// row-vector order, `runMatrix.mul`). Written by `num`, the content stream's one number writer: exact, no exponent.
func placementFor(target [4]float64, outer runMatrix) ([]byte, bool) {
	return placementTurned(target, outer, 0)
}

// placementTurned is placementFor with the unit square first turned clockwise by deg (`unitTurn`): a replacement
// photo whose EXIF turn Import put on its page's /Rotate is drawn upright (P03.S01).
func placementTurned(target [4]float64, outer runMatrix, deg int) ([]byte, bool) {
	inv, ok := outer.inverse()
	if !ok {
		return nil, false
	}
	m := unitTurn(deg).mul(runMatrix{target[2] - target[0], 0, 0, target[3] - target[1], target[0], target[1]}).mul(inv)
	var b strings.Builder
	for _, v := range m {
		if !finite(v) {
			return nil, false
		}
		b.WriteString(num(v))
		b.WriteByte(' ')
	}
	b.WriteString("cm")
	return []byte(b.String()), true
}

// pathOnly says p's bytes hold nothing but a path object: construction operators and their numbers, a clip operator
// and the one painting operator. A producer may write other operators between a path's first point and its paint (a
// colour, a `cm`, a `q`) and viewers draw it; taking or moving those bytes would change what is drawn after them, so a
// drawing holding such a path is refused `not-path-only` (code-review of P03.S03).
func pathOnly(p drawnPath) bool {
	_, ok := pathOperands(p.bytes, func(contentstream.Token, int, int) {})
	return ok
}

// translatedPath is p's bytes with every point it constructs moved by (dx, dy) in the page's user space: each
// coordinate operand of `m l c v y` and the corner of `re` is rewritten, in the path's own space, by the translation
// undone through its matrix's linear part (PLAN-image-edit P03.S03, slice-grill pin 3: one shape, never a `q … cm … Q`
// wrap). Everything else — the paint operator, a `W`, whitespace, comments — is kept byte for byte. A token the shape
// does not allow inside a path object, or an operand that is not a number, refuses (false).
func translatedPath(p drawnPath, dx, dy float64) ([]byte, bool) {
	inv, ok := linearPart(p.ctm).inverse()
	if !ok {
		return nil, false
	}
	lx, ly := inv.apply(dx, dy)
	if !finite(lx) || !finite(ly) {
		return nil, false
	}
	edit := contentstream.NewEdit(p.bytes)
	bad := false
	if _, ok := pathOperands(p.bytes, func(tok contentstream.Token, axis, _ int) {
		v, _ := strconv.ParseFloat(string(tok.Bytes(p.bytes)), 64)
		if v += [2]float64{lx, ly}[axis]; !finite(v) {
			bad = true
			return
		}
		edit.Replace(tok.Start, tok.End, []byte(num(v)))
	}); !ok || bad {
		return nil, false
	}
	out, err := edit.Apply()
	return out, err == nil
}

// pathOperands walks a path object's bytes and calls visit for each coordinate operand — axis 0 for x, 1 for y,
// and the point's number within its operator — and answers false for anything a path object may not hold: an
// operator other than `m l c v y re h W W*` and one paint, a wrong operand count, a token that is not a PDF number
// (`plainNumber`: no exponent, no hex, no Inf), or a string or array. `re` gives only its corner; its size stays.
func pathOperands(src []byte, visit func(tok contentstream.Token, axis, point int)) (int, bool) {
	var operands []contentstream.Token
	ops := 0
	for _, t := range contentstream.Tokenize(src) {
		switch t.Kind {
		case contentstream.Whitespace:
			continue
		case contentstream.Operand:
			if !plainNumber(t.Bytes(src)) {
				return ops, false
			}
			operands = append(operands, t)
			continue
		case contentstream.Operator:
		default:
			return ops, false
		}
		points, want := 0, 0
		switch string(t.Bytes(src)) {
		case "m", "l":
			points, want = 1, 2
		case "c":
			points, want = 3, 6
		case "v", "y":
			points, want = 2, 4
		case "re":
			points, want = 1, 4
		case "h", "W", "W*", "S", "s", "f", "F", "f*", "B", "B*", "b", "b*":
		default:
			return ops, false
		}
		if len(operands) != want {
			return ops, false
		}
		for k := 0; k < points; k++ {
			visit(operands[2*k], 0, k)
			visit(operands[2*k+1], 1, k)
		}
		ops++
		operands = operands[:0]
	}
	return ops, len(operands) == 0
}

// plainNumber says b is a number as PDF writes one (ISO 32000-1 §7.3.3): a sign, digits and at most one point.
func plainNumber(b []byte) bool {
	i, digits, point := 0, 0, false
	if len(b) > 0 && (b[0] == '+' || b[0] == '-') {
		i++
	}
	for ; i < len(b); i++ {
		switch c := b[i]; {
		case c >= '0' && c <= '9':
			digits++
		case c == '.' && !point:
			point = true
		default:
			return false
		}
	}
	return digits > 0
}
