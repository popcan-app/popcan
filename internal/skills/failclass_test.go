package skills_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

type startingPhone struct {
	*fake.Devices
	down atomic.Bool
}

func (d *startingPhone) Tap(ctx context.Context, display, x, y int) error {
	if d.down.Load() {
		return fmt.Errorf("%w: the phone is starting", agenttools.ErrUnavailable)
	}
	return d.Devices.Tap(ctx, display, x, y)
}

func TestAFailureCarriesTheClassOfItsCalls(t *testing.T) {
	t.Parallel()
	st := newStore(t)
	t.Cleanup(func() { _ = st.Close() })
	dev := &startingPhone{Devices: fake.New()}
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{Devices: dev}, clock)
	src := `import { fn, devices } from "popcan"
export const meta = { name: "Tapper" }
export const tap = fn({ why: "Tap", needs: ["devices", "devices.control"], mutates: true }, () => {
  step("tap", () => { try { devices.tap(0, 1, 1) } catch (e) {} ; checkpoint("after", { ui: { text: "Nowhere" }, timeoutMs: 50 }) })
  return true
})
`
	if _, err := svc.Save(t.Context(), "tapper", scripthost.Files{"index.ts": src}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		down  bool
		class string
	}{{true, skills.ClassTransient}, {false, skills.ClassBreak}} {
		dev.down.Store(c.down)
		var got *skills.Failure
		_, err := svc.Call(t.Context(), owner, "tapper#tap", nil, skills.Hooks{RunID: "run_1", Failed: func(f skills.Failure) { got = &f }})
		if err == nil || got == nil {
			t.Fatalf("down %v: %v %+v", c.down, err, got)
		}
		if got.Class != c.class || got.Kind != scripthost.FailUI {
			t.Fatalf("down %v: %+v", c.down, got)
		}
		if got.Signature() != "tapper#tap\x00after\x00"+scripthost.FailUI {
			t.Fatalf("the signature changed: %q", got.Signature())
		}
	}
}
