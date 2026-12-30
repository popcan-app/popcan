package places

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/ids"
)

// Step is how far the test of a place came.
type Step string

const (
	StepReach Step = "reach"
	// StepMake is the first writing, StepOpen reads what is there with the key.
	StepMake  Step = "make"
	StepOpen  Step = "open"
	StepWrite Step = "write"
	StepClean Step = "clean"
)

const (
	tryLimit  = time.Minute
	cloudWait = 2
	probeName = "popcan-test"
)

var (
	// ErrSlow is a place that did not finish the test in time.
	ErrSlow = errors.New("places: the place took too long to answer")
	// ErrTaken is an area another server writes to since it took the place over.
	ErrTaken = errors.New("places: another server writes to these backups now")
)

// Trouble is a test that failed: at which step, and one of the errors of this package or of engine.
type Trouble struct {
	Step Step
	Err  error
}

func (t *Trouble) Error() string {
	return "places: test failed at " + string(t.Step) + ": " + t.Err.Error()
}

func (t *Trouble) Unwrap() error { return t.Err }

type Trial struct {
	// Thing is the area the test makes or opens; it stays for the backups.
	Thing string
	Key   engine.Secret
	// Like is an area on this server the new one shall share data with in copies.
	Like *engine.Area
}

type Tried struct {
	// Hint is the id of the key in the area.
	Hint string
	Made bool
	// KeepsAll is a place that lets nothing be removed.
	KeepsAll bool
}

// Try asks a place for all a backup needs: to be reached, written, read and cleaned.
func (b *Book) Try(ctx context.Context, e engine.Engine, p Place, t Trial) (Tried, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, b.most(p), ErrSlow)
	defer cancel()
	if err := b.knock(ctx, p); err != nil {
		return Tried{}, trouble(ctx, StepReach, err)
	}
	a, err := b.Area(ctx, p, t.Thing, t.Key, "")
	if err != nil {
		return Tried{}, trouble(ctx, StepReach, err)
	}
	got, err := prove(ctx, e, a, t.Like)
	if errors.Is(err, engine.ErrLocked) && b.owns(ctx, e, p, a) && e.Unlock(ctx, a) == nil {
		return prove(ctx, e, a, t.Like)
	}
	return got, err
}

// most is how long a place may take for a test: a cloud answers each of its many small questions slowly.
func (b *Book) most(p Place) time.Duration {
	if p.Kind.Cloud() {
		return cloudWait * b.limit
	}
	return b.limit
}

// owns says that a lock in an area is one this server left behind: it alone writes there, and the caller has the turn of
// the place, so nothing of its own runs. Whoever works beside it says so in the area first, see Hold.
func (b *Book) owns(ctx context.Context, e engine.Engine, p Place, a engine.Area) bool {
	self, err := b.self()
	if err != nil {
		return false
	}
	_, last, err := writerOf(ctx, e, a)
	return err == nil && (last == self.Writer || last == "" && p.Server == self.Server)
}

func trouble(ctx context.Context, s Step, err error) error {
	if errors.Is(context.Cause(ctx), ErrSlow) {
		err = ErrSlow
	}
	return &Trouble{s, err}
}

func prove(ctx context.Context, e engine.Engine, a engine.Area, like *engine.Area) (Tried, error) {
	err := e.Init(ctx, a, like)
	out := Tried{Made: err == nil}
	if err != nil && !errors.Is(err, engine.ErrExists) {
		return Tried{}, trouble(ctx, StepMake, err)
	}
	keys, err := e.Keys(ctx, a)
	if err != nil {
		return Tried{}, trouble(ctx, StepOpen, err)
	}
	for _, k := range keys {
		if k.Current {
			out.Hint = k.ID
		}
	}
	if out.Hint == "" {
		return Tried{}, trouble(ctx, StepOpen, engine.ErrKey)
	}
	a.Hint = out.Hint
	for _, k := range keys {
		if k.Name != probeName || k.Current {
			continue
		}
		if err := e.RemoveKey(ctx, a, k.ID); errors.Is(err, engine.ErrRefused) {
			out.KeepsAll = true
			return out, nil
		} else if err != nil {
			return Tried{}, trouble(ctx, StepClean, err)
		}
	}
	id, err := e.AddKey(ctx, a, nobody(), probeName)
	if err != nil {
		return Tried{}, trouble(ctx, StepWrite, err)
	}
	if err := e.RemoveKey(ctx, a, id); errors.Is(err, engine.ErrRefused) {
		out.KeepsAll = true
	} else if err != nil {
		return Tried{}, trouble(ctx, StepClean, err)
	}
	return out, nil
}

