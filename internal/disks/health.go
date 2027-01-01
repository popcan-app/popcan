package disks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	maxHealth = 256 << 10
	maxCount  = 1 << 53

	healthFine   = "fine"
	healthCable  = "cable"
	healthSoon   = "soon"
	healthSilent = "silent"

	// hot is the bit of an NVMe drive's warning that only says that it is warm.
	hot = 1 << 1
	// worn are its bits for too little spare and for a drive that takes no more writes.
	worn = 1<<0 | 1<<3
)

// ParseHealth reads what smartctl wrote about a drive. It is nil when the drive told nothing of use.
func ParseHealth(b []byte) *wire.DriveHealth {
	if len(b) > maxHealth {
		return nil
	}
	var in struct {
		Time struct {
			At int64 `json:"time_t"`
		} `json:"local_time"`
		Status *struct {
			Passed *bool `json:"passed"`
		} `json:"smart_status"`
		Values *struct {
			Table []struct {
				ID  int `json:"id"`
				Raw struct {
					Value  json.Number `json:"value"`
					String string      `json:"string"`
				} `json:"raw"`
			} `json:"table"`
		} `json:"ata_smart_attributes"`
		NVMe *struct {
			Critical int64 `json:"critical_warning"`
			Spare    int64 `json:"available_spare"`
			Limit    int64 `json:"available_spare_threshold"`
		} `json:"nvme_smart_health_information_log"`
	}
	if json.Unmarshal(b, &in) != nil || in.Time.At <= 0 || in.Time.At > maxNumber {
		return nil
	}
	h := &wire.DriveHealth{At: in.Time.At}
	said := false
	if in.NVMe != nil {
		h.Critical, h.Spare, h.SpareLimit = count(in.NVMe.Critical), count(in.NVMe.Spare), count(in.NVMe.Limit)
		return h
	}
	if in.Status != nil && in.Status.Passed != nil {
		said, h.Fails = true, !*in.Status.Passed
	}
	if in.Values != nil {
		into := map[int]*int64{5: &h.Moved, 187: &h.Reported, 197: &h.Waiting, 198: &h.Unreadable, 199: &h.Cable}
		for _, v := range in.Values.Table {
			if to := into[v.ID]; to != nil {
				said, *to = true, rawCount(v.Raw.String, v.Raw.Value)
			}
		}
	}
	if !said {
		return nil
	}
	return h
}

// rawCount is the number smartctl shows first. The raw value itself may have other numbers in its upper bytes.
func rawCount(text string, value json.Number) int64 {
	digits := text
	if i := strings.IndexFunc(text, func(c rune) bool { return c < '0' || c > '9' }); i >= 0 {
		digits = text[:i]
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		if n, err = value.Int64(); err != nil {
			return 0
		}
	}
	return count(n)
}

func count(n int64) int64 { return min(max(n, 0), maxCount) }

// driveKey names a drive over restarts and sockets. Empty for one without a serial number, which could be another one next time.
func driveKey(v wire.Drive) string {
	if v.Serial == "" {
		return ""
	}
	return sum(v.Maker, v.Model, v.Serial)
}

func sum(words ...string) string {
	s := sha256.Sum256([]byte(strings.Join(words, "\x00")))
	return hex.EncodeToString(s[:])
}

// told is what is kept of a drive: its first words, those of a week ago and the last ones.
type told struct{ first, week, last wire.DriveHealth }

func places(h wire.DriveHealth) int64 {
	return count(h.Moved) + count(h.Reported) + count(h.Waiting) + count(h.Unreadable)
}

// judge says what the words of a drive come to. What it had when it was first seen says nothing.
func judge(t *told) (health string, why []DiskReason) {
	why = []DiskReason{}
	if t == nil {
		return healthSilent, why
	}
	h, f, w := t.last, t.first, t.week
	if h.Fails || h.Critical&^(hot|worn) != 0 {
		why = append(why, DiskReason{What: "fails"})
	}
	if h.Moved > f.Moved || h.Reported > f.Reported || h.Waiting > f.Waiting || h.Unreadable > f.Unreadable {
		why = append(why, DiskReason{What: "places", Count: places(h), More: max(places(h)-places(w), 0)})
	}
	if h.Critical&worn != 0 || h.SpareLimit > 0 && h.Spare < h.SpareLimit {
		why = append(why, DiskReason{What: "worn"})
	}
	if h.Cable > w.Cable {
		why = append(why, DiskReason{What: "cable", Count: h.Cable, More: h.Cable - w.Cable})
	}
	return healthOf(why, healthFine), why
}

var gravest = []string{"fails", "places", "worn", "damage", "errors", "drops", "cable"}

// healthOf is the worst of the reasons, which it puts in order.
func healthOf(why []DiskReason, none string) string {
	slices.SortStableFunc(why, func(a, b DiskReason) int { return slices.Index(gravest, a.What) - slices.Index(gravest, b.What) })
	switch {
	case len(why) == 0:
		return none
	case slices.Index(gravest, why[0].What) < slices.Index(gravest, "drops"):
		return healthSoon
	}
	return healthCable
}
