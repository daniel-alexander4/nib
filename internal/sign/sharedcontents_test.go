package sign

import (
	"fmt"
	"testing"
)

// TestOneContentsObjectIsReadOnceHoweverManyRecordsNameIt is /pending 1030 (1). Resolving an indirect object reads it
// from the file again every time, and the sweep read and parsed each record's `/Contents` before any ceiling bound, so
// N dictionaries naming one B-byte `/Contents` cost N×B and N parses: 4,000 records sharing a 256 KiB blob — a 1 MB
// file — took 1m50s to sweep, and 144 ms once the object is read once. The paired arm: records with their own DIRECT
// `/Contents` are each read, so the counter counts reads and is not stuck at a constant.
func TestOneContentsObjectIsReadOnceHoweverManyRecordsNameIt(t *testing.T) {
	id := newIdentity(t, "Alice")
	blob := fmt.Sprintf("<%x>", detached(t, id)([]byte("x")))
	const n = 200
	sig := func(contents string) string {
		return "<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /adbe.pkcs7.detached /ByteRange [0 10 20 30] /Contents " + contents + " >>"
	}

	shared := []sobj{{num: 900, body: blob}}
	own := []sobj{}
	for k := 0; k < n; k++ {
		shared = append(shared, sobj{num: 1000 + k, body: sig("900 0 R")})
		own = append(own, sobj{num: 1000 + k, body: sig(blob)})
	}
	for _, c := range []struct {
		name       string
		objs       []sobj
		wantReads  int
		wantParses int
	}{
		// the base revision's own signature, then ONE read of object 900 for all n records
		{"naming one /Contents object", shared, 2, 2},
		{"each with its own direct /Contents", own, n + 1, n + 1},
	} {
		doc := synthRevision(t, synthSigned(t, id), c.objs, 1)
		revs, st, err := sweep(doc)
		if err != nil {
			t.Fatalf("%s: sweep: %v", c.name, err)
		}
		// STIMULUS: every record is still read as one, and every one names the signer the shared blob names.
		if len(revs) != n+1 {
			t.Fatalf("%s: %d records, want %d", c.name, len(revs), n+1)
		}
		for _, r := range revs {
			if r.named != id.fp || r.Cause == CauseUnparseableContents || !r.hasContents {
				t.Fatalf("%s: record %d reads named %q, cause %q, contents %v — the memo changed what a record says",
					c.name, r.Obj, r.named, r.Cause, r.hasContents)
			}
		}
		if st.contentsRead != c.wantReads || st.contentsParsed != c.wantParses {
			t.Errorf("%s: %d /Contents reads and %d parses, want %d and %d", c.name, st.contentsRead, st.contentsParsed, c.wantReads, c.wantParses)
		}
	}
}

// TestARecordOfAnotherFilterIsNeverParsed holds the memo to the sweep's old order: a `/Contents` is parsed as PKCS#7
// only for an `/Adobe.PPKLite` record, so a dictionary of another filter costs its read and nothing more. The paired
// arm is the PPKLite record beside it, which is parsed.
func TestARecordOfAnotherFilterIsNeverParsed(t *testing.T) {
	id := newIdentity(t, "Alice")
	blob := fmt.Sprintf("<%x>", detached(t, id)([]byte("x")))
	doc := synthRevision(t, synthSigned(t, id), []sobj{
		{num: 1000, body: "<< /Type /Sig /Filter /Entrust.PPKEF /ByteRange [0 10 20 30] /Contents " + blob + " >>"},
	}, 1)
	revs, st, err := sweep(doc)
	if err != nil {
		t.Fatal(err)
	}
	if r := recordFor(t, revs, 1000); r.Cause != CauseUnsupportedFilter {
		t.Fatalf("the other filter's record reads cause %q, want %q", r.Cause, CauseUnsupportedFilter)
	}
	if st.contentsRead != 2 || st.contentsParsed != 1 {
		t.Errorf("%d reads and %d parses, want 2 and 1: only the PPKLite record is parsed", st.contentsRead, st.contentsParsed)
	}
}
