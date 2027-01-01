package rooms

import "testing"

func TestWhatIsSuggested(t *testing.T) {
	t.Parallel()
	main := DiskRoom{Free: 60}
	full := DiskRoom{Free: 3, Why: WhyFull}
	disk := func(id, usedFor string, change func(*DiskRoom)) DiskRoom {
		r := DiskRoom{Disk: id, UsedFor: usedFor, Free: 100}
		if change != nil {
			change(&r)
		}
		return r
	}
	const none = "none"
	for name, c := range map[string]struct {
		all        []DiskRoom
		app, files string
	}{
		"a disk for large files":      {[]DiskRoom{main, disk("big", "large", nil)}, "", "big"},
		"a disk for nothing yet":      {[]DiskRoom{main, disk("big", "", nil)}, "", ""},
		"a disk for backups":          {[]DiskRoom{main, disk("copies", "backups", nil)}, "", ""},
		"it is away":                  {[]DiskRoom{main, disk("big", "large", func(r *DiskRoom) { r.Why = WhyAway })}, "", ""},
		"it is almost full":           {[]DiskRoom{main, disk("big", "large", func(r *DiskRoom) { r.Low = true })}, "", ""},
		"it should be replaced":       {[]DiskRoom{main, disk("big", "large", func(r *DiskRoom) { r.Failing = true })}, "", ""},
		"the main disk is full":       {[]DiskRoom{full, disk("copies", "backups", nil), disk("big", "", nil)}, "big", "big"},
		"nothing takes anything":      {[]DiskRoom{full, disk("big", "", func(r *DiskRoom) { r.Why = WhyReadOnly })}, none, none},
		"the one with more room":      {[]DiskRoom{main, disk("big", "large", nil), disk("huge", "large", func(r *DiskRoom) { r.Free = 200 })}, "", "huge"},
		"a disk of another server":    {[]DiskRoom{main, disk("big", "large", func(r *DiskRoom) { r.Machine = "m_attic" })}, "", ""},
		"what was suggested does not": {[]DiskRoom{main, disk("big", "", func(r *DiskRoom) { r.Suggested = true })}, "", ""},
	} {
		for k, want := range map[Kind]string{App: c.app, Files: c.files} {
			got, n := none, 0
			for _, r := range Offer(c.all, k) {
				if r.Suggested {
					got, n = r.Disk, n+1
				}
			}
			if got != want || n > 1 {
				t.Errorf("%s: %q of %d for %d, want %q", name, got, n, k, want)
			}
		}
	}
}

func TestOneDiskIsNoQuestion(t *testing.T) {
	t.Parallel()
	for _, all := range [][]DiskRoom{nil, {{Free: 60}}, {{Free: 60}, {Machine: "m_attic", Free: 60}}} {
		if got := Offer(all, App); got != nil {
			t.Errorf("%+v", got)
		}
	}
	all := []DiskRoom{{}, {Disk: "big"}, {Machine: "m_attic", Disk: "big", Free: 7}}
	if r, ok := Find(all, "m_attic", "big"); !ok || r.Free != 7 {
		t.Error(r, ok)
	}
	if _, ok := Find(all, "m_attic", ""); ok {
		t.Error("a disk nobody has")
	}
}
