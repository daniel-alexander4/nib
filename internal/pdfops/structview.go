package pdfops

import (
	"errors"
	"math"
	"nib/internal/pdfread"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// The structure editor's read door — `PLAN-accessibility.md` P09.S01.
//
// An existing tree, whoever wrote it, read into values a reviewer can act on: every element in the
// order the tree holds it, its type as written and as the document's RoleMap resolves it, the text
// drawn under it, its alternate description, and a header cell's scope. It writes nothing.
//
// # What it reads text through
//
// The run reader, by MCID — the answer P08.S04's truth reader and the proposer read, so an element's
// text here is the text the proposer would have grouped. Runs inside an `/Artifact` carry no MCID and
// belong to no element.
//
// # What it cannot address, said rather than dropped
//
// An element written inline inside its parent's `/K` has no object number, and an edit names elements
// by object number. Such an element is still in the view — its text and kids are real — and it is
// counted in `unaddressable`, so a tree that cannot be fully edited says so.

// structureView is a document's structure tree as reviewable values.
type structureView struct {
	// elements is every element, in the tree's own order: a parent before its kids, kids in `/K` order.
	elements []viewElement
	// unaddressable counts the elements written inline, which an edit cannot name.
	unaddressable int
	// roles is the document's role map, sorted by name (ADR-127).
	roles []viewRole
}

// viewElement is one structure element as a reviewer sees it.
type viewElement struct {
	// id is the element's object number — what an edit names. 0 for an element written inline.
	id int
	// parent is the index of the element holding this one, or -1 for one directly under the root.
	parent int
	// kind is `/S` as written; standard is what the RoleMap resolves it to.
	kind     string
	standard string
	// page is the 1-based page the element or its first content sits on; 0 when nothing names one.
	page int
	// marked says the element owns marked content directly, not only through its kids.
	marked bool
	// text is the runs drawn under the element's own MCIDs and its kids', in `/K` order, joined as the page reading
	// joins them (`treeText`). joined is the same text with the geometry at its two ends, which the parent joins by; it
	// is held only until the parent has read it, so the text is kept once per element (R10).
	text   string
	joined treeText
	// at is where text begins in the parent's text, -1 where it adds none or there is no parent (R1).
	at     int
	alt    string
	hasAlt bool
	// scope is a `TH`'s `/Scope` from its Table attribute object — Row, Column or Both — and "" when it
	// declares none.
	scope string
	// colSpan and rowSpan are how many columns and rows a table cell spans, from its Table attribute
	// object: 1 where it declares none, as a reader takes it.
	colSpan, rowSpan int
	// headers are the indices of the elements a cell's `/Headers` names by their `/ID`; a name no
	// element carries is not among them.
	headers []int
	// kids are the indices of the element's element kids, in `/K` order.
	kids []int
	// rect is the element's extent on its page — the union of the runs drawn under its MCIDs and its
	// kids' boxes on that page, estimated from baselines as the proposer's outline is (0.85 em up,
	// 0.25 em down). hasRect is false for an element that draws no text, a figure's image among them.
	// place is rect as fractions of the page as displayed — crop box, `/Rotate`, top-left — which is what a
	// client outlines the element by (`placeOnPage`, ADR-088).
	rect    [4]float64
	hasRect bool
	place   [4]float64
}

// readStructureView reads pdf's structure tree as reviewable values. A document with no tree is
// errNoStructTree.
func readStructureView(pdf []byte) (structureView, error) {
	ctx, err := inspectionRead(pdf)
	if err != nil {
		return structureView{}, err
	}
	live, pageNr := map[int]bool{}, map[int]int{}
	walked := pdfread.Pages(ctx) // every per-page read below resolves through this one walk (/pending 756)
	for _, pa := range walked {
		if pa.Err == nil && pa.Ref != nil {
			live[pa.Ref.ObjectNumber.Value()] = true
			pageNr[pa.Ref.ObjectNumber.Value()] = pa.Nr
		}
	}
	tree, err := readStructTree(ctx, live)
	if err != nil {
		return structureView{}, err
	}
	// ADR-009 exemption (grouping_test.go): this reads runs to match MCIDs to text and groups nothing.
	//
	// # Two indexes, because an MCID is only unique WITHIN a content stream
	//
	// `textAt` is keyed by page, and that is right for the ordinary document, where a page's marked
	// content is in the page's own stream and a kid is a bare integer. It is wrong the moment one page
	// draws two form XObjects that each carry an MCID 0 — the ordinary shape of an n-up — because both
	// texts land under the same key and both elements read both. Measured at P02.S08 before
	// `textByStm` existed: **31 of 61 elements came back with two source pages' text concatenated**,
	// element 27 reading "TitleParagraph number 30…" where its source read "Title".
	//
	// `textByStm` is keyed by the stream the run was actually read from, and **only a kid that names a
	// stream through an MCR's `/Stm` consults it** (see the kid loop below). That is what makes this additive:
	// a document with no `/Stm` anywhere reads through `textAt` exactly as it did before, so the fix
	// cannot move a document it was not written for.
	//
	// # Joined as the page reading joins them (T06b)
	//
	// Runs, and an element's MCIDs and kids, are joined by `treeText` — a space where the page reading writes one
	// (`onBaselineOf`, `spaceBefore`), never a second. pdfTeX draws no space glyph at a line end or after a label, so
	// joining with nothing read "basediameter" where the page read "base diameter".
	textAt := map[[3]int]*treeText{}
	rectAt := map[[3]int][4]float64{}
	textByStm := map[[3]int]*treeText{}
	rectByStm := map[[3]int][4]float64{}
	// union folds one run's box into whatever the key already holds. The middle element of every key
	// is the stream: 0 for the page-wide index, the form's object number for the narrow one.
	union := func(m map[[3]int][4]float64, k [3]int, b [4]float64) [4]float64 {
		if seen, ok := m[k]; ok {
			return unionBox(seen, b)
		}
		return b
	}
	budget := newFormWalkBudget(ctx.PageCount) // one for the document (`readPageRuns`)
	for pg := 1; pg <= ctx.PageCount; pg++ {
		pr, perr := readPageRuns(ctx, pageAt(ctx, walked, pg), budget)
		if perr != nil {
			return structureView{}, perr
		}
		for _, r := range pr.runs {
			if r.mcid < 0 {
				continue
			}
			// **The run's OWN box, computed once and never reassigned.** Folding the page-level
			// union back into `box` and then seeding the per-stream map from it put the merged
			// rectangle into the very index that exists to keep the two apart — the text came out
			// right and the geometry did not, which is the half a text assertion cannot see. Caught
			// by the rect clause of `TestACarriedNUpReadsItsOwnText`.
			run := [4]float64{r.x, r.y - 0.25*r.size, r.x + r.width, r.y + 0.85*r.size}
			key := [3]int{pg, 0, r.mcid}
			treeTextAt(textAt, key).add(r, pg)
			rectAt[key] = union(rectAt, key, run)
			if r.stm > 0 {
				// Keyed by PAGE as well as stream: one form object drawn on two pages would
				// otherwise union geometry across them, and an element whose `/Pg` resolves to no
				// page (`pg == 0`) would match a real run's key and escape with a box.
				sk := [3]int{pg, r.stm, r.mcid}
				treeTextAt(textByStm, sk).add(r, pg)
				rectByStm[sk] = union(rectByStm, sk, run)
			}
		}
	}
	pageSpaces := map[int]displaySpace{}
	spaceOfPage := func(pg int) displaySpace {
		if sp, ok := pageSpaces[pg]; ok {
			return sp
		}
		sp := newDisplaySpace(pageAt(ctx, walked, pg))
		pageSpaces[pg] = sp
		return sp
	}

	index := make(map[*structElem]int, len(tree.elems))
	for i, e := range tree.elems {
		index[e] = i
	}
	// Who carries which identifier — the first element in the tree's order, for one two carry.
	byIdent := map[string]int{}
	for i, e := range tree.elems {
		if id, _, ok := elementID(ctx, e.dict); ok {
			if _, dup := byIdent[id]; !dup {
				byIdent[id] = i
			}
		}
	}
	view := structureView{elements: make([]viewElement, len(tree.elems)), roles: roleMapView(tree)}
	// The model lists a parent before its kids, so walking it backwards finds every kid's text already
	// read — one pass, not a re-walk of each subtree.
	for i := len(tree.elems) - 1; i >= 0; i-- {
		e := tree.elems[i]
		v := viewElement{id: e.objNr, parent: -1, kind: e.kind, standard: standardRole(tree, e.kind), page: pageNr[e.pgObj], at: -1}
		if e.parent != nil {
			v.parent = index[e.parent]
		}
		var b treeText
		type pagedBox struct {
			page int
			box  [4]float64
		}
		var boxes []pagedBox
		for _, k := range e.kids {
			switch k.kind {
			case kidMCID, kidMCR:
				v.marked = true
				pg := pageNr[k.pgObj]
				text := textAt[[3]int{pg, 0, k.mcid}]
				box, found := rectAt[[3]int{pg, 0, k.mcid}]
				if k.stm > 0 {
					// **Narrow FIRST, page index as the fallback.** A kid naming a stream the page
					// walk reached is read there and nowhere else. A kid naming one it did not reach
					// — an annotation appearance stream, a form drawn nowhere, one past the nesting
					// ceiling, a dangling `/Stm` — falls back to what this reader has always done,
					// so the change cannot take text away from a document it was not written for.
					if t, ok := textByStm[[3]int{pg, k.stm, k.mcid}]; ok {
						text = t
						box, found = rectByStm[[3]int{pg, k.stm, k.mcid}]
					}
				}
				b.join(text)
				if v.page == 0 {
					v.page = pg
				}
				if found {
					boxes = append(boxes, pagedBox{pg, box})
				}
			case kidElement:
				if k.elem == nil {
					continue
				}
				j := index[k.elem]
				v.kids = append(v.kids, j)
				view.elements[j].at = b.join(&view.elements[j].joined)
				view.elements[j].joined = treeText{} // read once, by this parent
				if v.page == 0 {
					v.page = view.elements[j].page
				}
				if kid := view.elements[j]; kid.hasRect {
					boxes = append(boxes, pagedBox{kid.page, kid.rect})
				}
			}
		}
		v.text, v.joined = string(b.text), b
		// The box is on the element's own page: a paragraph continuing onto the next page is outlined
		// where it starts, which is where the viewer is taken.
		for _, pb := range boxes {
			if pb.page != v.page {
				continue
			}
			if v.hasRect {
				v.rect = unionBox(v.rect, pb.box)
			} else {
				v.rect, v.hasRect = pb.box, true
			}
		}
		if v.page > 0 && v.hasRect {
			v.place = placeOnPage(spaceOfPage(v.page), v.rect)
		}
		if o, ok := e.dict["Alt"]; ok {
			if s, aerr := ctx.XRefTable.DereferenceStringOrHexLiteral(o, model.V10, nil); aerr == nil {
				v.alt, v.hasAlt = s, true
			}
		}
		v.scope = tableScope(ctx, e.attrs)
		v.colSpan, v.rowSpan = tableSpan(ctx, e.attrs, "ColSpan"), tableSpan(ctx, e.attrs, "RowSpan")
		for _, a := range tableAttributes(ctx, e.attrs) {
			names, herr := ctx.DereferenceArray(a["Headers"])
			if herr != nil || names == nil {
				continue
			}
			for _, n := range names {
				if id, _, ok := byteString(ctx, n); ok {
					if j, known := byIdent[id]; known {
						v.headers = append(v.headers, j)
					}
				}
			}
			break
		}
		if e.objNr == 0 {
			view.unaddressable++
		}
		view.elements[i] = v
	}
	for i := range view.elements {
		view.elements[i].joined = treeText{} // the roots', which no parent read
	}
	return view, nil
}

// tableAttributes is the attribute objects owned by `/O /Table` among attrs, which may be one attribute
// object or an array of them (with revision numbers between, which are skipped) — in the order written.
func tableAttributes(ctx *model.Context, attrs types.Object) []types.Dict {
	if attrs == nil {
		return nil
	}
	o, err := ctx.Dereference(attrs)
	if err != nil || o == nil {
		return nil
	}
	objs := []types.Object{o}
	if arr, ok := o.(types.Array); ok {
		objs = arr
	}
	var out []types.Dict
	for _, a := range objs {
		d, derr := ctx.DereferenceDict(a)
		if derr != nil || d == nil {
			continue
		}
		if owner := d.NameEntry("O"); owner != nil && *owner == "Table" {
			out = append(out, d)
		}
	}
	return out
}

// tableScope is `/Scope` from the first Table attribute object among attrs that names one.
func tableScope(ctx *model.Context, attrs types.Object) string {
	for _, d := range tableAttributes(ctx, attrs) {
		if s := d.NameEntry("Scope"); s != nil {
			return *s
		}
	}
	return ""
}

// tableSpan is a cell's `/ColSpan` or `/RowSpan`: the first Table attribute object's value that is an
// integer, else 1 — the reading the checker takes (`uacheck`'s `spanOf`, after veraPDF's).
func tableSpan(ctx *model.Context, attrs types.Object, key string) int {
	for _, d := range tableAttributes(ctx, attrs) {
		if d[key] == nil {
			continue
		}
		if n, err := ctx.DereferenceInteger(d[key]); err == nil && n != nil {
			return n.Value()
		}
	}
	return 1
}

// standardRole resolves a structure type through the document's role map, the way ISO 32000-1 §14.7.3
// Note 2 says a reader does: follow the chain until it reaches a type the reader RECOGNISES or returns to
// one already seen (P03.S01).
//
// It stopped after ten hops, and at nothing it recognised, so `/Alpha → /P → /Zed` read as `/Zed` and a
// chain of eleven names read as the eleventh — the same misreading `uacheck.standardType` had, and measured
// against veraPDF there. The independence between this and the checker's walk guards against one side's
// bugs and could not guard against a shared misreading of the spec, which is what this was.
//
// The START is followed, not recognised — a standard type the map sends elsewhere reads as where it is
// sent, as veraPDF reads it. A loop answers the name as written: there is no type at the end of it, and the
// Tags panel shows what the document says rather than a guess.
//
// **Memoised per tree, for every name on the path it walks** (P03's phase-close review). Removing the ten-hop
// bound made the cost elements × chain length, and every element of a crafted tree can start a different
// link of one long chain: 20,000 took 60 s, measured, on the Tags panel's route. Every name a walk passes
// through answers what the walk answered — a name on a chain reaches the same end, and a name on or leading
// into a loop answers itself — so one walk settles them all, as `uacheck.standardType` does (the one exception, a loop closing on a
// standard start, is handled where it is found). The role map is
// written only when the tree is read, so the memo never goes stale.
func standardRole(tree *structTree, kind string) string {
	if a, ok := tree.roles[kind]; ok {
		return a.of(kind)
	}
	path := []string{kind}
	seen := map[string]bool{kind: true}
	at := kind
	var res roleAnswer
	for {
		next, ok := tree.roleMap[at]
		if !ok || next == at {
			res = roleAnswer{to: at}
			break
		}
		if seen[next] {
			res = roleAnswer{loop: true}
			// A loop back onto a STANDARD start: every other name on it reaches that start by mapping and
			// stops there, and the start's own answer — itself — is the same string.
			if next == kind && standardStructTypes[kind] {
				res = roleAnswer{to: kind}
			}
			break
		}
		if standardStructTypes[next] {
			res = roleAnswer{to: next}
			break
		}
		// A name already walked is not standard (the walk stops before one), so its answer is this one's.
		if a, ok := tree.roles[next]; ok {
			res = a
			break
		}
		seen[next] = true
		path = append(path, next)
		at = next
	}
	if tree.roles == nil {
		tree.roles = map[string]roleAnswer{}
	}
	for _, p := range path {
		tree.roles[p] = res
	}
	return res.of(kind)
}

// roleAnswer is one memoised standardRole walk: the type it reached, or that it found a loop — in which case
// every name on it answers itself.
type roleAnswer struct {
	to   string
	loop bool
}

func (a roleAnswer) of(kind string) string {
	if a.loop {
		return kind
	}
	return a.to
}

// unionBox is the smallest box holding both.
func unionBox(a, b [4]float64) [4]float64 {
	return [4]float64{math.Min(a[0], b[0]), math.Min(a[1], b[1]), math.Max(a[2], b[2]), math.Max(a[3], b[3])}
}

// StructureElement is one element of a document's existing structure tree, as the Tags panel shows
// it — `PLAN-accessibility.md` P09.S06a.
//
// The JSON tags are the tree route's field names (`internal/server/tags.go`), held equal by a server test,
// so `nib tag tree --json` prints what the Tags panel reads (P10.S01).
type StructureElement struct {
	// ID is the object number an edit names; 0 for an element written inline.
	ID int `json:"id"`
	// Parent and Kids are indices into the tree's Elements; Parent is -1 for an element under the root.
	Parent int   `json:"parent"`
	Kids   []int `json:"kids"`
	// Kind is `/S` as written; Standard is what the role map resolves it to.
	Kind     string `json:"kind"`
	Standard string `json:"standard"`
	Page     int    `json:"page"`
	Text     string `json:"text"`
	Alt      string `json:"alt"`
	HasAlt   bool   `json:"hasAlt"`
	Scope    string `json:"scope"`
	// ColSpan and RowSpan are how many columns and rows a table cell spans, 1 where it declares none.
	// Headers are the elements a cell's `/Headers` names, as indices into the tree's Elements.
	ColSpan int   `json:"colSpan"`
	RowSpan int   `json:"rowSpan"`
	Headers []int `json:"headers"`
	// Rect is the element's estimated extent on Page in PDF user space, all zero when it draws no text;
	// Place is Rect as fractions of the page AS DISPLAYED — left, top, right, bottom from the top-left of the
	// crop box turned by `/Rotate` (ADR-088) — and is what a client places the element by; all zero where Rect is.
	Rect  [4]float64 `json:"rect"`
	Place [4]float64 `json:"place"`
}

// RoleMapping is one entry of a document's role map (ADR-127): a custom structure type and what it means.
type RoleMapping struct {
	// Name is the custom type; To is the type the role map sends it to, as written; Standard is the standard
	// type that leads to — Name itself where the map leads it in a circle.
	Name     string `json:"name"`
	To       string `json:"to"`
	Standard string `json:"standard"`
	// Elements is how many elements are typed with Name. A mapping cannot be removed while any is.
	Elements int `json:"elements"`
}

// StructureTree is a document's existing structure tree as reviewable values.
type StructureTree struct {
	// Tagged is false for a document with no structure tree, and Elements is then empty.
	Tagged        bool               `json:"tagged"`
	Unaddressable int                `json:"unaddressable"`
	Elements      []StructureElement `json:"elements"`
	// RoleMap is the document's role map, sorted by name; empty, never nil.
	RoleMap []RoleMapping `json:"roleMap"`
}

// ReadStructure reads pdf's existing structure tree. It writes nothing, and a document with no tree is
// an answer — untagged — not an error.
func ReadStructure(pdf []byte) (StructureTree, error) {
	t, _, err := ReadStructureJoined(pdf)
	return t, err
}

// ReadStructureJoined is ReadStructure and, for each element, where its Text begins in its parent's Text — -1 where it
// adds none (no glyphs) or has no parent. The export reader cuts a formula out of its parent's words there and nowhere
// else: a search for the formula's glyphs in the words finds a one-letter formula inside a word (R1). Kept off
// StructureElement because that is the tree route's wire shape (`TestTheCLIsJSONIsTheRoutesShape`).
func ReadStructureJoined(pdf []byte) (StructureTree, []int, error) {
	v, err := readStructureView(pdf)
	if errors.Is(err, errNoStructTree) {
		return StructureTree{Elements: []StructureElement{}, RoleMap: []RoleMapping{}}, nil, nil
	}
	if err != nil {
		return StructureTree{}, nil, err
	}
	at := make([]int, len(v.elements))
	for i, e := range v.elements {
		at[i] = e.at
	}
	out := StructureTree{Tagged: true, Unaddressable: v.unaddressable, Elements: make([]StructureElement, len(v.elements)),
		RoleMap: make([]RoleMapping, len(v.roles))}
	for i, r := range v.roles {
		out.RoleMap[i] = RoleMapping{Name: r.name, To: r.to, Standard: r.standard, Elements: r.elements}
	}
	for i, e := range v.elements {
		out.Elements[i] = StructureElement{
			ID: e.id, Parent: e.parent, Kids: append([]int{}, e.kids...), Kind: e.kind, Standard: e.standard,
			Page: e.page, Text: e.text, Alt: e.alt, HasAlt: e.hasAlt, Scope: e.scope,
			ColSpan: e.colSpan, RowSpan: e.rowSpan, Headers: append([]int{}, e.headers...), Rect: e.rect, Place: e.place,
		}
	}
	return out, at, nil
}
