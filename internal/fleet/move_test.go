package fleet

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type ground struct{}

func (ground) KeyOf(_ context.Context, id string) (string, error) {
	if id == "main" {
		return "", nil
	}
	return id, nil
}

func (ground) IDOf(_ context.Context, key string) (string, error) {
	if key == "" {
		return "main", nil
	}
	return key, nil
}

func (ground) PhoneAt(context.Context, string, int64) (devices.Provider, func() error, error) {
	return nil, nil, machines.ErrNotFound
}

func (ground) PhoneMoved(context.Context) error { return nil }

func TestAMoveOfThePhoneThatIsNotBuiltLeavesItWhereItIs(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := NewMover(MoverOptions{Store: st, Ground: ground{}, On: func(context.Context) bool { return true }, Now: time.Now, Log: store.NopLogger()})
	if _, err := m.Move(ctx, "m1"); !errors.Is(err, machines.ErrNoPhone) {
		t.Fatalf("without a phone: %v", err)
	}
	if err := st.Q.CreateDevice(ctx, db.CreateDeviceParams{ID: PhoneID, Name: "Phone", Kind: "phone", Identity: "{}", SidecarToken: "t", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, "UPDATE devices SET data_id = 'd1'"); err != nil {
		t.Fatal(err)
	}
	was, err := st.Q.PhonePlaced(ctx, PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Move(ctx, "main"); !errors.Is(err, machines.ErrState) {
		t.Fatalf("to where it is: %v", err)
	}
	j, err := m.Move(ctx, "m1")
	if err != nil || j.From != "main" || j.To != "m1" || j.Status != "running" {
		t.Fatalf("%+v %v", j, err)
	}
	if _, err := m.Move(ctx, "m2"); !errors.Is(err, machines.ErrState) {
		t.Fatalf("a second one: %v", err)
	}
	if err := m.round(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := m.State(ctx)
	if err != nil || s.Job == nil || s.Job.Status != "failed" || s.Job.Code != codeNotBuilt || s.Back != nil {
		t.Fatalf("%+v %v", s.Job, err)
	}
	if now, err := st.Q.PhonePlaced(ctx, PhoneID); err != nil || now != was {
		t.Fatalf("%+v %v", now, err)
	}
	if _, err := m.Back(ctx); !errors.Is(err, machines.ErrNoWay) {
		t.Fatal(err)
	}
}
