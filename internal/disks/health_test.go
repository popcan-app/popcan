package disks

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestWhatADriveSaysOfItself(t *testing.T) {
	t.Parallel()
	if h := ParseHealth(example(t, "health-sata.json")); h == nil || *h != (wire.DriveHealth{At: 1798786800, Moved: 8, Waiting: 16, Cable: 3}) {
		t.Errorf("sata: %+v", h)
	}
	// It is hot, which is no reason to replace it.
	h := ParseHealth(example(t, "health-nvme.json"))
	if h == nil || *h != (wire.DriveHealth{At: 1798786800, Critical: 2, Spare: 100, SpareLimit: 10}) {
		t.Fatalf("nvme: %+v", h)
	}
	if got, why := judge(&told{*h, *h, *h}); got != healthFine {
		t.Error(got, why)
	}
	for name, text := range map[string]string{
		"nothing": "", "no object": "[]", "no time": `{"smart_status":{"passed":true}}`, "a box that hides the drive": `{"local_time":{"time_t":5},"smart_support":{"available":false}}`,
		"no answer": `{"local_time":{"time_t":5},"smart_status":{}}`, "too long": `{"local_time":{"time_t":5},"smart_status":{"passed":true}}` + strings.Repeat(" ", maxHealth),
	} {
		if h := ParseHealth([]byte(text)); h != nil {
			t.Errorf("%s: %+v", name, h)
		}
	}
}

func FuzzParseHealth(f *testing.F) {
	f.Add(example(f, "health-sata.json"))
	f.Add(example(f, "health-nvme.json"))
	f.Fuzz(func(t *testing.T, b []byte) {
		h := ParseHealth(b)
		if h == nil {
			return
		}
		d := &wire.Disks{Boot: "1", At: 1, Drives: []wire.Drive{{Print: strings.Repeat("a", 64), Health: h}}}
		if d.Fit() == nil {
			t.Errorf("%+v", h)
		}
	})
}

func TestOnlyWhatGrowsSpeaksAgainstADrive(t *testing.T) {
	t.Parallel()
	type h = wire.DriveHealth
	for name, tt := range map[string]struct {
		first, week, last h
		health            string
		why               []DiskReason
	}{
		"as it was bought used": {h{Moved: 9, Cable: 4}, h{Moved: 9, Cable: 4}, h{Moved: 9, Cable: 4}, healthFine, nil},
		"more damaged places":   {h{Moved: 8}, h{Moved: 8}, h{Moved: 8, Waiting: 16}, healthSoon, []DiskReason{{What: "places", Count: 24, More: 16}}},
		"grown long ago":        {h{}, h{Unreadable: 2}, h{Unreadable: 2}, healthSoon, []DiskReason{{What: "places", Count: 2}}},
		"it says so itself":     {h{}, h{}, h{Fails: true}, healthSoon, []DiskReason{{What: "fails"}}},
		"an old cable":          {h{}, h{Cable: 7}, h{Cable: 7}, healthFine, nil},
		"the cable now":         {h{}, h{Cable: 2}, h{Cable: 7}, healthCable, []DiskReason{{What: "cable", Count: 7, More: 5}}},
		"both, gravest first":   {h{}, h{}, h{Cable: 1, Reported: 1}, healthSoon, []DiskReason{{What: "places", Count: 1, More: 1}, {What: "cable", Count: 1, More: 1}}},
		"little spare":          {h{}, h{}, h{Spare: 9, SpareLimit: 10}, healthSoon, []DiskReason{{What: "worn"}}},
		"only readable":         {h{}, h{}, h{Critical: 8}, healthSoon, []DiskReason{{What: "worn"}}},
		"unreliable":            {h{}, h{}, h{Critical: 4}, healthSoon, []DiskReason{{What: "fails"}}},
		"huge numbers":          {h{}, h{}, h{Moved: 1<<63 - 1, Waiting: 1<<63 - 1}, healthSoon, []DiskReason{{What: "places", Count: 2 * maxCount, More: 2 * maxCount}}},
	} {
		health, why := judge(&told{tt.first, tt.week, tt.last})
		if health != tt.health || len(why) != len(tt.why) {
			t.Errorf("%s: %s %+v", name, health, why)
			continue
		}
		for i := range why {
			if why[i] != tt.why[i] {
				t.Errorf("%s: %+v", name, why)
			}
		}
	}
	if health, why := judge(nil); health != healthSilent || why == nil {
		t.Error(health, why)
	}
}
