package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// away is popcan.app that cannot be reached, for the ID the server really has.
type away struct{ a *App }

func (w *away) PopID(ctx context.Context) (string, bool) {
	st := w.a.Surfaces.Link.Status(ctx)
	return st.ID, st.Identity
}

func (*away) SendBatch(context.Context, string, []byte, time.Time) (ingest.Answer, error) {
	return ingest.Answer{}, errors.New("no way out")
}

func (*away) EraseStatistics(context.Context, string, time.Time) (ingest.Answer, error) {
	return ingest.Answer{}, errors.New("no way out")
}

func (w *away) Settle(ctx context.Context) error { return w.a.Surfaces.Link.Statistics().Settle(ctx) }

func TestAResetTakesStatisticsAndSpeechWithTheRest(t *testing.T) {
	t.Parallel()
	ctx, cfg, link := t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, &away{}
	a, err := Build(ctx, cfg, cfg.DatabasePath(), store.NopLogger(), func(a *App) { link.a, a.batches = a, link })
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.beginID(ctx)
	old, _ := link.PopID(ctx)
	if err := errors.Join(a.Stats.Turn(ctx), a.Stats.Erase(ctx), a.Stats.Switch(ctx, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Surfaces.Link.CreateID(ctx, true); err != nil {
		t.Fatal(err)
	}
	if f, err := a.Store.Q.LinkFormerList(ctx); err != nil || len(f) != 1 || f[0].PopID != old {
		t.Fatalf("the words that sign the deletion are gone: %+v %v", f, err)
	}
	if err := a.Store.Q.PutSpeechLanguage(ctx, db.PutSpeechLanguageParams{Code: "en", Understood: 1}); err != nil {
		t.Fatal(err)
	}
	if err := a.Surfaces.Admin.Reset(ctx, admin.ResetPhrase); err != nil {
		t.Fatal(err)
	}
	if st, err := a.Stats.Status(ctx); err != nil || !st.On || st.Erasing || a.Stats.Owes(ctx, old) {
		t.Fatalf("%+v %v", st, err)
	}
	if _, ok := link.PopID(ctx); ok {
		t.Fatal("the ID outlived the reset")
	}
	former, err := a.Store.Q.LinkFormerList(ctx)
	languages, err2 := a.Store.Q.SpeechLanguages(ctx)
	if errors.Join(err, err2) != nil || len(former) != 0 || len(languages) != 0 {
		t.Fatalf("%+v %+v %v %v", former, languages, err, err2)
	}
	if _, err := a.Store.Q.SpeechProgram(ctx); err != nil {
		t.Fatal(err)
	}
}
