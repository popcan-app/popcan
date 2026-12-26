package helper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

type heir struct {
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

func (h *heir) Side() *wire.MainSide { return &wire.MainSide{State: "waits"} }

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

func TestARemovedMachineForgetsItsTimeAsTheMainOne(t *testing.T) {
	t.Parallel()
	for data, want := range map[bool]string{true: "clear", false: ""} {
		p := bonded(t)
		x := &heir{}
		p.o.Main = x
		h := p.start(t)
		if r := done(t, h, order(t, wire.MachineLeave, wire.Leave{Data: data})); r.Answer.Refusal != nil || strings.Join(x.did, " ") != want {
			t.Errorf("data %t: %+v %v", data, r, x.did)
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
