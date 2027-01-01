package places

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/ids"
)

// maxServers is how many servers of one place are looked at.
const maxServers = 50

var (
	serverForm = regexp.MustCompile(`^popcan-([a-z2-7]{8})$`)
	aboutForm  = regexp.MustCompile(`^([a-z0-9]+(-[a-z2-7]{4})?|app-[a-z0-9-]{1,46})$`)
)

// Left is what one server left in a place. Its Place leads to the areas and is in no list.
type Left struct {
	Place  Place
	Things []string
}

// Browse asks a place that is in no list for the folders of every Popcan that backed up there. It writes nothing.
func (b *Book) Browse(ctx context.Context, in Place) ([]Left, error) {
	in, err := b.typed(in)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, b.most(in), ErrSlow)
	defer cancel()
	if err := b.knock(ctx, in); err != nil {
		return nil, trouble(ctx, StepReach, err)
	}
	dirs, done, err := b.lister(ctx, in)
	if err != nil {
		return nil, trouble(ctx, StepReach, err)
	}
	defer done()
	return left(ctx, in, dirs)
}

// Usable checks what was typed for Browse and asks nobody.
func (b *Book) Usable(in Place) error {
	_, err := b.typed(in)
	return err
}

func (b *Book) typed(in Place) (Place, error) {
	in.ID, in.Server, in.ByKey = ids.New(""), "", false
	if err := in.tidy(); err != nil {
		return in, err
	}
	return in, errors.Join(in.secrets(), in.allowed(b.o.Allow))
}

// Things are the areas in the folder of a place somebody else wrote to.
func (b *Book) Things(ctx context.Context, p Place) ([]string, error) {
	dirs, done, err := b.lister(ctx, p)
	if err != nil {
		return nil, err
	}
	defer done()
	return things(ctx, p, dirs)
}

type listing func(ctx context.Context, folder string) ([]string, error)

func (b *Book) lister(ctx context.Context, p Place) (listing, func(), error) {
	switch p.Kind {
	case KindDisk:
		base, err := b.base(ctx, p)
		if err != nil {
			return nil, nil, err
		}
		return func(_ context.Context, folder string) ([]string, error) { return listDisk(base, folder) }, func() {}, nil
	case KindSFTP:
		return b.listSFTP(ctx, p)
	case KindS3:
		return b.listS3(p), func() {}, nil
	}
	if p.Kind.Door() {
		return func(ctx context.Context, folder string) ([]string, error) { return b.o.Doors.Folders(ctx, p, folder) }, func() {}, nil
	}
	return nil, nil, wrong("kind")
}

func left(ctx context.Context, in Place, dirs listing) ([]Left, error) {
	names, err := dirs(ctx, in.Folder)
	if err != nil {
		return nil, trouble(ctx, StepOpen, err)
	}
	var out []Left
	for _, name := range names {
		m := serverForm.FindStringSubmatch(name)
		if m == nil || len(out) == maxServers {
			continue
		}
		p := in
		p.Server, p.ID = m[1], ids.New("")
		found, err := things(ctx, p, dirs)
		if err != nil {
			return nil, trouble(ctx, StepOpen, err)
		}
		if len(found) > 0 {
			out = append(out, Left{p, found})
		}
	}
	return out, nil
}

func things(ctx context.Context, p Place, dirs listing) ([]string, error) {
	names, err := dirs(ctx, join(p.Folder, prefix+p.Server))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		if aboutForm.MatchString(n) && thingForm.MatchString(n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

func join(folder, name string) string {
	if folder == "" {
		return name
	}
	return strings.TrimSuffix(folder, "/") + "/" + name
}

func listDisk(base, folder string) ([]string, error) {
	files, err := os.ReadDir(filepath.Join(base, filepath.FromSlash(folder)))
	if err != nil {
		return nil, refused(err)
	}
	var out []string
	for _, f := range files {
		if f.IsDir() {
			out = append(out, f.Name())
		}
	}
	return out, nil
}

// reader is the way to the areas of a place that was only looked at. The marker of a disk names the place the other
// server knew, so it is taken over from there.
func (b *Book) reader(ctx context.Context, p Place) Place {
	if p.Kind != KindDisk {
		return p
	}
	base, err := b.base(ctx, p)
	if err != nil {
		return p
	}
	raw, err := readSmall(filepath.Join(base, prefix+p.Server, marker), maxMarker)
	if id := strings.TrimSpace(string(raw)); err == nil && ids.Valid(id, "") {
		p.ID = id
	}
	return p
}

// AreaLeft is the area of a thing another server left.
func (b *Book) AreaLeft(ctx context.Context, p Place, thing string, key engine.Secret) (engine.Area, error) {
	a, err := b.Area(ctx, b.reader(ctx, p), thing, key, "")
	a.Name = thing + "-" + p.ID
	return a, err
}
