package setup

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/fleet"
)

type phone struct {
	d     fleet.Device
	err   error
	fault string
}

func (p *phone) Glance(context.Context) (fleet.Device, error) { return p.d, p.err }

func (p *phone) Fault(context.Context) (fleet.PhoneFault, error) {
	return fleet.PhoneFault{Code: p.fault}, nil
}

type env struct {
	*apitest.Env
	s         *Service
	words     *agreements.Service
	phone     *phone
	connected string
}

func start(t *testing.T) *env {
	t.Helper()
	e := &env{Env: apitest.New(t), phone: &phone{d: fleet.Device{Desired: "stopped"}}}
	e.words = agreements.New(agreements.Options{Store: e.Store})
	e.s = New(Options{Q: e.Store.Q, Now: time.Now, Fleet: e.phone, Agreements: e.words, Connected: func(_ context.Context, a string) (bool, error) { return a == e.connected, nil }})
	return e
}

func (e *env) open(t *testing.T) (out []Step) {
	t.Helper()
	p, err := e.s.Progress(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Steps {
		if !s.Done {
			out = append(out, s.Step)
		}
	}
	if p.Finished != (len(out) == 0) {
		t.Fatalf("finished %v with %v open", p.Finished, out)
	}
	return out
}

func TestAStepIsOpenUntilItIsAnsweredAndAgreed(t *testing.T) {
	t.Parallel()
	e := start(t)
	ctx := t.Context()
	if got := e.open(t); !slices.Equal(got, Steps) {
		t.Fatal(got)
	}
	for step, answer := range map[Step]string{Access: "", Languages: "", Services: "", Backups: "", Agent: "openai", Allow: "", Stash: ""} {
		if err := e.s.Leave(ctx, step, answer); err != nil {
			t.Fatal(step, err)
		}
	}
	if got := e.open(t); !slices.Equal(got, []Step{Services, Agent, Stash}) {
		t.Fatal("without the owner's word:", got)
	}
	if err := e.s.Leave(ctx, Agent, NoAgent); err != nil {
		t.Fatal(err)
	}
	if got := e.open(t); !slices.Equal(got, []Step{Services, Stash}) {
		t.Fatal("no agent needs no rules:", got)
	}
	choices := []agreements.Choice{{Service: agreements.MicroG}, {Service: agreements.Store, On: true, Version: 1}}
	if err := e.words.Decide(ctx, "owner", choices, agreements.Consent{ID: agreements.Stash, Version: 1}); err != nil {
		t.Fatal(err)
	}
	if got := e.open(t); len(got) != 0 {
		t.Fatal(got)
	}
	e.s.o.Agreements = agreements.New(agreements.Options{Store: e.Store, Consents: []agreements.ConsentText{{ID: agreements.Stash, Version: 2, Text: "stashV2"}}})
	if got := e.open(t); !slices.Equal(got, []Step{Stash}) {
		t.Fatal("after a changed text:", got)
	}
	for _, bad := range [][2]string{{"power", ""}, {"agent", ""}, {"agent", "other"}, {"stash", "openai"}} {
		if err := e.s.Leave(ctx, Step(bad[0]), bad[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

func TestTheProgressSaysWhatIsMissing(t *testing.T) {
	t.Parallel()
	e := start(t)
	ctx := t.Context()
	if err := e.s.Leave(ctx, Agent, "gemini"); err != nil {
		t.Fatal(err)
	}
	look := func() Progress {
		p, err := e.s.Progress(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := look(); p.AgentReady || !p.Phone.Off || p.Phone.Code != "" {
		t.Fatalf("%+v", p)
	}
	e.connected, e.phone.fault = "gemini", "download"
	e.phone.d = fleet.Device{Desired: "running", Download: &fleet.PhoneDownload{State: fleet.DownloadFailed}}
	if p := look(); !p.AgentReady || p.Phone.Off || p.Phone.Code != "download" || p.Phone.Download == nil {
		t.Fatalf("%+v", p)
	}
	e.phone.d = fleet.Device{Download: &fleet.PhoneDownload{State: fleet.Downloading, Update: true}}
	if p := look(); p.Phone.Download != nil {
		t.Fatalf("an update is taken for the first download: %+v", p)
	}
	e.phone.d = fleet.Device{Desired: "running", Ready: true}
	if p := look(); !p.Phone.Ready || p.Phone.Code != "" {
		t.Fatalf("%+v", p)
	}
	e.phone.err = errors.New("no engine")
	if p := look(); p.Phone.Code != "engine" || p.Phone.Ready {
		t.Fatalf("%+v", p)
	}
}

func TestOnlyTheOwnerSeesAndAnswersTheSetup(t *testing.T) {
	t.Parallel()
	e := start(t)
	Register(e.API, e.s)
	e.Start()
	if c, _ := e.Do(http.MethodGet, "/api/v1/setup", ""); c != http.StatusUnauthorized {
		t.Fatal(c)
	}
	e.Owner()
	if c, b := e.Do(http.MethodPut, "/api/v1/setup/steps/agent", `{"answer":"anthropic"}`); c != http.StatusOK || !strings.Contains(b, `"answer":"anthropic"`) {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodPut, "/api/v1/setup/steps/agent", `{}`); c != http.StatusUnprocessableEntity {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/setup", ""); c != http.StatusOK || !strings.Contains(b, `"finished":false`) {
		t.Fatal(c, b)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "Client", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	for method, path := range map[string]string{http.MethodGet: "/api/v1/setup", http.MethodPut: "/api/v1/setup/steps/access"} {
		if c, _ := e.Do(method, path, `{}`); c != http.StatusForbidden {
			t.Error("a token:", path, c)
		}
	}
}
