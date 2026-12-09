package runs_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/work"
)

type skillLeases struct {
	w  *work.Service
	sk *skills.Service
}

func (l skillLeases) Hold(ctx context.Context, req runs.Request, label string) (context.Context, string, func(), error) {
	w, err := l.w.Begin(work.KindRun, "owner:", label, 0)
	if err != nil {
		return nil, "", nil, err
	}
	apps, res, err := l.sk.Lease(ctx, req.Ref)
	if err != nil {
		l.w.End(w)
		return nil, "", nil, err
	}
	need := work.DeviceNeed{Device: req.Device, Display: req.Display, Apps: apps}
	for _, r := range res {
		need.Resources = append(need.Resources, slots.Resource(r))
	}
	if err := l.w.Acquire(ctx, w, work.Need{Devices: []work.DeviceNeed{need}}, 10*time.Second); err != nil {
		l.w.End(w)
		return nil, "", nil, err
	}
	return work.With(ctx, w), w.ID, func() { l.w.End(w) }, nil
}

type gatedDevices struct {
	*fake.Devices
	gate    chan struct{}
	entered chan struct{}
}

func (g gatedDevices) Open(ctx context.Context, id string, display int, o agenttools.Open) error {
	if display == 0 && o.Package == "com.authenticator.example" {
		close(g.entered)
		select {
		case <-g.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return g.Devices.Open(ctx, id, display, o)
}

const viaAuthenticator = `import { fn, withApp } from "popcan"
export const meta = { name: "NAME", app: "APP", apps: ["com.authenticator.example"], needs: ["devices", "devices.control"] }
export const code = fn({ why: "Code", needs: ["devices", "devices.control"], mutates: true }, () => withApp("com.authenticator.example", () => 1))
`

func TestRunsThroughOneIntermediateAppQueue(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	d := fake.New()
	d.AddApp("pixel-1", "com.authenticator.example", "Authenticator")
	g := gatedDevices{Devices: d, gate: make(chan struct{}), entered: make(chan struct{})}
	sk := skills.New(skills.MemoryRepo(time.Now), st.Q, scripthost.New(nil, nil), skills.Deps{Devices: g}, time.Now)
	for slug, app := range map[string]string{"greenleaf": "com.greenleaf.example", "bank": "com.bank.example"} {
		src := strings.NewReplacer("NAME", slug, "APP", app).Replace(viaAuthenticator)
		if _, err := sk.Save(t.Context(), slug, scripthost.Files{"index.ts": src}, "Start", "Owner"); err != nil {
			t.Fatal(err)
		}
	}
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent("pixel-1", []int{0, 2})
	ws := work.New(work.Options{Slots: m})
	svc := runs.New(st.Q, sk, time.Now, runs.Config{Workers: 4, Leases: skillLeases{ws, sk}})
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	ctx := t.Context()
	owner := skills.Caller{Kind: "owner"}

	first, _ := svc.Submit(ctx, runs.Request{Ref: "greenleaf#code", Caller: owner, Device: "pixel-1", Display: 0})
	<-g.entered
	second, _ := svc.Submit(ctx, runs.Request{Ref: "bank#code", Caller: owner, Device: "pixel-1", Display: 2})
	time.Sleep(100 * time.Millisecond)
	if r, _ := svc.Get(ctx, second.ID); r.Status != runs.StatusQueued {
		t.Fatalf("the second run did not wait for the authenticator: %s", r.Status)
	}
	if slices.ContainsFunc(d.Log(), func(l string) bool { return strings.HasPrefix(l, "open pixel-1/2") }) {
		t.Fatal("the second run touched the device while queued")
	}
	close(g.gate)
	r1, _ := svc.Wait(ctx, first.ID, 5*time.Second)
	r2, _ := svc.Wait(ctx, second.ID, 5*time.Second)
	if r1.Status != runs.StatusDone || r2.Status != runs.StatusDone {
		t.Fatalf("%s %s %s %s", r1.Status, r1.Error, r2.Status, r2.Error)
	}
	want := []string{"open pixel-1/0 com.authenticator.example ", "open pixel-1/2 com.authenticator.example "}
	if got := d.Log(); !slices.Equal(got, want) {
		t.Fatalf("device calls\n got %q\nwant %q", got, want)
	}
	if len(ws.List()) != 0 {
		t.Fatalf("works left: %+v", ws.List())
	}
}
