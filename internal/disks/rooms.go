package disks

import (
	"context"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// Rooms is every disk of every server something new could be put on, each main disk first. A disk that was taken out and
// one the owner plugs in now and then are left out.
func (s *Service) Rooms(ctx context.Context) ([]rooms.DiskRoom, error) {
	s.mu.Lock()
	st, err := s.sync(ctx)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := []rooms.DiskRoom{}
	for _, m := range st.machines {
		r := m.Disks
		if r == nil {
			r = &wire.Disks{}
		}
		add := func(d Disk) {
			out = append(out, rooms.DiskRoom{
				Machine: keyOf(m), Server: m.Name, Disk: d.ID, Name: d.Name, Size: d.Size, Free: d.Free, UsedFor: d.UsedFor,
				Low: d.Low != "", Failing: d.Health == healthSoon, Why: whyNot(m, d),
			})
		}
		add(st.main(m, r, drivesOf(r, "")))
		for i := range st.disks {
			d := &st.disks[i]
			if d.Machine == keyOf(m) && d.Comes == 0 && d.State != string(wire.DiskClosed) {
				add(st.view(s.o.Now(), d, r))
			}
		}
	}
	return out, nil
}

func whyNot(m Machine, d Disk) string {
	switch {
	case m.Away:
		return rooms.WhyServer
	case d.State == string(wire.DiskAway), d.State == string(wire.DiskHeld):
		return rooms.WhyAway
	case d.State == string(wire.DiskReadOnly):
		return rooms.WhyReadOnly
	case d.State != string(wire.DiskHere):
		return rooms.WhyTrouble
	case d.Low == "stops", d.Low == "full":
		return rooms.WhyFull
	}
	return ""
}
