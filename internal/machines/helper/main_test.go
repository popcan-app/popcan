package helper

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

type heir struct {
	side wire.MainSide
	Successor
	did []string
}

func (h *heir) Ground(context.Context, wire.MainGrounds) error {
	h.did = append(h.did, "ground")
	return nil
}

func (h *heir) Fetch(_ context.Context, dial Dial, a wire.MainFetches, said func(devices.Fetched)) (wire.MainCopied, error) {
	h.did = append(h.did, "fetch")
	said(devices.Fetched{Bytes: 1, Total: 2})
	return wire.MainCopied{Files: 3}, nil
}

func (h *heir) Clear(context.Context) error {
	h.did = append(h.did, "clear")
	return nil
}

func (h *heir) Side() *wire.MainSide {
	if h.side.State == "" {
		return &wire.MainSide{State: "waits"}
	}
	return &h.side
}

func TestTheOrdersOfTheMainMachineReachTheSuccessor(t *testing.T) {
	t.Parallel()
	const job = "sjob_aaaaaaaaaaaaaaaa"
	p := bonded(t)
	ground := wire.MainGrounds{Job: job, Digest: "sha256:" + strings.Repeat("0a", 32)}
	h := p.start(t)
	if r := ended(t, h, order(t, wire.MainGround, ground)); r.Answer.Refusal == nil || r.Answer.Refusal.Code != "unsupported" {
		t.Fatalf("without one: %+v", r)
	}
	h.Close()
	x := &heir{}
	p.o.Main = x
	h = p.start(t)
	if r := done(t, h, order(t, wire.MainGround, ground)); r.Answer.Refusal != nil {
		t.Fatalf("%+v", r)
	}
	r := done(t, h, order(t, wire.MainFetch, wire.MainFetches{Job: job}))
	if got, err := wire.Hear[wire.MainCopied](r.Answer); err != nil || got.Files != 3 {
		t.Fatal(got, err)
	}
	if strings.Join(x.did, " ") != "ground fetch" {
		t.Error(x.did)
	}
}

type kept struct {
	http.Handler
	may bool
}

func (k *kept) MayLead() bool { return k.may }

func TestBackupsOfOthersKeepAMachineFromBecomingTheMainOne(t *testing.T) {
	t.Parallel()
	const job = "sjob_aaaaaaaaaaaaaaaa"
	p := bonded(t)
	x, k := &heir{}, &kept{}
	p.o.Main, p.o.Shelf = x, k
	h := p.start(t)
	ground := wire.MainGrounds{Job: job, Digest: "sha256:" + strings.Repeat("0a", 32)}
	if r := ended(t, h, order(t, wire.MainGround, ground)); r.Answer.Refusal == nil || !errors.Is(r.Answer.Refusal.Err(), wire.ErrShelf) || len(x.did) != 0 {
		t.Fatalf("%+v %v", r, x.did)
	}
	k.may = true
	if r := done(t, h, order(t, wire.MainGround, ground)); r.Answer.Refusal != nil || len(x.did) != 1 {
		t.Fatalf("%+v %v", r, x.did)
	}
}

func TestARemovedMachineForgetsItsTimeAsTheMainOne(t *testing.T) {
	t.Parallel()
	main, other := ids.New(wire.MachineID), ids.New(wire.MachineID)
	for what, c := range map[string]struct {
		side  wire.MainSide
		keeps bool
		want  string
	}{
		"a copy of a move":                       {want: "clear"},
		"without its data":                       {keeps: true},
		"the one that got the role":              {side: wire.MainSide{State: "helps", Keeps: true, After: main}, want: "clear"},
		"one made from a backup of before":       {side: wire.MainSide{State: "helps", Keeps: true, After: other}},
		"after a way back that failed":           {side: wire.MainSide{State: "waits", Keeps: true}},
		"the one that got the role, all is gone": {side: wire.MainSide{State: "helps", After: other}, want: "clear"},
	} {
		p := bonded(t)
		var b bond
		if err := files(p.o.Dir).read(bondFile, &b); err != nil {
			t.Fatal(err)
		}
		b.Joined.Term.Proof = main + ".x"
		if err := files(p.o.Dir).write(bondFile, b); err != nil {
			t.Fatal(err)
		}
		x := &heir{side: c.side}
		p.o.Main = x
		h := p.start(t)
		if r := done(t, h, order(t, wire.MachineLeave, wire.Leave{Data: !c.keeps})); r.Answer.Refusal != nil || strings.Join(x.did, " ") != c.want {
			t.Errorf("%s: %+v %v", what, r, x.did)
		}
	}
}

func TestTheWishForARoleIsOneWord(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for server, want := range map[bool]string{true: "server\n", false: "helper\n"} {
		if err := WishRole(dir, server); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(dir, wishRole)); err != nil || string(b) != want {
			t.Errorf("%q %v", b, err)
		}
	}
}

func TestNothingIsDoneBeforeTheTermIsHeard(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	x := &heir{}
	var heard []int64
	var no error
	p.o.Main, p.o.Heard = x, func(t wire.Term) error {
		heard = append(heard, t.Number)
		return no
	}
	h := p.start(t)
	o := order(t, wire.MainGround, wire.MainGrounds{Job: "sjob_aaaaaaaaaaaaaaaa", Digest: "sha256:" + strings.Repeat("0a", 32)})
	no = os.ErrPermission
	if _, err := h.Take(o); !errors.Is(err, devices.ErrUnavailable) || len(x.did) != 0 {
		t.Fatal(err, x.did)
	}
	no = nil
	if r := done(t, h, o); r.Answer.Refusal != nil || len(x.did) != 1 {
		t.Fatalf("%+v %v", r, x.did)
	}
	o.Term.Number--
	if _, err := h.Take(o); !errors.Is(err, wire.ErrTerm) || slices.Contains(heard, o.Term.Number) {
		t.Error(err, heard)
	}
}
