package watch

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/release"
	"github.com/popcan-app/popcan/internal/release/signed"
)

type finder struct {
	main  string
	next  signed.Release
	err   error
	asked int
}

func (f *finder) Find(context.Context, string) (string, error) {
	f.asked++
	return signed.Server + "@" + f.main, f.err
}

func (f *finder) Next(context.Context) (signed.Release, error) {
	f.asked++
	return f.next, f.err
}

func service(f *finder, version, own string) *Service {
	return New(Options{Finder: f, Version: version, Now: func() time.Time { return time.Unix(9, 0) }, Log: slog.New(slog.DiscardHandler), Own: func(context.Context) (string, error) {
		if own == "" {
			return "", errors.New("built here")
		}
		return own, nil
	}})
}

func TestWhatIsNewer(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		f            finder
		version, own string
		kind         string
		next         ReleaseNext
		problem      string
	}{
		"the next release":    {finder{next: signed.Release{Version: "0.2.0", Digest: "b"}}, "0.1.0", "a", KindRelease, ReleaseNext{"0.2.0", "b"}, ""},
		"the newest runs":     {finder{next: signed.Release{Version: "0.2.0", Digest: "a"}}, "0.2.0", "a", KindRelease, ReleaseNext{}, ""},
		"a candidate":         {finder{next: signed.Release{Version: "0.2.0", Digest: "b"}}, "0.2.0-rc.1", "a", KindRelease, ReleaseNext{"0.2.0", "b"}, ""},
		"no release yet":      {finder{err: signed.ErrNone}, "0.1.0-rc.1", "a", KindRelease, ReleaseNext{}, ""},
		"a step back":         {finder{err: signed.ErrOlder}, "0.2.0", "a", KindRelease, ReleaseNext{}, ProblemSignature},
		"a newer main":        {finder{main: "b"}, "main-0123456789ab", "a", KindMain, ReleaseNext{Digest: "b"}, ""},
		"the same main":       {finder{main: "a"}, "main-0123456789ab", "a", KindMain, ReleaseNext{}, ""},
		"a false main":        {finder{main: "b", err: signed.ErrRefused}, "main-0123456789ab", "a", KindMain, ReleaseNext{}, ProblemSignature},
		"no registry":         {finder{err: errors.New("no route")}, "main-0123456789ab", "a", KindMain, ReleaseNext{}, ProblemAway},
		"built by the owner":  {finder{main: "b"}, "main-0123456789ab", "", KindOwn, ReleaseNext{}, ""},
		"built without a tag": {finder{main: "b"}, "dev", "a", KindOwn, ReleaseNext{}, ""},
	} {
		s := service(&c.f, c.version, c.own)
		got, err := s.Look(t.Context())
		if err != nil || got.Kind != c.kind || got.Problem != c.problem || got.Digest != c.own || got.Tested != release.Tested {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		if (got.Next == nil) != (c.next == ReleaseNext{}) || got.Next != nil && *got.Next != c.next {
			t.Errorf("%s: next is %+v", name, got.Next)
		}
		if wants := c.kind != KindOwn; wants != (got.CheckedAt == 9) || wants != (c.f.asked == 1) {
			t.Errorf("%s: looked %d times, at %d", name, c.f.asked, got.CheckedAt)
		}
		if again := s.Status(t.Context()); again.Problem != got.Problem || again.CheckedAt != got.CheckedAt {
			t.Errorf("%s: %+v", name, again)
		}
	}
}

func TestARegistryThatIsAwayTakesNothingBack(t *testing.T) {
	t.Parallel()
	f := &finder{main: "b"}
	s := service(f, "main-0123456789ab", "a")
	if _, err := s.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.err = errors.New("no route")
	if got, err := s.Look(t.Context()); err != nil || got.Next == nil || got.Problem != ProblemAway {
		t.Errorf("%+v %v", got, err)
	}
	f.err = signed.ErrRefused
	if got, err := s.Look(t.Context()); err != nil || got.Next != nil || got.Problem != ProblemSignature {
		t.Errorf("%+v %v", got, err)
	}
}

func TestItLooksOnceADay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := &finder{main: "a"}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); service(f, "main-0123456789ab", "a").Run(ctx) }()
		time.Sleep(3*24*time.Hour + time.Hour)
		cancel()
		<-done
		if f.asked != 4 {
			t.Errorf("%d times in three days", f.asked)
		}
	})
}
