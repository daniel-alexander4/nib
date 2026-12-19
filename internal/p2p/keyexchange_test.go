package p2p

import (
	"context"
	"crypto/tls"
	"testing"
	"time"
)

// TestBothTransportsNegotiateTheHybridKeyExchange holds the peer link to post-quantum key
// exchange (/pending 986). SessionTLS sets no CurvePreferences, so Go's default decides,
// and under go.mod's `go 1.26` line that is X25519MLKEM768: a hybrid that holds while
// either X25519 or ML-KEM does. Nothing else would notice a config, a dependency or a
// GODEBUG that dropped it to X25519 alone — the session still works. Both transports and
// both ends, because quic-go hands the config to crypto/tls's QUIC API and a fix to one
// is not a fix to the other.
func TestBothTransportsNegotiateTheHybridKeyExchange(t *testing.T) {
	aCert, aKey := newIdentity(t)
	bCert, bKey := newIdentity(t)
	aFP, bFP := fingerprint(t, aCert), fingerprint(t, bCert)

	t.Run("tcp", func(t *testing.T) {
		ln, err := Listen("127.0.0.1:0", bCert, bKey, aFP)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		res := make(chan acceptResult, 1)
		go func() {
			c, err := ln.Accept()
			res <- acceptResult{c, err}
		}()
		conn, err := Dial(context.Background(), ln.Addr().String(), aCert, aKey, bFP, 10*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		r := <-res
		if r.err != nil {
			t.Fatalf("accept: %v", r.err)
		}
		defer r.conn.Close()
		assertHybrid(t, "dialer", conn.Group)
		assertHybrid(t, "listener", r.conn.Group)
	})

	t.Run("quic", func(t *testing.T) {
		conn, res := quicPair(t, aFP, bFP, bCert, bKey, aCert, aKey)
		if conn == nil {
			t.Fatal("the dial failed against a correctly pinned peer")
		}
		if err := writeFrame(conn.Stream, []byte("hello")); err != nil {
			t.Fatal(err)
		}
		r := <-res
		if r.err != nil {
			t.Fatalf("accept: %v", r.err)
		}
		defer r.conn.Close()
		defer conn.Close()
		assertHybrid(t, "dialer", conn.Group)
		assertHybrid(t, "listener", r.conn.Group)
	})
}

func assertHybrid(t *testing.T, end string, got tls.CurveID) {
	t.Helper()
	if got != tls.X25519MLKEM768 {
		t.Errorf("the %s negotiated %v, want X25519MLKEM768 (a classical-only group leaves the session open to harvest-now, decrypt-later)", end, got)
	}
}
