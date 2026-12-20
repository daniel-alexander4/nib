package udpmux

import "testing"

// TestWithConnectionIDsAWriteLearnsNoPeer — /pending 992 (2). Under connection ids `route` never reads the peer table,
// so a write that still learned its destination grew the table for nothing — a Retry to every spoofed source
// included, for five minutes each. The same write without ids learns (TestAShortHeaderReachesQUICOnlyAfterWeHaveWrittenThere).
func TestWithConnectionIDsAWriteLearnsNoPeer(t *testing.T) {
	m, peer := newTestMux(t)
	m.UseConnectionIDs()
	if _, err := m.QUIC().WriteTo([]byte("x"), peer.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	if st := m.Stats(); st.Learned != 0 || st.Peers != 0 {
		t.Errorf("Learned %d Peers %d after a write with connection ids on, want 0 and 0", st.Learned, st.Peers)
	}
}
