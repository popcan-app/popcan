package link

import (
	"bytes"
	"log/slog"
	"reflect"
	"testing"

	"github.com/popcan-app/contracts/contractstest"
)

func TestABundleWithOtherPricesAloneIsNoNews(t *testing.T) {
	r := setup(t, true)
	ctx := t.Context()
	var log bytes.Buffer
	r.svc.opt.Log = slog.New(slog.NewTextHandler(&log, nil))
	b := sampleBundle(5)
	b.Models = contractstest.Models(1)
	take := func() {
		t.Helper()
		r.fetch.bundle = seal(t, b)
		if err := r.svc.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
	}
	take()
	before := r.svc.News(ctx, "en", FilterAll)
	for _, n := range before.Items {
		if err := r.svc.MarkRead(ctx, n.ID); err != nil {
			t.Fatal(err)
		}
	}
	before = r.svc.News(ctx, "en", FilterAll)
	b.Version, b.Models = 6, contractstest.Models(2)
	take()
	after := r.svc.News(ctx, "en", FilterAll)
	if after.Unread != 0 || !reflect.DeepEqual(before, after) || log.Len() != 0 {
		t.Fatalf("%+v\n%+v\n%s", before, after, log.String())
	}
	if m, _, ok := r.svc.Models(ctx); !ok || m.Version != 2 || r.svc.Status(ctx).BundleVersion != 6 {
		t.Fatalf("%+v", m)
	}
}
