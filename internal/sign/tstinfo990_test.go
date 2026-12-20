package sign

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/digitorus/pkcs7"
)

// encapsulatedBlob is a PKCS#7 SignedData by id that ENCAPSULATES content — the `adbe.pkcs7.sha1` shape, whose content
// is the SHA-1 digest of the signed bytes — rather than detaching it.
func encapsulatedBlob(t *testing.T, id identity, content []byte) []byte {
	t.Helper()
	sd, err := pkcs7.NewSignedData(content)
	if err != nil {
		t.Fatal(err)
	}
	if err := sd.AddSigner(id.cert, id.signer, pkcs7.SignerInfoConfig{}); err != nil {
		t.Fatal(err)
	}
	der, err := sd.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// withLastBlob puts blob in the LAST signature's `/Contents` hole, zero-padded to the hole's length, so nothing else in
// the file moves.
func withLastBlob(t *testing.T, doc, blob []byte) []byte {
	t.Helper()
	start, end := -1, -1
	for i := 0; ; {
		at := bytes.Index(doc[i:], []byte("/Contents"))
		if at < 0 {
			break
		}
		at += i
		i = at + len("/Contents")
		lt := bytes.IndexByte(doc[at:], '<')
		if lt < 0 {
			break
		}
		s := at + lt + 1
		if gt := bytes.IndexByte(doc[s:], '>'); gt >= 1024 {
			start, end = s, s+gt
		}
	}
	if start < 0 {
		t.Fatal("setup: no signature /Contents")
	}
	h := hex.EncodeToString(blob)
	if len(h) > end-start {
		t.Fatalf("setup: the blob is %d hex characters, the hole %d", len(h), end-start)
	}
	out := append([]byte(nil), doc...)
	copy(out[start:end], h+strings.Repeat("0", end-start-len(h)))
	return out
}

// TestAnEncapsulatingSignatureRelabelledATimestampStillFailsTheDocument — /pending 990 (1). "A timestamp" was the label
// plus any encapsulated content, and the `adbe.pkcs7.sha1` shape encapsulates its digest: Bob's last signature, failing,
// with such a blob and relabelled `/ETSI.RFC3161`, dropped out of the signers and the document read valid. ADR-060 asks
// for an encapsulated TSTInfo; a digest is not one.
func TestAnEncapsulatingSignatureRelabelledATimestampStillFailsTheDocument(t *testing.T) {
	signed, a := aliceSigned(t)
	b := newIdentity(t, "Bob")
	two, err := SignApproval(signed, b.certPEM, b.keyPEM, Options{Name: "Bob", Reason: "I agree", When: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	digest := sha1.Sum([]byte("not the signed bytes"))
	doc := relabelTimestamp(t, withLastBlob(t, two, encapsulatedBlob(t, b, digest[:])))
	revs := mustSweep(t, doc)
	if len(revs) != 2 || revs[1].SubFilter != "ETSI.RFC3161" || revs[1].Cause != "" {
		t.Fatalf("STIMULUS: records %+v, want two well-formed, the last labelled ETSI.RFC3161", revs)
	}
	if revs[1].Timestamp {
		t.Errorf("a blob encapsulating a SHA-1 digest was read as a timestamp — it encapsulates no TSTInfo")
	}
	st := Verify(doc)
	if st.State != Invalid {
		t.Errorf("state %s, want invalid — the relabel hid a failed signature", st.State)
	}
	if len(st.Signers) != 2 || st.Signers[0].Fingerprint != a.fp || !st.Signers[0].Valid || st.Signers[1].Valid {
		t.Errorf("signers %+v, want Alice valid and Bob listed as failed", st.Signers)
	}
	if len(st.Timestamps) != 0 {
		t.Errorf("timestamps %v, want none", st.Timestamps)
	}
}

// TestATSTInfoIsReadByItsShape — the paired positive and the edges of `isTSTInfo`.
func TestATSTInfoIsReadByItsShape(t *testing.T) {
	digest := sha1.Sum([]byte("x"))
	if isTSTInfo(digest[:]) || isTSTInfo(nil) || isTSTInfo([]byte{0x30, 0x00}) {
		t.Error("a digest, nothing, or an empty sequence read as a TSTInfo")
	}
}

// tstInfoOver is a TSTInfo whose imprint is the SHA-256 of data — the token a time-stamping authority returns.
func tstInfoOver(t *testing.T, data []byte) []byte {
	t.Helper()
	sum := sha256.Sum256(data)
	ti := tstInfo{Version: 1, Policy: asn1.ObjectIdentifier{1, 2, 3, 4}, SerialNumber: big.NewInt(7), GenTime: time.Now().UTC().Truncate(time.Second)}
	ti.MessageImprint.HashAlgorithm = pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}}
	ti.MessageImprint.HashedMessage = sum[:]
	der, err := asn1.Marshal(ti)
	if err != nil {
		t.Fatal(err)
	}
	if !isTSTInfo(der) {
		t.Fatal("setup: the TSTInfo built here does not read as one")
	}
	return der
}

// stamping signs as a time-stamping authority does: the blob encapsulates a TSTInfo over the signed bytes.
func stamping(t *testing.T, id identity) func([]byte) []byte {
	enc := encapsulating(t, id)
	return func(content []byte) []byte { return enc(tstInfoOver(t, content)) }
}
