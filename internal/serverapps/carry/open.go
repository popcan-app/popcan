package carry

import (
	"context"
	"strconv"
)

// Slot is one placement of an app or of the phone. Machine is empty for the main one.
type Slot struct {
	Machine   string `json:"machine"`
	Placement int64  `json:"placement"`
	// Seat is the disk of the app there, empty for the main one.
	Seat string `json:"seat,omitempty"`
}

// Job is one copy between two machines. App is empty for the phone.
type Job struct {
	ID  string
	App string
	From,
	To Slot
	// Deep are the folders with databases of the phone, whose contents Compare compares too.
	Deep []string
	// Over says that the other side has the folder from before: Warm then compares also what is in the files.
	Over bool
	// Parts are the folders of an app, in the order of run.Parts.
	Parts []Part
}

type Part struct {
	// Deep are the folders with databases in it.
	Deep []string
	// Shared is a folder other apps may have used at the other side, Made how many names a new one has there.
	Shared bool
	Made   int64
}

// PartOf names one folder of a job to a Hub.
func PartOf(job string, part int) string { return job + "." + strconv.Itoa(part) }

// Carrying is a copy with both sides open. Every call can be repeated, also by another Carrying of the same job.
type Carrying interface {
	Sizes(ctx context.Context) (from, to Size, err error)
	// Warm copies while the folder is in use. The caller gives it 24 hours and writes down from.Now before the first one.
	Warm(ctx context.Context) error
	// Last copies the rest of a folder nothing uses any more. The caller gives it 30 minutes. since is what was written down
	// before the first Warm, and 0 when the other side had a folder before and the job does not say Over.
	Last(ctx context.Context, since int64) (Report, error)
	// Compare is ErrDiffers when the two sides are not the same: contents in Job.Deep, elsewhere number, size and times.
	Compare(ctx context.Context) (Report, error)
	// Moved is how many bytes went over since it was opened.
	Moved() int64
	// Close ends the connections and leaves the containers, so that a job can be taken up again.
	Close() error
}

// Opener brings both sides of a job up.
type Opener interface {
	Open(ctx context.Context, j Job) (Carrying, error)
	// End removes the containers of a job at both sides, those of a job that is not known too.
	End(ctx context.Context, j Job) error
}
