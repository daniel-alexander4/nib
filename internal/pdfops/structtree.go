package pdfops

import (
	"fmt"
	"nib/internal/pdfread"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// The structure tree as a typed model — `PLAN-accessibility.md` P05.S02, D8.
//
// # Why a model and not more dictionary walking
//
// D8: *"pdfcpu has no builder, so nib gets one: a typed tree that parses an existing
// `/StructTreeRoot`, mutates it, and writes it back, with `/ParentTree`, `/StructParents` and MCIDs
// maintained as invariants of the model rather than by each caller."*
//
// This slice is the READ half. Nothing here mutates anything.
//
// # What a real tree contains, measured rather than sketched
//
// A LibreOffice HTML conversion, 36 elements, is the reference this was built against:
//
//   - root keys `Type`, `K`, `ParentTree`, **`RoleMap`** — and **no `/ParentTreeNextKey`**, so
//     nothing may depend on that key existing;
//   - **fifteen** distinct element types, four of them role-mapped custom names (`Heading 1`,
//     `Text body`, `Table Contents`, `Table Heading`) beside the standard `H2`, `L`, `LI`, `Lbl`,
//     `LBody`, `Table`, `TR`, `TH`, `TD`, `Link`, `Document`;
//   - `/K` entries of three kinds in one document: 36 indirect references, **23 integer MCIDs**, and
//     an **`OBJR`** dictionary for the `<a href>`'s annotation;
//   - `/A` attributes on 23 of the 36 elements.
//
// A model that handles only "elements with element children" describes none of that.

// kidKind classifies one entry of a `/K` array, which is the only place a structure tree branches.
type kidKind int

const (
	// kidElement is a child structure element, whether reached through an indirect reference or
	// written inline as a dictionary. Both are legal and both appear in the wild.
	kidElement kidKind = iota
	// kidMCID is an integer: a marked-content sequence on the element's own `/Pg`.
	kidMCID
	// kidMCR is a `/Type /MCR` dictionary — a marked-content reference naming its own page, used
	// when an element's content is not on the page its parent named.
	kidMCR
	// kidOBJR is a `/Type /OBJR` dictionary — a reference to a whole object, in practice an
	// annotation. Measured: one per `<a href>` in a LibreOffice conversion.
	kidOBJR
)

// structKid is one entry of an element's `/K`.
type structKid struct {
	kind kidKind
	elem *structElem // kidElement only
	mcid int         // kidMCID and kidMCR
	// pgObj is the object number of the page this kid's content is on: from the MCR's own `/Pg`
	// where it has one, otherwise inherited from the element. Zero when nothing named a page.
	pgObj int
	// pgLive says whether pgObj is still a page in the page tree — the same question `structElem`
	// asks of its own `/Pg`, asked of the kid, because an element that owns no MCID has no `/Pg`
	// and is anchored entirely through its kids. Added at P06.S07: a `/Form` element describing a
	// widget anchors through an `OBJR`, and `anchored()` counted it as reaching nothing.
	pgLive bool
	// obj is the referenced object for kidOBJR.
	obj int
	// stm is the object number an MCR's `/Stm` names — the content stream the marked-content sequence
	// actually lives in — or 0 when the kid does not name one.
	//
	// **Zero is not "unknown", it is "the page's own stream", and the spec says so both ways.** For an
	// MCR, ISO 32000-1 Table 324: *"If this entry is absent, the marked-content sequence shall be
	// contained in the content stream of the page identified by Pg."* For a bare integer, §14.7.4.2
	// admits the form at all only *"in the common case where the marked-content sequence is contained
	// in the content stream of the page that is specified in the Pg entry"*. So `kidMCID` is 0 by
	// definition and not by omission.
	//
	// Read only from an indirect reference, because Table 324 says `/Stm` *"shall be an indirect
	// reference"* — a direct stream there is a document nib does not guess at.
	//
	// The generation is not kept, and need not be: pdfcpu's `FindTableEntry` takes a generation and
	// ignores it, resolving by object number alone (v0.16.2, `model/xreftable.go:391-396`), so a reference
	// rebuilt at generation 0 reaches the same object (/pending 644 #3, measured).
	stm int
	// stmMalformed is a `/Stm` that is PRESENT and is not an indirect reference. stm is 0 for it, which
	// means "the page's own stream" — so without this the checker and the Tags panel read the kid as page
	// content while the artifact edit, re-reading the key, refused it as form content (/pending 644). It is
	// the one reading: every consumer asks this field, never `raw`.
	stmMalformed bool
	raw          types.Object
}

// structElem is one `/StructElem`.
type structElem struct {
	// objNr is the element's object number, or 0 for an element written inline inside its parent's
	// `/K`. **Identity is the object number**, never the dictionary's content — see the note on
	// readStructTree's visited set.
	objNr int
	dict  types.Dict
	// kind is `/S` verbatim. It may be a role-mapped custom name, so it is NOT interpreted here;
	// `roleMap` is carried alongside so a caller can resolve one without a second parse.
	kind string
	// pgObj is the object number of `/Pg`, or 0. `pgLive` says whether that page is still in the
	// page tree — an element pointing at a page that was removed is what `orphaned()` is about.
	pgObj  int
	pgLive bool
	kids   []structKid
	parent *structElem
	// attrs is `/A` verbatim, present on most elements of a real document and never inspected here.
	attrs types.Object
}

// structTree is a parsed `/StructTreeRoot`.
type structTree struct {
	root types.Dict
	// roleMap maps a document's custom structure names to standard ones. Carried because an element
	// typed `Preformatted Text` means nothing without it. Written only here, when the tree is read.
	roleMap map[string]string
	// roles memoises standardRole over roleMap.
	roles map[string]roleAnswer
	// elems is every element reachable from the root, in discovery order.
	elems []*structElem
	// byObj indexes the elements that have an object number.
	byObj map[int]*structElem
	// pages caches the page dictionaries the writers have resolved, by page number. See `page`.
	pages map[int]treePage
	// walked is every page as `pdfread.Pages` answers it, taken on the first miss (/pending 753): the writers
	// ask for page after page, and one `PageDict` per page is itself a walk from the root.
	walked []pdfread.Page
	// keyFloor is the lowest `/ParentTree` key nothing has claimed, once `allocParentTreeKey` has
	// worked it out; keyFloorKnown says whether it has. Every new entry raises it (`claimParentTreeKey`),
	// so the walk that finds it runs once per tree rather than once per annotation.
	keyFloor      int
	keyFloorKnown bool
	// mcidFloor is, per page, one past the highest `/MCID` the page's own content marks, read once per tree by
	// `nextMCID` (/pending 971). Every MCID a writer then hands out comes from there, so it is below the row's
	// length when the next one is asked for.
	mcidFloor map[int]int
}

// treePage is one resolved page: its dictionary and the reference an element's `/Pg` names.
type treePage struct {
	dict types.Dict
	ref  *types.IndirectRef
}

// walkedPage is page pageNr from the tree's one walk of the pages (`pageAt`), taken on first use — for a writer
// that wants what `page` does not keep (the inherited attributes) or an unreadable page's error as it stands.
func (t *structTree) walkedPage(ctx *model.Context, pageNr int) pdfread.Page {
	if t.walked == nil {
		t.walked = pdfread.Pages(ctx)
	}
	return pageAt(ctx, t.walked, pageNr)
}

// page resolves a page for the structure writers, once per page per tree.
//
// **pdfcpu's `PageDict` walks the page tree from the root on every call**, and the writers ask for
// the page once per marked run — so resolving it each time made tagging a long document quadratic
// (see `parentTreeKey`). The cached dictionary is the live object in the xref table, not a copy:
// every writer mutates a page in place (`/StructParents`, `setPageContent`'s `/Contents`), so what
// the cache holds and what the document holds cannot diverge. It does not survive a change to the
// page tree, and nothing that tags content adds or removes a page.
func (t *structTree) page(ctx *model.Context, pageNr int) (types.Dict, *types.IndirectRef, error) {
	if p, ok := t.pages[pageNr]; ok {
		return p.dict, p.ref, nil
	}
	pg := t.walkedPage(ctx, pageNr)
	d, ref, err := pg.Dict, pg.Ref, pg.Err
	if err != nil || d == nil {
		return nil, nil, fmt.Errorf("pdfops: page %d does not resolve: %w", pageNr, err)
	}
	if ref == nil {
		return nil, nil, fmt.Errorf("pdfops: page %d has no indirect reference: %w", pageNr, err)
	}
	if t.pages == nil {
		t.pages = map[int]treePage{}
	}
	t.pages[pageNr] = treePage{dict: d, ref: ref}
	return d, ref, nil
}

// elements returns how many structure elements the tree actually contains.
func (t *structTree) elements() int { return len(t.elems) }

// anchored returns how many elements name a page that is still in the page tree.
func (t *structTree) anchored() int {
	n := 0
	for _, e := range t.elems {
		if e.pgLive {
			n++
			continue
		}
		// **An element with no `/Pg` of its own may still reach live content through a kid**, and
		// until P06.S07 this counted it as reaching nothing. A grouping element deliberately has no
		// `/Pg` (`addGroupingElement` says why), and the only correct way to describe an annotation
		// is a `/Form` element whose `OBJR` kid names the page — so a correctly tagged form scored
		// `anchored == 0` and `orphaned()` called it a lie. An MCR kid on another page is the same
		// shape one step over.
		//
		// This is strictly more accurate and not laxer: the question `orphaned()` asks is whether
		// ANYTHING in the tree reaches live content, and a kid pointing at a live page does.
		for _, k := range e.kids {
			if k.pgLive {
				n++
				break
			}
		}
	}
	return n
}

// describedPages returns the object numbers of pages whose CONTENT some element references — by an
// MCID, or an MCR naming its page.
//
// **Not every page an element names** (`/pending 495`). An OBJR's `/Pg` says which page an annotation
// sits on, and an element's own `/Pg` says where its MCIDs would be; neither describes a byte of the
// page's content stream. Counting them, a form authored on an untagged text PDF — one `/Form` element
// per widget and nothing else — read as a document with no undescribed page, while veraPDF failed its
// body text on 7.1 t3.
func (t *structTree) describedPages() map[int]bool {
	out := map[int]bool{}
	for _, e := range t.elems {
		for _, k := range e.kids {
			if (k.kind == kidMCID || k.kind == kidMCR) && k.pgObj != 0 {
				out[k.pgObj] = true
			}
		}
	}
	return out
}

// errNoStructTree is returned when the catalog has no `/StructTreeRoot`. It is not a failure: most
// documents have no tree, and a caller asking about one needs to tell "absent" from "malformed".
var errNoStructTree = fmt.Errorf("pdfops: the document has no structure tree")

// readStructTree parses the document's structure tree.
//
// # Identity is the object number, and that is a correction
//
// `inspectTags` keyed its visited set on `d.String()` — the dictionary's CONTENT — so two elements
// with byte-identical dictionaries were walked once and counted once. Measured on a fixture with
// two identical `<< /Type /StructElem /S /P /P 7 0 R /Pg 3 0 R >>` siblings: it reported ONE.
// Real documents produce identical siblings easily.
//
// Keying on the object number is correct and is also why elements written INLINE need care: they
// have no object number, so they cannot be in the visited set at all. That is safe — an inline
// dictionary is reachable from exactly one place by construction, so it cannot be revisited.
//
// # Refusing beats partially parsing
//
// A `/K` entry this cannot classify is an ERROR. The alternative — skip it and carry on — produces a
// model describing fewer children than the document has, and every count taken from it is quietly
// wrong. That is the failure mode the whole slice exists to avoid, so it cannot be the failure mode
// of the parser itself.
func readStructTree(ctx *model.Context, livePages map[int]bool) (*structTree, error) {
	cat, err := ctx.XRefTable.Catalog()
	if err != nil {
		return nil, err
	}
	st, ok := cat["StructTreeRoot"]
	if !ok {
		return nil, errNoStructTree
	}
	root, err := ctx.DereferenceDict(st)
	if err != nil || root == nil {
		return nil, fmt.Errorf("pdfops: /StructTreeRoot does not resolve to a dictionary: %w", err)
	}
	t := &structTree{root: root, roleMap: map[string]string{}, byObj: map[int]*structElem{}}

	if rm, rerr := ctx.DereferenceDict(root["RoleMap"]); rerr == nil && rm != nil {
		// A value may be an indirect name, which the checker's resolver dereferences (`uacheck.Document.name`);
		// reading only direct names typed `/Alpha → 12 0 R (/P)` as P in the checker and as Alpha in the Tags
		// panel (P03's phase-close review).
		for k, v := range rm {
			if n, err := ctx.DereferenceName(v, model.V10, nil); err == nil && n.Value() != "" {
				t.roleMap[k] = n.Value()
			}
		}
	}

	visited := map[int]bool{}
	kids, err := t.readKids(ctx, root["K"], nil, 0, livePages, visited, 0)
	if err != nil {
		return nil, err
	}
	// The root's own `/K` holds the top-level elements; anything else there is a document nib
	// cannot represent rather than one it should guess about.
	for _, k := range kids {
		if k.kind != kidElement {
			return nil, fmt.Errorf("pdfops: /StructTreeRoot's /K holds a %s, which is only legal "+
				"under an element", k.kindName())
		}
	}
	return t, nil
}

// maxStructDepth bounds recursion, and it is a second line of defence rather than the working one.
//
// The visited set stops every cycle that can actually be built: a cycle needs an element to be
// reached twice, which needs an indirect reference, which the set catches. **Measured — raising this
// bound to 100,000 leaves every test green**, because with the set in place nothing ever recurses
// deep enough to reach it. It is not dead code and it is not tested coverage either, and saying so
// beats implying the latter.
//
// It stays because the failure it guards is unrecoverable — `/pending 454` is this repo's standing
// lesson about walking a PDF without a bound — and because the set is one edit away from being
// weakened by someone who has this comment and not that history.
const maxStructDepth = 200

func (t *structTree) readKids(ctx *model.Context, o types.Object, parent *structElem,
	inheritPg int, livePages map[int]bool, visited map[int]bool, depth int) ([]structKid, error) {

	if o == nil {
		return nil, nil
	}
	if depth > maxStructDepth {
		return nil, fmt.Errorf("pdfops: the structure tree nests deeper than %d levels — it is "+
			"cyclic or malformed", maxStructDepth)
	}
	// `/K` may be a single entry rather than an array; normalise to a list.
	var entries []types.Object
	if arr, aerr := ctx.DereferenceArray(o); aerr == nil && arr != nil {
		entries = arr
	} else {
		entries = []types.Object{o}
	}

	var out []structKid
	for _, raw := range entries {
		k, err := t.readKid(ctx, raw, parent, inheritPg, livePages, visited, depth)
		if err != nil {
			return nil, err
		}
		if k != nil {
			out = append(out, *k)
		}
	}
	return out, nil
}

// kidDictType is what a dictionary under a `/K` is, for the reader and for a carry that rewrites one (ADR-009):
// its `/Type`, and a structure element where it has none. `/Type` is OPTIONAL on a structure element (ISO 32000-1
// table 323), so an untyped dictionary under a `/K` is an element; refusing it would reject documents that are
// legal and common. An MCR and an OBJR are required to say so (tables 324, 325).
func kidDictType(d types.Dict) string {
	if n := d.NameEntry("Type"); n != nil {
		return *n
	}
	return "StructElem"
}

func (t *structTree) readKid(ctx *model.Context, raw types.Object, parent *structElem,
	inheritPg int, livePages map[int]bool, visited map[int]bool, depth int) (*structKid, error) {

	// An integer is an MCID on the element's own page.
	if n, ok := raw.(types.Integer); ok {
		return &structKid{kind: kidMCID, mcid: n.Value(), pgObj: inheritPg,
			pgLive: livePages[inheritPg], raw: raw}, nil
	}

	objNr := 0
	if ind, ok := raw.(types.IndirectRef); ok {
		objNr = ind.ObjectNumber.Value()
		if visited[objNr] {
			// Already walked: a tree whose elements point back at their parents is ordinary.
			return nil, nil
		}
	}
	d, err := ctx.DereferenceDict(raw)
	if err != nil || d == nil {
		return nil, fmt.Errorf("pdfops: a /K entry is neither an integer nor a dictionary (%T) — "+
			"this tree holds something the model cannot represent", raw)
	}

	ty := kidDictType(d)
	switch ty {
	case "MCR":
		pg := inheritPg
		if ind, ok := d["Pg"].(types.IndirectRef); ok {
			pg = ind.ObjectNumber.Value()
		}
		mcid := 0
		if n := d.IntEntry("MCID"); n != nil {
			mcid = *n
		}
		stm, stmMalformed := 0, false
		if o, has := d["Stm"]; has {
			if ind, ok := o.(types.IndirectRef); ok {
				stm = ind.ObjectNumber.Value()
			} else {
				stmMalformed = true
			}
		}
		return &structKid{kind: kidMCR, mcid: mcid, pgObj: pg, pgLive: livePages[pg], stm: stm,
			stmMalformed: stmMalformed, raw: raw}, nil
	case "OBJR":
		obj := 0
		if ind, ok := d["Obj"].(types.IndirectRef); ok {
			obj = ind.ObjectNumber.Value()
		}
		pg := inheritPg
		if ind, ok := d["Pg"].(types.IndirectRef); ok {
			pg = ind.ObjectNumber.Value()
		}
		return &structKid{kind: kidOBJR, obj: obj, pgObj: pg, pgLive: livePages[pg], raw: raw}, nil
	case "StructElem":
		// Typed so or untyped (`kidDictType`); the `/S` check below is what actually identifies one.
	default:
		return nil, fmt.Errorf("pdfops: a /K entry has /Type /%s, which the model cannot "+
			"represent — it is neither a structure element, an MCR nor an OBJR", ty)
	}

	if objNr != 0 {
		visited[objNr] = true
	}
	e := &structElem{objNr: objNr, dict: d, parent: parent, attrs: d["A"]}
	if n := d.NameEntry("S"); n != nil {
		e.kind = *n
	} else {
		return nil, fmt.Errorf("pdfops: a /K entry is a dictionary with no /S — it is not a " +
			"structure element and the model cannot say what it is")
	}
	e.pgObj = inheritPg
	if ind, ok := d["Pg"].(types.IndirectRef); ok {
		e.pgObj = ind.ObjectNumber.Value()
	}
	e.pgLive = e.pgObj != 0 && livePages[e.pgObj]

	t.elems = append(t.elems, e)
	if objNr != 0 {
		t.byObj[objNr] = e
	}
	kids, err := t.readKids(ctx, d["K"], e, e.pgObj, livePages, visited, depth+1)
	if err != nil {
		return nil, err
	}
	e.kids = kids
	return &structKid{kind: kidElement, elem: e, pgObj: e.pgObj, raw: raw}, nil
}

// kindName is for error messages.
func (k structKid) kindName() string {
	switch k.kind {
	case kidElement:
		return "structure element"
	case kidMCID:
		return "marked-content id"
	case kidMCR:
		return "marked-content reference"
	case kidOBJR:
		return "object reference"
	}
	return "unknown kid"
}
