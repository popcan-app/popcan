package host_test

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/host"
)

const page = "https://example.com/oauth?state=abc"

func signedOut(t *testing.T, edit func(*host.Options)) bench {
	t.Helper()
	b := setup(t, fake.New(), edit)
	b.rt.Set(func(r *fake.Runtime) {
		r.SignedIn, r.SignInPage, r.Code = false, "Open this page:\n  "+page, "good#code"
	})
	if err := b.h.Enable(fake.ID); err != nil {
		t.Fatal(err)
	}
	b.until(t, host.StateSignIn)
	return b
}

func (b bench) idle(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); b.rt.Running() != 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the sign-in still runs")
		}
	}
}

func TestSignIn(t *testing.T) {
	var log safeBuffer
	b := signedOut(t, func(o *host.Options) {
		o.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	ctx := t.Context()
	if err := b.h.FinishSignIn(ctx, fake.ID, "good#code"); !errors.Is(err, host.ErrNoSignIn) {
		t.Fatal("a code before the page:", err)
	}
	if p, err := b.h.StartSignIn(ctx, fake.ID); err != nil || p.URL != page || !p.Expires.After(time.Now()) {
		t.Fatal(p, err)
	}
	for _, bad := range []string{"", "two words", "a\nb", strings.Repeat("x", host.MaxSignInCode+1)} {
		if err := b.h.FinishSignIn(ctx, fake.ID, bad); !errors.Is(err, host.ErrCode) {
			t.Errorf("%.10q: %v", bad, err)
		}
	}
	if err := b.h.FinishSignIn(ctx, fake.ID, "wrong"); !errors.Is(err, host.ErrCode) {
		t.Fatal(err)
	}
	if err := b.h.FinishSignIn(ctx, fake.ID, "good#code"); !errors.Is(err, host.ErrNoSignIn) {
		t.Fatal("a code works once:", err)
	}
	if _, err := b.h.StartSignIn(ctx, fake.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := b.h.StartSignIn(ctx, fake.ID); err != nil {
		t.Fatal("a second start replaces the first:", err)
	}
	if b.rt.Running() != 1 {
		t.Error("the first sign-in still runs")
	}
	if err := b.h.FinishSignIn(ctx, fake.ID, " good#code \n"); err != nil {
		t.Fatal(err)
	}
	if st := b.h.Status(ctx, fake.ID); st.State != host.StateReady {
		t.Fatal(st)
	}
	if _, err := b.h.StartSignIn(ctx, fake.ID); !errors.Is(err, host.ErrNoSignIn) {
		t.Fatal("signed in already:", err)
	}
	b.rt.Set(func(r *fake.Runtime) {
		c := r.Runs[len(r.Runs)-1]
		if c.Role != agentcli.RoleSignIn || c.Home == "" || c.ProgramWritable || c.Input == nil {
			t.Errorf("%+v", c)
		}
	})
	if s := log.String(); strings.Contains(s, "code") || strings.Contains(s, "oauth") {
		t.Error("the sign-in is in the log:", s)
	}
}

func TestSignInEnds(t *testing.T) {
	ctx := t.Context()
	t.Run("cancelled", func(t *testing.T) {
		b := signedOut(t, nil)
		if _, err := b.h.StartSignIn(ctx, fake.ID); err != nil {
			t.Fatal(err)
		}
		if err := b.h.CancelSignIn(fake.ID); err != nil {
			t.Fatal(err)
		}
		b.idle(t)
		if err := b.h.CancelSignIn(fake.ID); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("removed", func(t *testing.T) {
		b := signedOut(t, nil)
		if _, err := b.h.StartSignIn(ctx, fake.ID); err != nil {
			t.Fatal(err)
		}
		if err := b.h.Disable(ctx, fake.ID, true); err != nil {
			t.Fatal(err)
		}
		b.idle(t)
		if st := b.h.Status(ctx, fake.ID); st.State != host.StateOff {
			t.Fatal(st)
		}
	})
	t.Run("no page", func(t *testing.T) {
		b := signedOut(t, nil)
		b.rt.Set(func(r *fake.Runtime) { r.SignInPage = "" })
		if _, err := b.h.StartSignIn(ctx, fake.ID); !errors.Is(err, host.ErrFailed) {
			t.Fatal(err)
		}
	})
	if err := setup(t, fake.New(), nil).h.CancelSignIn("nobody"); !errors.Is(err, host.ErrUnknown) {
		t.Fatal(err)
	}
}

func device(t *testing.T) (bench, chan bool) {
	t.Helper()
	a, approve := fake.New(), make(chan bool)
	a.Device = true
	b := setup(t, a, nil)
	b.rt.Set(func(r *fake.Runtime) {
		r.SignedIn, r.SignInPage, r.Approve = false, "Open "+page+"\nand enter ABCD-1234", approve
	})
	if err := b.h.Enable(fake.ID); err != nil {
		t.Fatal(err)
	}
	b.until(t, host.StateSignIn)
	return b, approve
}

func TestSignInWithACodeForThePage(t *testing.T) {
	ctx := t.Context()
	b, approve := device(t)
	p, err := b.h.StartSignIn(ctx, fake.ID)
	if err != nil || p.URL != page || p.Code != "ABCD-1234" {
		t.Fatal(p, err)
	}
	if st := b.h.Status(ctx, fake.ID); st.SignInFailed || st.State != host.StateSignIn {
		t.Fatal(st)
	}
	if err := b.h.FinishSignIn(ctx, fake.ID, "ABCD-1234"); !errors.Is(err, host.ErrNoSignIn) {
		t.Fatal("it took a code it did not ask for:", err)
	}
	approve <- false
	b.idle(t)
	if st := b.h.Status(ctx, fake.ID); !st.SignInFailed || st.State != host.StateSignIn {
		t.Fatal(st)
	}
	if _, err := b.h.StartSignIn(ctx, fake.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.h.CancelSignIn(fake.ID); err != nil {
		t.Fatal(err)
	}
	if st := b.h.Status(ctx, fake.ID); st.SignInFailed {
		t.Fatal("the owner gave up, nothing failed")
	}
	if _, err := b.h.StartSignIn(ctx, fake.ID); err != nil {
		t.Fatal(err)
	}
	approve <- true
	if st := b.until(t, host.StateReady); st.SignInFailed {
		t.Fatal(st)
	}
}

func TestADeadSignInIsDropped(t *testing.T) {
	b, approve := device(t)
	if _, err := b.h.StartSignIn(t.Context(), fake.ID); err != nil {
		t.Fatal(err)
	}
	approve <- true
	b.until(t, host.StateReady)
	b.rt.Set(func(r *fake.Runtime) { r.Script = func(c *fake.CLI) { c.End("signed-out", 0) } })
	if err := b.h.Run(t.Context(), fake.ID, host.Turn{Prompt: "hi"}, tools{}, collect(new([]agentcli.Event))); !errors.Is(err, host.ErrSignedOut) {
		t.Fatal(err)
	}
	b.rt.Set(func(r *fake.Runtime) {
		if r.SignedIn {
			t.Error("the sign-in the vendor refused is kept, so the agent would look ready again")
		}
	})
	if _, err := b.h.StartSignIn(t.Context(), fake.ID); err != nil {
		t.Fatal(err)
	}
}
