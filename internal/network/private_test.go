package network

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/traffic"
)

func read(f traffic.Flow) bool {
	return f.Decrypted || f.Method != "" || f.URL != "" || f.Status != 0 || f.ReqHead != nil || f.RespHead != nil || f.ReqBody != nil || f.RespBody != nil
}

func full(f *traffic.Flow) {
	f.RespHead, f.ReqBody, f.RespBody, f.ReqSize = map[string]string{"X": "1"}, []byte("question"), []byte("answer"), 8
}

func inProfile(f *traffic.Flow) { f.UID = 1010123 }

func TestNeverForgetsWhatWasRead(t *testing.T) {
	const app = "lt.iki.app"
	never := func(target string) func(*Service) error {
		return func(s *Service) error {
			return s.SetPolicy(context.Background(), traffic.AppPolicy{Package: target, Mode: traffic.Never})
		}
	}
	for _, c := range []struct {
		name                string
		change              func(*Service) error
		app, profile, other bool
	}{
		{"the app", never(app), false, false, true},
		{"the app in one profile", never(app + "@10"), true, false, true},
		{"everything without a choice", func(s *Service) error { s.SetDefault(false); return nil }, true, true, true},
		{"back to a default that is off", func(s *Service) error {
			s.SetDefault(false)
			return s.SetPolicy(context.Background(), traffic.AppPolicy{Package: app, Mode: traffic.Inherit})
		}, false, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newReplayRig(t)
			flows := []struct {
				id   uint64
				keep bool
				work string
			}{
				{r.add(iki(full)), c.app, "w1"},
				{r.add(iki(full, inProfile)), c.profile, "w1"},
				{r.add(iki(full, func(f *traffic.Flow) { f.Package, f.Work = "com.example.other", "w2" })), c.other, "w2"},
			}
			if err := c.change(r.s); err != nil {
				t.Fatal(err)
			}
			for i, x := range flows {
				f, ok := r.s.Ring.Get(x.id)
				if !ok || read(f) != x.keep || f.Host != "iki.lt" || f.ReqSize != 8 || f.Work != x.work {
					t.Errorf("flow %d: %+v", i, f)
				}
				if r.s.Replays.Kept(x.work, x.id) != x.keep {
					t.Errorf("flow %d: its request is kept: %v", i, !x.keep)
				}
			}
			late, _ := r.s.Ring.Get(r.add(iki(full)))
			if read(late) != c.app || r.s.Replays.Kept("w1", late.ID) != c.app {
				t.Errorf("a flow that ends afterwards: %+v", late)
			}
		})
	}
}

func TestNeverDuringAReplayKeepsNothing(t *testing.T) {
	r := newReplayRig(t)
	id := r.add(iki())
	r.s.SetReplaySender(func(ctx context.Context, _ traffic.ReplayRequest) (traffic.Flow, error) {
		err := r.s.SetPolicy(ctx, traffic.AppPolicy{Package: "lt.iki.app", Mode: traffic.Never})
		return traffic.Flow{Status: 200, RespBody: []byte("answer")}, err
	})
	if f, err := r.s.Replay(t.Context(), "w1", id, traffic.ReplayChange{}); !errors.Is(err, traffic.ErrReplayPrivate) || f.RespBody != nil {
		t.Fatalf("%+v %v", f, err)
	}
	for _, f := range r.s.Ring.OfWork("w1", 0, 10) {
		if read(f) {
			t.Fatalf("%+v", f)
		}
	}
}
