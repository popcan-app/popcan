package helper

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	bondFile    = "main.json"
	placedFile  = "placed.json"
	ordersFile  = "orders.json"
	joiningFile = "joining.json"
	heardFile   = "heard.json"
	removedFile = "removed.json"

	// EarlierFile is the bond this machine had as a helper before it became the main server.
	EarlierFile = "earlier.json"

	maxFile = 16 << 20
)

// bond is what a machine keeps of the Popcan it belongs to. The key is a string because a wire.PrivateKey never writes itself down.
type bond struct {
	Key    string      `json:"key"`
	Joined wire.Joined `json:"joined"`
	// Last is where the main machine was reached last, for new addresses that lead nowhere.
	Last wire.Addresses `json:"last"`
	// Former is where it was before that, the newest first: the owner may take the role back there.
	Former []wire.Addresses `json:"former,omitempty"`
}

func (b bond) same(o bond) bool {
	x, err := json.Marshal(b)
	y, oerr := json.Marshal(o)
	return err == nil && oerr == nil && bytes.Equal(x, y)
}

func (b bond) mains() []string {
	out := []string{}
	for _, a := range append([]wire.Addresses{{Panel: b.Joined.Panel}, b.Last}, b.Former...) {
		if a.Panel != "" && len(out) < wire.MaxAddresses && !slices.Contains(out, a.Panel) {
			out = append(out, a.Panel)
		}
	}
	return out
}

func (b bond) check() error {
	if _, err := wire.ParsePrivateKey(b.Key); err != nil {
		return err
	}
	return b.Joined.Check()
}

// placed is the phone that lies here and the highest placement anybody named for it.
type placed struct {
	Phone     string `json:"phone"`
	Placement int64  `json:"placement"`
}

var errBroken = errors.New("helper: a file of this machine cannot be read")

type files string

func (f files) read(name string, into any) error {
	file, err := os.Open(filepath.Join(string(f), name))
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	b, err := io.ReadAll(io.LimitReader(file, maxFile))
	if err != nil {
		return err
	}
	if json.Unmarshal(b, into) != nil {
		return errBroken
	}
	return nil
}

func (f files) when(name string) (time.Time, error) {
	i, err := os.Stat(filepath.Join(string(f), name))
	if err != nil {
		return time.Time{}, err
	}
	return i.ModTime(), nil
}

func (f files) write(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return f.put(name, b)
}

// put is on the disk when it returns, whole or not at all.
func (f files) put(name string, b []byte) error {
	dir := string(f)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func (f files) remove(names ...string) error {
	var errs []error
	for _, n := range names {
		if err := os.Remove(filepath.Join(string(f), n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
