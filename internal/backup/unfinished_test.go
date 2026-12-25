package backup

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
)

// halfCopied is a phone with the volume of a copy the server did not finish.
type halfCopied struct {
	FakeDevices
	left    []PhoneCopy
	failing error
}

func (h *halfCopied) Copies(context.Context) ([]PhoneCopy, error) { return h.left, nil }

func (h *halfCopied) Taken(_ context.Context, id string) ([]string, error) {
	var refs []string
	for _, c := range h.left {
		if c.Backup == id {
			refs = append(refs, c.Ref)
		}
	}
	return refs, h.failing
}

func (h *halfCopied) Drop(_ context.Context, snaps []BackupDeviceSnapshot) error {
	for _, s := range snaps {
		h.left = slices.DeleteFunc(h.left, func(c PhoneCopy) bool { return c.Ref == s.Ref })
	}
	return nil
}

func TestAnUnfinishedCopyOfThePhoneGoesWithItsRow(t *testing.T) {
	t.Parallel()
	for name, remove := range map[string]func(*Service, *clock, string) error{
		"deleted": func(s *Service, _ *clock, id string) error { return s.Delete(context.Background(), id) },
		"pruned": func(s *Service, c *clock, _ string) error {
			c.t = c.t.Add(31 * 24 * time.Hour)
			_, err := s.Prune(context.Background(), Keep{Server: 1, Phone: 1})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			svc, _, _, c := setup(t)
			id, err := svc.openPhone(ctx, triggerManual, "")
			if err != nil {
				t.Fatal(err)
			}
			phone := &halfCopied{left: []PhoneCopy{{Ref: "half", Backup: id, Name: "backup-" + id, Created: c.t}}, failing: errors.New("no answer")}
			svc.SetDevices(phone)
			if err := svc.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			if err := remove(svc, c, id); err == nil {
				t.Fatal("the row went while its volume could not be deleted")
			}
			phone.failing = nil
			if err := remove(svc, c, id); err != nil {
				t.Fatal(err)
			}
			if err := svc.Adopt(ctx); err != nil {
				t.Fatal(err)
			}
			if got := listed(t, svc); len(got) != 0 || len(phone.left) != 0 {
				t.Fatalf("listed %+v, left %+v on %s", got, phone.left, fleet.PhoneID)
			}
		})
	}
}

// stuck is a phone that cannot delete one of its copies.
type stuck struct {
	halfCopied
	ref string
}

func (d *stuck) Drop(ctx context.Context, snaps []BackupDeviceSnapshot) error {
	if snaps[0].Ref == d.ref {
		return errors.New("in use")
	}
	return d.halfCopied.Drop(ctx, snaps)
}

func TestACopyThatCannotBeDeletedHoldsNoOtherBack(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _, _, c := setup(t)
	phone := &stuck{ref: "first"}
	for _, ref := range []string{"first", "second"} {
		id, err := svc.openPhone(ctx, triggerManual, "")
		if err != nil {
			t.Fatal(err)
		}
		phone.left = append(phone.left, PhoneCopy{Ref: ref, Backup: id, Created: c.t})
		c.t = c.t.Add(time.Minute)
	}
	svc.SetDevices(phone)
	if err := svc.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(31 * 24 * time.Hour)
	if n, err := svc.Prune(ctx, Keep{Server: 1, Phone: 1}); n != 1 || err == nil {
		t.Errorf("%d removed: %v", n, err)
	}
	if got := listed(t, svc); len(got) != 1 || len(phone.left) != 1 || phone.left[0].Ref != "first" {
		t.Fatalf("listed %+v, left %+v", got, phone.left)
	}
}

func TestACopyACrashInterruptedIsRemovedAtTheNextStart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _, _, c := setup(t)
	id, err := svc.openPhone(ctx, triggerManual, "")
	if err != nil {
		t.Fatal(err)
	}
	phone := &halfCopied{left: []PhoneCopy{{Ref: "half", Backup: id, Name: "backup-" + id, Created: c.t}, {Ref: "mine", Name: "Mine", Created: c.t}}}
	svc.SetDevices(phone)
	if err := svc.Adopt(ctx); err != nil || len(phone.left) != 2 {
		t.Fatalf("a copy that is being made is gone: %+v %v", phone.left, err)
	}
	if err := svc.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.Adopt(ctx); err != nil {
		t.Fatal(err)
	}
	if len(phone.left) != 1 || phone.left[0].Ref != "mine" {
		t.Fatalf("left %+v", phone.left)
	}
	if it, err := svc.Get(ctx, id); err != nil || it.Status != "failed" || it.Error != codeInterrupted {
		t.Fatalf("%+v %v", it, err)
	}
}
