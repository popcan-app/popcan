package link

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/sign"
)

func sealPayload(t *testing.T, kind bundle.Kind, payload []byte) []byte {
	t.Helper()
	c, err := contractstest.Cert(contractstest.BundleKey(), bundle.PurposeBundle)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := sign.Sign(contractstest.BundleKey(), sign.ContextBundle, append([]byte(string(kind)+"\n"), payload...))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := bundle.Envelope{Kind: kind, Payload: payload, Signature: sig, Cert: c}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func futureRig(t *testing.T) rig {
	t.Helper()
	r := setup(t, true)
	b, err := os.ReadFile("testdata/bundle.future.payload.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.ReadFile("testdata/state.future.payload.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var theirs struct{ ID string }
	if err := json.Unmarshal(st, &theirs); err != nil {
		t.Fatal(err)
	}
	r.fetch.bundle = sealPayload(t, bundle.KindBundle, b)
	r.fetch.state = sealPayload(t, bundle.KindState, bytes.ReplaceAll(st, []byte(theirs.ID), []byte(r.me.ID())))
	if err := r.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDocumentsOfALaterVersionAreRead(t *testing.T) {
	r := futureRig(t)
	ctx := t.Context()
	look := func(s *Service) {
		t.Helper()
		if v := s.Status(ctx); v.BundleVersion != 18 || v.LastError != "" {
			t.Fatalf("status %+v", v)
		}
		news := s.News(ctx, "en", FilterAll)
		if len(news.Items) != 1 || news.Items[0].Severity != bundle.SeverityInfo || news.Items[0].Tag != "" || news.Banner == nil || news.Banner.Severity != bundle.SeverityInfo {
			t.Fatalf("news %+v", news)
		}
		h := s.Hosting(ctx, "en", "")
		if len(h.Providers) != 1 || len(h.Providers[0].Plans) != 1 || h.Providers[0].Plans[0].DiskKind != "" || h.Providers[0].Plans[0].DiskGB == 0 {
			t.Fatalf("hosting %+v", h)
		}
		a := s.Achievements(ctx, "en")
		i := slices.IndexFunc(a.Items, func(it LinkAchievement) bool { return it.Slug == "screen.rotations.1k" })
		if i < 0 || a.Items[i].Colors.Tab != bundle.TabMetal || a.Items[i].Target != 1000 || a.Items[i].Current != 412 || a.Items[i].Unit != "rotations" {
			t.Fatalf("achievements %+v", a.Items)
		}
		help, waiting, _ := heldHelp(t, s)
		if help == nil || help.Mode != bundle.HelpOpen || len(help.Articles) == 0 || !waiting {
			t.Fatalf("help %+v, waiting %v", help, waiting)
		}
		if s.Support(ctx).Subscription != "" {
			t.Fatalf("support %+v", s.Support(ctx))
		}
	}
	look(r.svc)
	look(New(r.svc.opt))
}

func TestAnUnlockFromAnUnknownSourceNamesNone(t *testing.T) {
	r := setup(t, true)
	ctx := t.Context()
	r.fetch.bundle = seal(t, sampleBundle(3))
	st := contractstest.State(r.me.ID(), 5)
	st.Unlocks = []bundle.Unlock{{Slug: "devices.first", At: "2026-11-30", Source: bundle.SourceStats}}
	payload, err := bundle.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	r.fetch.state = sealPayload(t, bundle.KindState, bytes.Replace(payload, []byte(`"source":"stats"`), []byte(`"source":"partner"`), 1))
	if err := r.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	items := r.svc.Achievements(ctx, "en").Items
	i := slices.IndexFunc(items, func(it LinkAchievement) bool { return it.Slug == "devices.first" })
	if i < 0 || !items[i].Unlocked || items[i].Source != "" {
		t.Fatalf("achievements %+v", items)
	}
}

func TestAnUnknownNewsTagIsLeftOut(t *testing.T) {
	r := setup(t, true)
	b := sampleBundle(4)
	b.News[0].Tag = "security"
	r.fetch.bundle = sealUnchecked(t, b)
	if err := r.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, it := range r.svc.News(t.Context(), "en", FilterAll).Items {
		if it.ID == b.News[0].ID && it.Tag == "" {
			return
		}
	}
	t.Fatal("the item is gone or keeps its tag")
}

func heldHelp(t *testing.T, s *Service) (*bundle.Help, bool, int64) {
	t.Helper()
	b, st := s.current(t.Context())
	if b == nil || st == nil {
		t.Fatal("nothing is held")
	}
	return b.Help, st.Waiting, st.Revision
}

func TestHelpAndWaitingAreReadAndSurviveARestart(t *testing.T) {
	r := setup(t, true)
	desk, err := contractstest.NewDesk(contractstest.NewEdge(contractstest.Config{}))
	if err != nil {
		t.Fatal(err)
	}
	b := sampleBundle(3)
	b.Help = contractstest.Help(desk.Key())
	r.fetch.bundle = seal(t, b)
	st := contractstest.State(r.me.ID(), 5)
	st.Waiting = true
	r.fetch.state = seal(t, st)
	if err := r.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Service{r.svc, New(r.svc.opt)} {
		help, waiting, revision := heldHelp(t, s)
		if help == nil || help.Key == nil || !bytes.Equal(help.Key.Public, desk.Key().Public) || len(help.Articles) != 2 || !waiting || revision != 5 {
			t.Fatalf("help %+v, waiting %v, revision %d", help, waiting, revision)
		}
	}
}
