package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// leaving is a server with an owner, a phone and both backed up, here and on a disk.
func leaving(t *testing.T, arch ...string) (r *rig, h *handset, usb string, first OwnBackup, phone BackupItem) {
	t.Helper()
	r, h = phoned(t)
	h.arch = strings.Join(arch, "")
	if _, err := r.st.DB.ExecContext(t.Context(), "INSERT INTO owner (id, name, webauthn_id, created_at) VALUES (1, 'Me', x'00', 1)"); err != nil {
		t.Fatal(err)
	}
	usb = r.disk("usb")
	put(t, filepath.Join(r.data, nameKey), strings.Repeat("k", 32))
	if _, err := r.SetPhonePlan(t.Context(), BackupPlanChange{Preset: presetFull, Places: []string{places.Here, usb}}); err != nil {
		t.Fatal(err)
	}
	r.number("before")
	phone = r.phoneMade(r.beforeUpdate)
	first = r.made()
	r.pumped()
	return r, h, usb, first, phone
}

// reaching is a new server with a blank phone that has the key and sees the backups of the old one.
func reaching(t *testing.T, r *rig) (*rig, *handset) {
	t.Helper()
	n, h := phoned(t)
	n.fake, n.disks, n.c.t = r.fake, r.disks, r.c.t
	n.fake.Volumes = h.dir
	h.write("blank")
	n.number("fresh")
	n.wire()
	n.SetPhone(h)
	if _, err := n.UsePlace(t.Context(), BackupPlaceInput{Kind: "disk", Name: "usb", Folder: "usb"}); err != nil {
		t.Fatal(err)
	}
	n.wants("locked")
	n.opened(r.keyText())
	return n, h
}

// landed is again on a server whose engine sees where the folders of the areas go.
func (r *rig) landed(h *handset) {
	r.t.Helper()
	r.again(h)
	r.svc.rename = func(from, to string) error {
		r.fake.Moved(from, to)
		return os.Rename(from, to)
	}
}

func (r *rig) settles(h *handset) {
	r.t.Helper()
	for range 3 {
		if len(h.ordered) > 0 {
			ref := h.ordered[0]
			h.ordered = nil
			r.RestoreEnded(r.t.Context(), ref, h.Restore(r.t.Context(), ref, nil))
		}
		r.c.t = r.c.t.Add(time.Hour)
		r.tick(r.t.Context())
		r.svc.Wait()
	}
}

