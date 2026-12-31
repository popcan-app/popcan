package pushtest

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheServiceRefusesWhatNobodySigned(t *testing.T) {
	t.Parallel()
	s := New(t)
	b := s.Subscribe("key")
	for what, auth := range map[string]string{"nothing": "", "another key": "vapid t=x.y.z, k=other", "no signature": "vapid t=x.y.z, k=key"} {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, b.Endpoint, strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Encoding", "aes128gcm")
		r.Header.Set("Authorization", auth)
		res, err := s.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d", what, res.StatusCode)
		}
	}
	if _, err := b.Open([]byte("short")); err == nil {
		t.Error("nothing was opened")
	}
	if len(s.Got(b)) != 0 || len(s.Refusals()) != 3 {
		t.Error("taken anyway")
	}
}
