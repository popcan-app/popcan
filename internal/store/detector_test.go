//go:build racy

package store

import "testing"

// Both tests race on purpose. scripts/race-proof.sh runs them with the flags of make test and wants each to fail.

func TestDetectorSeesOurCode(t *testing.T) {
	n, done := 0, make(chan struct{})
	go func() { n++; close(done) }()
	n++
	<-done
	t.Log(n)
}

func TestDetectorSeesWhatTheDriverReads(t *testing.T) {
	st, err := Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	for range 20 {
		b, done := make([]byte, 64), make(chan struct{})
		go func() { b[0] = 'P'; close(done) }()
		var n int
		if err := st.DB.QueryRowContext(t.Context(), "select length(?)", b).Scan(&n); err != nil || n != len(b) {
			t.Fatal(n, err)
		}
		<-done
	}
}