func TestThePhoneOfAnotherProcessorComesToo(t *testing.T) {
	t.Parallel()
	r, _, _, _, _ := leaving(t, "riscv64")
	n, h := reaching(t, r)
	chosen := n.Arrival(t.Context()).Found[0].ID
	facts, err := n.ShowArrival(t.Context(), chosen)
	if err != nil || facts.Phone == nil || !facts.Phone.Other {
		t.Fatalf("%+v %v", facts, err)
	}
	if _, err := n.TakeArrival(t.Context(), chosen, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.landed(h)
	n.settles(h)
	if st := n.PhoneStatus(t.Context()); st.Arriving || h.says() != "before" {
		t.Fatalf("%+v %q", st, h.says())
	}
}

func TestThePhoneMovesWithPopcan(t *testing.T) {
	t.Parallel()
	r, _, usb, first, phone := leaving(t)
	if m, err := r.Move(t.Context()); err != nil || !slices.Equal(m.Offered, []string{ThingPopcan, ThingPhone}) {
		t.Fatalf("%+v %v", m, err)
	}
	n, h := reaching(t, r)
	chosen := n.Arrival(t.Context()).Found[0].ID
	facts, err := n.ShowArrival(t.Context(), chosen)
	if err != nil || facts.Phone == nil || facts.Phone.Other {
		t.Fatalf("%+v %v", facts, err)
	}
	if _, err := n.TakeArrival(t.Context(), chosen, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.landed(h)
	h.unmade = errors.New("its Android is not here yet")
	n.settles(h)
	if st := n.PhoneStatus(t.Context()); !st.Arriving || h.says() != "blank" || n.numbered() != "before" {
		t.Fatalf("%+v %q", st, h.says())
	}
	h.unmade = nil
	n.settles(h)
	st := n.PhoneStatus(t.Context())
	if st.Arriving || h.says() != "before" || st.LastRestore == nil || st.LastRestore.Error != "" || st.LastRestore.Copy != "" || *h.peers["s-1"] != 10042 {
		t.Fatalf("%+v %q", st.LastRestore, h.says())
	}
	h.write("later")
	n.settles(h)
	if h.says() != "later" || h.made != 1 {
		t.Fatal("the phone was brought back twice")
	}
	if _, err := n.AcceptPlace(t.Context(), usb, places.OffUnsaid); err != nil {
		t.Fatal(err)
	}
	n.pumped()
	if n.state(phone.ID, usb) != spotDone || n.state(first.ID, usb) != spotDone {
		t.Fatalf("%+v %+v", n.phones(), n.items())
	}
	if plan, err := n.PhonePlan(t.Context()); err != nil || !slices.Contains(plan.Places, usb) {
		t.Fatalf("%+v %v", plan, err)
	}
}

func TestThePhoneStaysBehindWhenItIsNotWanted(t *testing.T) {
	t.Parallel()
	r, _, _, first, _ := leaving(t)
	n, h := reaching(t, r)
	if _, err := n.TakeArrival(t.Context(), first.ID, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	if err := n.StopArrival(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	n.wants("none")
	if _, err := n.UsePlace(t.Context(), BackupPlaceInput{Kind: "disk", Name: "usb", Folder: "usb"}); err != nil {
		t.Fatal(err)
	}
	n.wants("locked")
	n.opened(r.keyText())
	if _, err := n.TakeArrival(t.Context(), first.ID, false); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.landed(h)
	n.settles(h)
	if h.says() != "blank" || n.PhoneStatus(t.Context()).Arriving || len(n.phones()) != 0 {
		t.Fatalf("%q %+v", h.says(), n.phones())
	}
}

func TestAMoveWithThePhoneStoppedAnywhereBringsItOnce(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, late := range []bool{false, true} {
		for k := 1; ; k++ {
			r, _, _, _, _ := leaving(t)
			n, h := reaching(t, r)
			chosen := n.Arrival(t.Context()).Found[0].ID
			take := func(r *rig) {
				_, _ = r.TakeArrival(context.Background(), chosen, true)
				r.svc.Wait()
			}
			name := ""
			if late {
				take(n)
				n.landed(h)
				name = n.cutAt(k, func(r *rig) {
					r.tick(context.Background())
					r.svc.Wait()
				})
			} else {
				name = n.cutAt(k, take)
			}
			if name == "" {
				break
			}
			seen[name] = true
			n.landed(h)
			if err := n.ResumePhone(t.Context()); err != nil {
				t.Fatal(err)
			}
			n.settles(h)
			want := map[string]string{"fresh": "blank", "before": "before"}[n.numbered()]
			if h.says() != want || n.PhoneStatus(t.Context()).Arriving {
				t.Errorf("%s: Popcan is %q and the phone %q", name, n.numbered(), h.says())
			}
		}
	}
	for _, name := range []string{"phone here", "phone ordered", "phone adopted", "volume made", "volume whole", "restore ordered"} {
		if !seen[name] {
			t.Error("never stopped at", name)
		}
	}
}

func TestAPhoneThereWasNoRoomForComesLater(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		used bool
		want string
	}{"room again": {false, "before"}, "the owner went on": {true, "blank"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _, _, _, _ := leaving(t)
			n, h := reaching(t, r)
			if _, err := n.TakeArrival(t.Context(), n.Arrival(t.Context()).Found[0].ID, true); err != nil {
				t.Fatal(err)
			}
			n.wants("ready")
			n.landed(h)
			free := int64(1)
			n.svc.SetFree(func() (int64, error) { return free, nil })
			n.told.take()
			n.settles(h)
			told := slices.DeleteFunc(n.told.take(), func(x Notice) bool { return !x.Phone })
			if st := n.PhoneStatus(t.Context()); !st.Arriving || h.says() != "blank" || len(told) != 1 || told[0].Why != TroubleNoSpace {
				t.Fatalf("%+v %+v", st, told)
			}
			own := n.phoneBack(n.phoneMade(func(ctx context.Context) (BackupItem, error) {
				free = 1 << 40
				defer func() { free = 1 }()
				return n.beforeUpdate(ctx)
			}).ID)
			if own.Error != TroubleNoSpace || !n.PhoneStatus(t.Context()).Arriving {
				t.Fatalf("another restore that failed ended the wait: %+v", own)
			}
			free = 1 << 40
			if c.used {
				h.size = blankPhone
			}
			n.c.t = n.c.t.Add(restMost)
			n.settles(h)
			if st := n.PhoneStatus(t.Context()); st.Arriving || h.says() != c.want {
				t.Fatalf("%+v %q", st, h.says())
			}
		})
	}
}

func TestThePhoneComesAsSoonAsItsAndroidIsHere(t *testing.T) {
	t.Parallel()
	r, _, _, _, _ := leaving(t)
	n, h := reaching(t, r)
	if _, err := n.TakeArrival(t.Context(), n.Arrival(t.Context()).Found[0].ID, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.landed(h)
	h.unmade = devices.ErrState
	for range 5 {
		n.tick(t.Context())
	}
	h.unmade = nil
	n.tick(t.Context())
	n.svc.Wait()
	if h.says() != "before" {
		t.Fatal("it rests after a download that took a while")
	}
}

func waitingFor(t *testing.T) (*rig, *handset) {
	t.Helper()
	r, _, _, _, _ := leaving(t)
	n, h := reaching(t, r)
	if _, err := n.TakeArrival(t.Context(), n.Arrival(t.Context()).Found[0].ID, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.landed(h)
	return n, h
}

func TestTheOwnerMayBeginWithAnEmptyPhone(t *testing.T) {
	t.Parallel()
	n, h := waitingFor(t)
	h.unmade = devices.ErrState
	n.settles(h)
	if !n.Coming() {
		t.Fatal("the phone may start empty")
	}
	if err := n.svc.turn(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := n.BeginEmpty(t.Context()); !errors.Is(err, ErrBusy) || !n.Coming() {
		t.Fatal("it is given up while work goes on:", err)
	}
	n.end()
	if err := n.BeginEmpty(t.Context()); err != nil || n.Coming() {
		t.Fatal(err)
	}
	h.unmade = nil
	n.landed(h)
	n.settles(h)
	if h.says() != "blank" || n.Coming() || len(n.phones()) != 1 {
		t.Fatalf("%q %+v", h.says(), n.phones())
	}
	if err := n.BeginEmpty(t.Context()); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAPhoneThatDidNotComeIsStillWaitedFor(t *testing.T) {
	t.Parallel()
	n, h := waitingFor(t)
	h.fail = errors.New("boom")
	n.told.take()
	n.settles(h)
	told := slices.DeleteFunc(n.told.take(), func(x Notice) bool { return !x.Phone })
	if !n.Coming() || len(told) != 1 || told[0].Why != TroubleFailed {
		t.Fatalf("%v %+v", n.Coming(), told)
	}
	h.fail = nil
	n.c.t = n.c.t.Add(restMost)
	n.settles(h)
	if n.Coming() || h.says() != "before" {
		t.Fatalf("%q", h.says())
	}
}

func TestAPhoneWhoseBackupIsGoneIsNotEmptyByItself(t *testing.T) {
	t.Parallel()
	n, h := waitingFor(t)
	h.unmade = devices.ErrState
	n.settles(h)
	n.told.take()
	for id := range n.phones() {
		_, err := n.PinPhone(t.Context(), id, false)
		if err = errors.Join(err, n.DeletePhone(t.Context(), id)); err != nil {
			t.Fatal(err)
		}
	}
	h.unmade = nil
	n.settles(h)
	n.settles(h)
	told := slices.DeleteFunc(n.told.take(), func(x Notice) bool { return !x.Phone })
	if !n.Coming() || h.says() != "blank" || len(told) != 1 || told[0].Why != TroubleGone {
		t.Fatalf("%v %q %+v", n.Coming(), h.says(), told)
	}
}

func TestAResetForgetsThePhoneThatIsWaitedFor(t *testing.T) {
	t.Parallel()
	n, _ := waitingFor(t)
	if err := n.svc.Forget(); err != nil || n.Coming() {
		t.Fatal("the phone never starts again:", err)
	}
}

func TestThePhoneComesAtOnceAfterTheOwnersAnswer(t *testing.T) {
	t.Parallel()
	r, _, _, _, _ := leaving(t)
	n, h := reaching(t, r)
	if _, err := n.TakeArrival(t.Context(), n.Arrival(t.Context()).Found[0].ID, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.landed(h)
	look := func() {
		n.tick(t.Context())
		n.svc.Wait()
	}
	h.unmade = wire.ErrAway
	look()
	look()
	if st := n.PhoneStatus(t.Context()); !st.Arriving || h.wanted {
		t.Fatalf("before the answer: %+v", st)
	}
	h.unmade = nil
	if err := n.BringPhone(t.Context()); err != nil {
		t.Fatal(err)
	}
	look()
	if st := n.PhoneStatus(t.Context()); st.Arriving || h.says() != "before" || !h.wanted {
		t.Fatalf("%+v %q", st, h.says())
	}
	h.wanted = false
	if err := n.BringPhone(t.Context()); err != nil || h.wanted {
		t.Fatal("a phone that came long ago was turned on")
	}
}

func TestAPhoneWhosePlaceIsNotKnownDoesNotRest(t *testing.T) {
	t.Parallel()
	r, _, _, _, _ := leaving(t)
	n, h := reaching(t, r)
	if _, err := n.TakeArrival(t.Context(), n.Arrival(t.Context()).Found[0].ID, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.landed(h)
	h.unmade = wire.ErrAway
	n.tick(t.Context())
	n.svc.Wait()
	h.unmade = nil
	n.tick(t.Context())
	n.svc.Wait()
	if h.says() != "before" {
		t.Fatal("the phone waits although its place is known")
	}
}