// nobody is a key that is forgotten at once: only its place in the area's list matters.
func nobody() engine.Secret { return engine.NewSecret(ids.New("") + ids.New("")) }

const lastWriter = 999_999_999

var writerForm = regexp.MustCompile(`^popcan-writer-([0-9]{1,9})-([a-z2-7]{16})$`)

// Hold makes sure that this server is the one that writes to an area, before each piece of work that does. The last
// server that took the area over is; where none did, this one becomes it.
func (b *Book) Hold(ctx context.Context, e engine.Engine, a engine.Area) error {
	if b.local(a) {
		return nil
	}
	self, err := b.self()
	if err != nil {
		return err
	}
	me := self.Writer
	_, last, err := writerOf(ctx, e, a)
	if err != nil {
		return err
	}
	switch last {
	case me:
		return nil
	case "":
		return b.claim(ctx, e, a, 1, me)
	}
	return ErrTaken
}

// Off is what the owner said about the server that wrote to an area before.
type Off int

const (
	// OffUnsaid leaves every lock of another server alone.
	OffUnsaid Off = iota
	// OffLost is that the server the backup is of is off, so nothing it locked is in use.
	OffLost
	// OffAll says the same of whichever server wrote there last.
	OffAll
)

// Take makes this server the writer of an area of another one, which finds ErrTaken from then on. It answers the id of the
// key that opens it. A lock there goes only when off covers the last writer.
func (b *Book) Take(ctx context.Context, e engine.Engine, p Place, a engine.Area, off Off) (hint string, err error) {
	keys, err := e.Keys(ctx, a)
	if err != nil {
		return "", err
	}
	for _, k := range keys {
		if k.Current {
			hint = k.ID
		}
	}
	if b.local(a) {
		return hint, nil
	}
	self, err := b.self()
	if err != nil {
		return "", err
	}
	n, last := writerIn(keys)
	if last == self.Writer {
		return hint, nil
	}
	if n == lastWriter {
		return "", ErrTaken
	}
	err = b.claim(ctx, e, a, n+1, self.Writer)
	if errors.Is(err, engine.ErrLocked) && (off == OffAll || off == OffLost && b.lost(p, last)) {
		if err = e.Unlock(ctx, a); err == nil {
			err = b.claim(ctx, e, a, n+1, self.Writer)
		}
	}
	return hint, err
}

// lost says that the last writer of an area is the server the suggestions are of.
func (b *Book) lost(p Place, last string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.found.Writer != "" && (last == b.found.Writer || last == "" && p.Server == b.found.Server)
}

// local is an area no other server reaches. It stays usable when the list of places is damaged.
func (b *Book) local(a engine.Area) bool {
	return a.Reach.Folder != "" && filepath.Dir(a.Reach.Folder) == filepath.Clean(b.o.Areas)
}

func (b *Book) claim(ctx context.Context, e engine.Engine, a engine.Area, n int, me string) error {
	_, err := e.AddKey(ctx, a, nobody(), "popcan-writer-"+strconv.Itoa(n)+"-"+me)
	return err
}

// writerOf answers the same to every server, also when two took the area at once.
func writerOf(ctx context.Context, e engine.Engine, a engine.Area) (n int, id string, err error) {
	keys, err := e.Keys(ctx, a)
	if err != nil {
		return 0, "", err
	}
	n, id = writerIn(keys)
	return n, id, nil
}

func writerIn(keys []engine.Key) (n int, id string) {
	for _, k := range keys {
		m := writerForm.FindStringSubmatch(k.Name)
		if m == nil {
			continue
		}
		if at, _ := strconv.Atoi(m[1]); at > n || at == n && m[2] > id {
			n, id = at, m[2]
		}
	}
	return n, id
}

func refused(err error) error {
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return engine.ErrNoSpace
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		return engine.ErrRefused
	}
	return engine.ErrPlaceGone
}
