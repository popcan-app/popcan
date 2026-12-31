package run

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

// The words of a copy between machines are those of the phone.
type (
	Side  = devices.Side
	Carry = devices.Carry
	Dial  = devices.Dial
)

const (
	Give = devices.Give
	Take = devices.Take
)

// Carries is what a Runtime can do beside its contract for a move. One without it answers errors.ErrUnsupported.
type Carries interface {
	// StartCarry makes the container of one side, or finds it, and answers what opens a connection to its socket. The side
	// that takes makes the folder. A placement that is not the newest one here is ErrPlacement.
	StartCarry(ctx context.Context, app string, placement int64, c Carry) (Dial, error)
	// EndCarry of EndsCarry removes the container. One that is not there is no error.
	// Shared folders of Drop that no other app here has are deleted then.
	EndsCarry
}

// EndsCarry is all of it a runtime on another machine has: its sides come up through carry.Opener.
type EndsCarry interface {
	EndCarry(ctx context.Context, app string, placement int64, c Carry) error
}

// Vault is one run on the backups: where they are open for it and with what. The fields are those of wire.Backup.
type Vault struct {
	Run      string
	Password string
	Hint     string
	Tags     []string
	At       time.Time
	// Snapshot is the one Bring reads.
	Snapshot string
	// Dumped refuses to save an app that has folders but no dump, because the machine lost it meanwhile.
	Dumped bool
	// Size is how much Bring needs.
	Size int64
}

func (Vault) String() string   { return "[secret]" }
func (Vault) GoString() string { return "[secret]" }

type Saved struct {
	Snapshot string `json:"snapshot"`
	Files    int64  `json:"files"`
	Size     int64  `json:"size"`
	Unread   int    `json:"unread"`
}

// Copies is what a Runtime can do beside its contract for copies of an app. One without it answers errors.ErrUnsupported.
// What lies beside belongs to a job and is seen by no container of the app.
type Copies interface {
	// Save writes the folders of the app into the backups, running or not. Run Dump first for its databases.
	Save(ctx context.Context, app string, placement int64, v Vault, said func(devices.Fetched)) (Saved, error)
	// Bring fills new folders beside those of the app. What a Bring that was cut left there is replaced.
	Bring(ctx context.Context, app string, placement int64, job string, v Vault, said func(devices.Fetched)) error
	// Swap puts what lies beside in place and what was in place beside. An app that runs is ErrState. back undoes it. Both
	// can be repeated and end in the same state.
	Swap(ctx context.Context, app string, placement int64, job string, back bool) error
	// DropBeside deletes what lies beside for a job.
	DropBeside(ctx context.Context, app string, placement int64, job string) error
}

// Settling is where the files of a copy of the shared folders go: into the folder Into among them, "." for where they were.
// What is there stays, unless Over is set.
type Settling struct {
	Into string `json:"into"`
	Over bool   `json:"over"`
}

// Shares is what a Runtime can do beside Copies for its shared folders. Save, Bring and DropBeside take the name of
// spec.SharedOf for them, with any placement. No app stops for it.
type Shares interface {
	// Settle moves what Bring left beside. It can be repeated.
	Settle(ctx context.Context, name, job string, to Settling) error
}

// BucketAt is where a bucket lies: a folder in that of the hidden app that keeps it. Name is the one of spec.BucketOf.
type BucketAt struct {
	Name      string
	App       string
	Placement int64
	Folder    string
}

// Buckets is what a Runtime can do beside Copies for one bucket of a storage. The storage goes on running. Whoever swaps
// sees to it that nothing writes there meanwhile.
type Buckets interface {
	SaveBucket(ctx context.Context, b BucketAt, v Vault, said func(devices.Fetched)) (Saved, error)
	BringBucket(ctx context.Context, b BucketAt, job string, v Vault, said func(devices.Fetched)) error
	SwapBucket(ctx context.Context, b BucketAt, job string, back bool) error
	// DropBucket needs only the name of b. Without a job it deletes what any of them left beside.
	DropBucket(ctx context.Context, b BucketAt, job string) error
}

func BucketsOf(r Runtime) (Buckets, error) { return part[Buckets](r) }

// OneBucket is a runtime whose Copies are those of one bucket.
func OneBucket(r Runtime, at BucketAt) (Runtime, error) {
	b, err := BucketsOf(r)
	if err != nil {
		return nil, err
	}
	return oneBucket{r, b, at}, nil
}

type oneBucket struct {
	Runtime
	b  Buckets
	at BucketAt
}

func (o oneBucket) Save(ctx context.Context, _ string, _ int64, v Vault, said func(devices.Fetched)) (Saved, error) {
	return o.b.SaveBucket(ctx, o.at, v, said)
}

func (o oneBucket) Bring(ctx context.Context, _ string, _ int64, job string, v Vault, said func(devices.Fetched)) error {
	return o.b.BringBucket(ctx, o.at, job, v, said)
}

func (o oneBucket) Swap(ctx context.Context, _ string, _ int64, job string, back bool) error {
	return o.b.SwapBucket(ctx, o.at, job, back)
}

func (o oneBucket) DropBeside(ctx context.Context, _ string, _ int64, job string) error {
	return o.b.DropBucket(ctx, o.at, job)
}

// Hands is what a Runtime can do beside its contract for an app that takes new files, in the folder Takes of its plan.
type Hands interface {
	// Hand puts a file there under a name that is free, whole or not at all, and answers that name.
	Hand(ctx context.Context, app string, placement int64, name string, size int64, body io.Reader) (string, error)
	// Handed waits until the file is gone from there, at most as long as wait.
	Handed(ctx context.Context, app string, placement int64, name string, wait time.Duration) (gone bool, err error)
}

func HandsOf(r Runtime) (Hands, error) { return part[Hands](r) }

func SharesOf(r Runtime) (Shares, error) { return part[Shares](r) }

// CarriesOf and CopiesOf answer errors.ErrUnsupported for a runtime that has no such part.
func CarriesOf(r Runtime) (Carries, error) { return part[Carries](r) }

func CopiesOf(r Runtime) (Copies, error) { return part[Copies](r) }

func part[T any](r Runtime) (T, error) {
	if x, ok := r.(T); ok {
		return x, nil
	}
	var none T
	return none, errors.ErrUnsupported
}
