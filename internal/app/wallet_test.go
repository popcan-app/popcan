package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/wallet"
)

type fakeWalletSkills struct {
	err  error
	seen []string
}

func (f *fakeWalletSkills) Authorize(_ context.Context, c skills.Caller, slug, name string) (skills.Grant, error) {
	f.seen = append(f.seen, c.Kind+":"+slug+"#"+name)
	return skills.Grant{}, f.err
}

type fakeWalletRuns struct{ reqs []runs.Request }

func (f *fakeWalletRuns) Submit(_ context.Context, r runs.Request) (runs.SkillRun, error) {
	f.reqs = append(f.reqs, r)
	return runs.SkillRun{}, nil
}

func TestWalletRunner(t *testing.T) {
	t.Parallel()
	sk, rs := &fakeWalletSkills{}, &fakeWalletRuns{}
	w := walletRunner{sk: sk, runs: rs}
	if err := w.Run(t.Context(), wallet.ActRequest{Ref: "parkly#stop", Item: "wal_1", Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	var p map[string]string
	_ = json.Unmarshal(rs.reqs[0].Params, &p)
	if sk.seen[0] != "wallet:parkly#stop" || rs.reqs[0].Caller.Kind != "wallet" || rs.reqs[0].Caller.ID != "wal_1" || p["item"] != "wal_1" || p["action"] != "stop" {
		t.Fatalf("%v %+v %v", sk.seen, rs.reqs[0], p)
	}
	if err := w.Run(t.Context(), wallet.ActRequest{Ref: "not a ref", Item: "wal_1"}); err == nil || len(rs.reqs) != 1 {
		t.Fatal("bad ref submitted")
	}
	sk.err = skills.ErrNotFound
	if err := w.Run(t.Context(), wallet.ActRequest{Ref: "parkly#gone", Item: "wal_1"}); err == nil || len(rs.reqs) != 1 {
		t.Fatal("unauthorized function submitted")
	}
	sk.err = skills.ErrNotApproved
	if err := w.Run(t.Context(), wallet.ActRequest{Ref: "parkly#stop", Item: "wal_1"}); !errors.Is(err, wallet.ErrNotApproved) || len(rs.reqs) != 1 {
		t.Fatal("unapproved function submitted", err)
	}
}

type fakeDoer struct{ err error }

func (f fakeDoer) Do(context.Context, func(*deviceapi.Client) error) error { return f.err }

func TestWalletLauncherPassesDeviceErrors(t *testing.T) {
	t.Parallel()
	boom := errors.New("gone")
	if err := (walletLauncher{m: fakeDoer{err: boom}}).LaunchApp(t.Context(), "com.example.app", 0); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}
