package app

import (
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/work"
)

func TestWhoIsDriving(t *testing.T) {
	t.Parallel()
	agent, client := vault.StashActor{Kind: "agent", Name: "Helper"}, vault.StashActor{Kind: "mcp", Name: "tok"}
	lease := func(display int, paused bool) slots.Snapshot {
		return slots.Snapshot{Leases: []slots.Lease{{Display: display, Paused: paused, Holder: slots.Holder{Kind: slots.KindAgent, ID: "w", Name: "Helper"}}}}
	}
	pinned := lease(0, false)
	pinned.OwnerPinned = true
	for name, c := range map[string]struct {
		s      slots.Snapshot
		lately []drive
		on     []int
		want   []vault.StashActor
	}{
		"nobody":                       {slots.Snapshot{}, nil, []int{0}, nil},
		"holds the display":            {lease(3, false), nil, []int{3}, []vault.StashActor{agent}},
		"holds another display":        {lease(3, false), nil, []int{0}, nil},
		"the app is nowhere":           {lease(3, false), nil, nil, []vault.StashActor{agent}},
		"on two displays":              {lease(3, false), nil, []int{0, 3}, []vault.StashActor{agent}},
		"paused by the owner":          {lease(3, true), []drive{{agent, 3}}, []int{3}, nil},
		"the owner took over":          {pinned, []drive{{agent, 0}}, []int{0}, nil},
		"let go a moment ago":          {slots.Snapshot{}, []drive{{agent, 0}}, []int{0}, []vault.StashActor{agent}},
		"a token on an unknown screen": {pinned, []drive{{client, anyDisplay}}, []int{0}, []vault.StashActor{client}},
		"both":                         {lease(0, false), []drive{{agent, 0}, {client, 0}}, []int{0}, []vault.StashActor{agent, client}},
	} {
		if got := driving(c.s, c.lately, c.on); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestDrivesAreForgotten(t *testing.T) {
	t.Parallel()
	var d drives
	now := time.Unix(1_700_000_000, 0)
	d.note(vault.StashActor{Kind: "agent"}, 0, now)
	if len(d.lately(now.Add(driveLinger))) != 1 || len(d.lately(now.Add(driveLinger+time.Second))) != 0 {
		t.Fatal("a call counts for the wrong time")
	}
	d.note(vault.StashActor{Kind: "mcp"}, 0, now.Add(time.Minute))
	if len(d.last) != 1 {
		t.Fatal("old calls are kept")
	}
}

func TestFilledValuesAreHidden(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_700_000_000, 0)
	m := signin.NewMask(func() time.Time { return now })
	hideFilled(m, now, vault.AutofillSecret{Username: "ada", Password: "correct horse", OTP: "493817"})
	if got := m.Text("ada typed correct horse and 493817"); got != "ada typed [secret] and [secret]" {
		t.Fatal("a filled value stays readable")
	}
}

func TestOnlyOthersThanTheOwnerDrive(t *testing.T) {
	t.Parallel()
	var d drives
	owner := api.WithPrincipal(t.Context(), auth.Principal{Kind: "owner"})
	d.noteToken(owner, 0)
	d.noteWork(owner, 0)
	if got := d.lately(time.Now()); len(got) != 0 {
		t.Fatalf("the owner counts as %+v", got)
	}
	d.noteToken(api.WithPrincipal(t.Context(), auth.Principal{Kind: "token", TokenID: "tok"}), 2)
	d.noteWork(work.With(t.Context(), &work.Work{ID: "w", Kind: work.KindRun, Label: "shop"}), 3)
	got := d.lately(time.Now())
	for _, want := range []drive{{vault.StashActor{Kind: "mcp", Name: "tok"}, 2}, {vault.StashActor{Kind: "skill", Name: "shop"}, 3}} {
		if !slices.Contains(got, want) {
			t.Errorf("%+v is missing in %+v", want, got)
		}
	}
}

func TestALeaseIsNoted(t *testing.T) {
	t.Parallel()
	works := work.New(work.Options{Slots: slots.NewManager(nil, time.Now), Named: slots.NewNamed(time.Now), Now: time.Now})
	w, err := works.Begin(work.KindChat, "agent:a", "Helper", 0)
	if err != nil {
		t.Fatal(err)
	}
	var d drives
	ctx := work.With(t.Context(), w)
	if err := (agentDevices{works: works, drove: d.noteWork}).lease(ctx, 0, "tap", nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := d.lately(time.Now()); !slices.Equal(got, []drive{{vault.StashActor{Kind: "agent", Name: "Helper"}, 0}}) {
		t.Fatalf("noted %+v", got)
	}
}

func TestAHeldPhoneIsDriven(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	w, err := e.a.Works.Begin(work.KindMCP, "token:x", "Desk client", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.a.driving(t.Context(), ruledApp, 0); len(got) != 0 {
		t.Fatalf("nobody uses the phone yet: %+v", got)
	}
	dev, _ := e.a.Agents.Devices.(agentDevices)
	if err := dev.lease(work.With(t.Context(), w), 0, "tap", []string{ruledApp}, nil); err != nil {
		t.Fatal(err)
	}
	want := []vault.StashActor{{Kind: "mcp", Name: "Desk client"}}
	if got := e.a.driving(t.Context(), ruledApp, 0); !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	e.a.Works.End(w)
	if got := e.a.driving(t.Context(), ruledApp, 0); !slices.Equal(got, want) {
		t.Fatalf("a tap right before letting go counts as the owner's: %+v", got)
	}
}

func TestAnAppInsideTheTaskOfAnotherIsFound(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.dev.Update(func(s *deviceapitest.State) {
		s.Tasks = []deviceapi.Task{
			{TaskID: 1, Display: 0, Package: "com.example.bank", Top: "com.example.bank/.Home"},
			{TaskID: 2, Display: 3, Package: "com.example.opener", Top: "com.example.bank/.Login"},
		}
	})
	helper := vault.StashActor{Kind: "agent", Name: "Helper"}
	e.a.drives.note(helper, 3, time.Now())
	if got := e.a.driving(t.Context(), "com.example.bank", 0); !slices.Equal(got, []vault.StashActor{helper}) {
		t.Fatalf("the agent on the display of the sign-in is missing: %+v", got)
	}
	if got := e.a.driving(t.Context(), shopApp, 0); !slices.Equal(got, []vault.StashActor{helper}) {
		t.Fatalf("an app on no known display: %+v", got)
	}
	e.dev.Update(func(s *deviceapitest.State) { s.Tasks = s.Tasks[:1] })
	if got := e.a.driving(t.Context(), "com.example.bank", 0); len(got) != 0 {
		t.Fatalf("the owner's own display: %+v", got)
	}
}

func TestAChatOfAClientDrivesAsTheClient(t *testing.T) {
	t.Parallel()
	var d drives
	ctx := work.With(t.Context(), &work.Work{ID: "w", Kind: work.KindChat, Label: "Helper"})
	d.noteWork(chatref.With(ctx, chatref.Ref{Chat: "c", Client: "tok"}), 0)
	if got := d.lately(time.Now()); !slices.Equal(got, []drive{{vault.StashActor{Kind: "mcp", Name: "Helper"}, 0}}) {
		t.Fatalf("noted %+v", got)
	}
}

func TestATokenThatOnlyReadsDoesNotDrive(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	for _, c := range []struct {
		scope string
		want  int
	}{{"devices.read", 0}, {"devices.write", 1}} {
		ctx := api.WithPrincipal(t.Context(), auth.Principal{Kind: "token", TokenID: c.scope, Scopes: []string{c.scope}})
		if err := e.a.Fleet.Do(ctx, func(cl *deviceapi.Client) error {
			_, err := e.a.phoneAs(ctx, cl)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if got := e.a.drives.lately(time.Now()); len(got) != c.want {
			t.Errorf("%s: %+v", c.scope, got)
		}
	}
}

func TestTheOwnerHearsWhatToDoAboutALoginThatWasNotFilledIn(t *testing.T) {
	t.Parallel()
	title, missing := unfilledWords("Trial Shop", deviceapi.AutofillNoValue)
	if title != "Trial Shop was not filled in" {
		t.Error(title)
	}
	if _, failed := unfilledWords("", deviceapi.AutofillFailed); failed == missing {
		t.Error("both reasons say the same")
	}
}
