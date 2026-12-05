package link

import (
	"errors"
	"testing"

	"github.com/popcan-app/contracts/contractstest"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
)

func TestKeeperDamagedEntryIsVacant(t *testing.T) {
	ctx := t.Context()
	st := openStore(t)
	mem := memory.New()
	seed := NewKeeper(st.Q, mem, nil, contractstest.Epoch)
	phrase, popID, err := seed.Create(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	row, err := st.Q.LinkIdentityGet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mem.Put(ctx, row.SecretID, secrets.Secret{Kind: secrets.KindKey, Name: keeperName, Value: "edited by hand"}); err != nil {
		t.Fatal(err)
	}
	k := NewKeeper(st.Q, mem, nil, contractstest.Epoch)
	if _, err := k.Signer(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("edited entry signed: %v", err)
	}
	if _, err := mem.Put(ctx, row.SecretID, secrets.Secret{Kind: secrets.KindKey, Name: keeperName, Value: phrase}); err != nil {
		t.Fatal(err)
	}
	if s, err := k.Signer(ctx); err != nil || s.ID() != popID {
		t.Fatalf("a repaired entry needs a restart: %v", err)
	}

	other, _ := fixturePhrase(t, 3)
	if _, err := mem.Put(ctx, row.SecretID, secrets.Secret{Kind: secrets.KindKey, Name: keeperName, Value: other}); err != nil {
		t.Fatal(err)
	}
	k = NewKeeper(st.Q, mem, nil, contractstest.Epoch)
	if _, err := k.Signer(ctx); !errors.Is(err, ErrNoIdentity) {
		t.Fatalf("swapped entry signed: %v", err)
	}
	restored, restoredID := fixturePhrase(t, 2)
	got, err := k.Restore(ctx, restored, false)
	if err != nil || got != restoredID {
		t.Fatalf("restore over a damaged entry: %q %v", got, err)
	}
	if mem.Len() != 1 {
		t.Fatalf("damaged entry kept: %d secrets", mem.Len())
	}
	if row, err = st.Q.LinkIdentityGet(ctx); err != nil {
		t.Fatal(err)
	}
	if err := mem.Delete(ctx, row.SecretID); err != nil {
		t.Fatal(err)
	}
	k = NewKeeper(st.Q, mem, nil, contractstest.Epoch)
	if _, _, err := k.Create(ctx, false); err != nil {
		t.Fatalf("create over a deleted entry: %v", err)
	}
	if _, _, err := k.Create(ctx, false); !errors.Is(err, ErrHasIdentity) {
		t.Fatalf("create over a readable ID: %v", err)
	}
}

func TestRefreshDuringIDSwitchKeepsOldStateOut(t *testing.T) {
	r := setup(t, true)
	k := NewKeeper(r.st.Q, memory.New(), nil, contractstest.Epoch)
	r.svc.opt.Identity = k
	ctx := t.Context()
	phrase, _ := fixturePhrase(t, 1)
	if _, err := r.svc.RestoreID(ctx, phrase, false); err != nil {
		t.Fatal(err)
	}
	r.fetch.bundle, r.fetch.state = seal(t, sampleBundle(3)), r.state(t, 1)
	var switched string
	r.fetch.onState = func() {
		r.fetch.onState = nil
		c, err := r.svc.CreateID(ctx, true)
		if err != nil {
			t.Error(err)
		}
		switched = c.ID
	}
	_ = r.svc.Refresh(ctx)
	if switched == "" {
		t.Fatal("no switch during the fetch")
	}
	if _, st := r.svc.current(ctx); st != nil {
		t.Fatalf("the old ID's state came back after a switch: %s", st.ID)
	}
	if a := r.svc.Achievements(ctx, "en"); a.Identity || a.Instances != 0 {
		t.Fatalf("achievements show the old ID: %+v", a)
	}
	if _, err := r.st.Q.LinkDocumentGet(ctx, kindState); err == nil {
		t.Fatal("the old ID's state was stored after a switch")
	}
}

func TestStaleStateHiddenWhenSignerChanges(t *testing.T) {
	r := setup(t, true)
	ctx := t.Context()
	r.fetch.bundle, r.fetch.state = seal(t, sampleBundle(3)), r.state(t, 1)
	if err := r.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, st := r.svc.current(ctx); st == nil {
		t.Fatal("no state after refresh")
	}
	other, err := contractstest.Identity(2)
	if err != nil {
		t.Fatal(err)
	}
	r.svc.opt.Identity = fakeIdentity{other}
	if _, st := r.svc.current(ctx); st != nil {
		t.Fatal("state of another ID shown")
	}
	r.svc.opt.Identity = fakeIdentity{}
	if a := r.svc.Achievements(ctx, "en"); a.Identity {
		t.Fatal("state shown with no identity")
	}
}

func TestCreateShowsPhraseWhenCleanupFails(t *testing.T) {
	r := setup(t, true)
	mem := memory.New()
	k := NewKeeper(r.st.Q, mem, nil, contractstest.Epoch)
	r.svc.opt.Identity = k
	ctx := t.Context()
	if _, err := r.svc.CreateID(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.DB.ExecContext(ctx, "DROP TABLE link_exports"); err != nil {
		t.Fatal(err)
	}
	created, err := r.svc.CreateID(ctx, true)
	if err != nil || created.Phrase == "" || created.ID == "" {
		t.Fatalf("a committed ID was not shown: %+v %v", created.ID, err)
	}
	if s, err := k.Signer(ctx); err != nil || s.ID() != created.ID {
		t.Fatalf("signer %v", err)
	}
	phrase, popID := fixturePhrase(t, 2)
	got, err := r.svc.RestoreID(ctx, phrase, true)
	if err != nil || got.ID != popID {
		t.Fatalf("a committed restore was not reported: %+v %v", got, err)
	}
}
