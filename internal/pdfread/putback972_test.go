package pdfread

import (
	"math/rand"
	"reflect"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// putBackAnnotsBySearch is the put-back as it was before /pending 972 — the oracle the one-pass build is held to — with
// /pending 1006's anchor: a kept direct dictionary, by its identity, stands where a reference does.
func putBackAnnotsBySearch(original, validated types.Array, aside []asideAnnot) types.Array {
	out := append(types.Array{}, validated...)
	for _, a := range aside {
		at := len(out)
	find:
		for _, later := range original[a.at+1:] {
			lk, ok := annotKeyOf(later)
			if !ok {
				continue
			}
			for i, o := range out {
				if k, ok := annotKeyOf(o); ok && k == lk {
					at = i
					break find
				}
			}
		}
		out = append(out, nil)
		copy(out[at+1:], out[at:])
		out[at] = a.entry
	}
	return out
}

// /pending 972: the one-pass put-back puts every entry where the search did, on arrays of every shape — set-aside
// dictionaries, survivors, references the validator dropped, a non-reference it kept — with no reference twice.
func TestThePutBackPlacesEachEntryWhereTheSearchDid(t *testing.T) {
	rng := rand.New(rand.NewSource(972))
	for trial := 0; trial < 2000; trial++ {
		var original, validated types.Array
		var aside []asideAnnot
		for i, n := 0, rng.Intn(14); i < n; i++ {
			switch rng.Intn(5) {
			case 4: // a direct annotation the validator kept
				d := types.Dict{"Kept": types.Integer(i)}
				original = append(original, d)
				validated = append(validated, d)
			case 0:
				d := types.Dict{"N": types.Integer(i)}
				original = append(original, d)
				aside = append(aside, asideAnnot{at: i, entry: d})
			case 1:
				original = append(original, *types.NewIndirectRef(1000+i, 0)) // dropped
			case 2:
				r := *types.NewIndirectRef(i+1, 0)
				original = append(original, r)
				validated = append(validated, r)
			default:
				o := types.Integer(i)
				original = append(original, o)
				validated = append(validated, o)
			}
		}
		got := putBackAnnots(original, validated, aside)
		want := putBackAnnotsBySearch(original, validated, aside)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("trial %d: original %v validated %v: put back %v, the search put %v", trial, original, validated, got, want)
		}
	}
}

// /pending 972: the shape that made the search cubic — every set-aside entry ahead of references the validator
// dropped — is linear now: 4,000 of each was minutes.
func TestThePutBackIsLinearInTheWorstShape(t *testing.T) {
	const n = 4000
	var original, validated types.Array
	var aside []asideAnnot
	for i := 0; i < n; i++ {
		d := types.Dict{"N": types.Integer(i)}
		original = append(original, d)
		aside = append(aside, asideAnnot{at: i, entry: d})
	}
	for i := 0; i < n; i++ {
		original = append(original, *types.NewIndirectRef(100000+i, 0))
		validated = append(validated, *types.NewIndirectRef(200000+i, 0))
	}
	start := time.Now()
	out := putBackAnnots(original, validated, aside)
	if took := time.Since(start); took > time.Second {
		t.Errorf("%d set-aside entries took %v to put back", n, took)
	}
	if len(out) != 2*n {
		t.Errorf("%d entries put back, want %d", len(out), 2*n)
	}
}

// /pending 1006: an entry set aside before a DIRECT annotation dictionary comes back before it, as the document wrote
// them — the put-back anchored on references only, and put it after.
func TestAnEntrySetAsideBeforeADirectAnnotationComesBackBeforeIt(t *testing.T) {
	aside := types.Dict{"Aside": types.Boolean(true)}
	direct := types.Dict{"Subtype": types.Name("Text")}
	got := putBackAnnots(types.Array{aside, direct}, types.Array{direct}, []asideAnnot{{at: 0, entry: aside}})
	if len(got) != 2 || !reflect.DeepEqual(got[0], aside) || !reflect.DeepEqual(got[1], direct) {
		t.Errorf("put back %v, want the set-aside entry first, then the direct annotation", got)
	}
}
