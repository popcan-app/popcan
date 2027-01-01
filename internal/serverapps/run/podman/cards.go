package podman

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"syscall"

	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	cardFormat = 1
	maxCard    = 64 << 10
	// cardHere says that the folders on this disk are those the app uses.
	cardHere = "here"
)

// card is a small file beside the folders of an app on a further disk. It tells what lies there when the main disk is gone,
// and that the folders are still there when the disk was away.
type card struct {
	Format    int    `json:"format"`
	Popcan    string `json:"popcan,omitempty"`
	Kind      string `json:"kind"`
	App       string `json:"app"`
	Title     string `json:"title,omitempty"`
	Placement int64  `json:"placement"`
	Plan      string `json:"plan"`
	State     string `json:"state"`
	At        int64  `json:"at"`
}

func cardName(app string) string { return "cards/app." + app + ".json" }

func readCard(root *os.Root, app string) (card, error) {
	var c card
	f, err := root.OpenFile(cardName(app), os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return c, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxCard))
	if err != nil {
		return c, err
	}
	if json.Unmarshal(b, &c) != nil || c.Format != cardFormat || c.App != app {
		return card{}, fs.ErrNotExist
	}
	return c, nil
}

func (r *Runtime) cardErr(seat string, err error) error {
	if err == nil {
		return nil
	}
	r.log.Warn("the note of a server app on its disk could not be read or written", "err", err)
	switch {
	case errors.Is(err, syscall.ENOSPC):
		return run.ErrDisk
	case errors.Is(err, syscall.EROFS), errors.Is(err, syscall.EIO):
		return run.ErrAway
	}
	return r.unlessAway(seat, run.ErrHost)
}

// putCard writes the card of an app, whole or not at all. The main disk has none.
func (r *Runtime) putCard(g ground, p spec.Plan, hash string, placement int64) error {
	if g.seat == "" {
		return nil
	}
	return r.cardErr(g.seat, r.writeCard(g, p, hash, placement))
}

func (r *Runtime) writeCard(g ground, p spec.Plan, hash string, placement int64) error {
	root, err := os.OpenRoot(g.disk.Folder)
	if err != nil {
		return err
	}
	defer root.Close()
	c := card{Format: cardFormat, Kind: "app", App: p.App, Title: p.Title, Placement: placement, Plan: hash, State: cardHere}
	if r.c.Popcan != nil {
		c.Popcan = r.c.Popcan()
	}
	was, err := readCard(root, p.App)
	if c.At = was.At; err == nil && was == c {
		return nil
	}
	c.At = r.c.Now().Unix()
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	name := cardName(p.App)
	next := name + ".new"
	if err := root.Remove(next); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(next, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := root.Rename(next, name); err != nil {
		return err
	}
	dir, err := root.Open("cards")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// lies refuses an app whose folders are no longer on its disk, as when somebody emptied it in another computer. Without that
// it would begin empty.
func (r *Runtime) lies(g ground, app string, placement int64) error {
	if g.seat == "" {
		return nil
	}
	root, err := os.OpenRoot(g.disk.Folder)
	if err != nil {
		return r.cardErr(g.seat, err)
	}
	defer root.Close()
	c, err := readCard(root, app)
	if errors.Is(err, fs.ErrNotExist) || err == nil && (c.Placement != placement || c.State != cardHere) {
		return r.unlessAway(g.seat, run.ErrFolder)
	}
	return r.cardErr(g.seat, err)
}

// still asks for the folders of the app too, for a plan that has any. Making them anew would hide that they are gone.
func (r *Runtime) still(ctx context.Context, g ground, p spec.Plan, placement int64) error {
	if err := r.lies(g, p.App, placement); err != nil || g.seat == "" || !slices.ContainsFunc(p.Folders, func(f spec.Folder) bool { return f.Kind == spec.Own }) {
		return err
	}
	got, err := r.work(ctx, g, folders.Job{There: []string{p.App}}, nil, nil)
	if err == nil && len(got.Names) == 0 {
		err = run.ErrFolder
	}
	return err
}

func (r *Runtime) dropCard(g ground, app string) error {
	if g.seat == "" {
		return nil
	}
	root, err := os.OpenRoot(g.disk.Folder)
	if err != nil {
		return r.cardErr(g.seat, err)
	}
	defer root.Close()
	if err = root.Remove(cardName(app)); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return r.cardErr(g.seat, err)
}
