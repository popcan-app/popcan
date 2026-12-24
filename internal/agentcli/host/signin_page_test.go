package host

import "testing"

func TestAPageCountsWhenItsCommandHasEnded(t *testing.T) {
	for range 100 {
		s := &signIn{page: make(chan SignInPage, 1), done: make(chan struct{})}
		s.page <- SignInPage{URL: "https://vendor.example"}
		close(s.done)
		if p, err := s.first(t.Context()); err != nil || p.URL == "" {
			t.Fatal(p, err)
		}
	}
}
