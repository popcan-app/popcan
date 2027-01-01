package apppoststest_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/appposts/apppoststest"
)

func TestTheTakerInMemory(t *testing.T) {
	t.Parallel()
	apppoststest.Run(t, "shelf", func(*testing.T) appposts.Taker { return &apppoststest.Taker{Apps: []string{"shelf"}} })

	taker, p := &apppoststest.Taker{}, appposts.Post{App: "shelf", Kind: appposts.Mail, To: []string{"ben@example.com"}}
	if err := taker.Take(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	p.To[0] = "anna@example.com"
	if got := taker.Posts(); len(got) != 1 || got[0].To[0] != "ben@example.com" {
		t.Errorf("%+v", got)
	}
	taker.Fail(appposts.ErrFull)
	if err := taker.Take(t.Context(), p); !errors.Is(err, appposts.ErrFull) || len(taker.Posts()) != 1 {
		t.Error(err)
	}
}
