package handover

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const originSetting = "server.origin"

// ofHelper are the files of a machine that helps, which the main one has not.
var ofHelper = []string{"placed.json", "orders.json", "heard.json", "removed.json", "joining.json"}

// CameFile is there from the moment Popcan came to this machine in a move until its backups here are known anew.
func CameFile(dir string) string { return filepath.Join(dir, "came-here.json") }

type swap struct {
	Names []string `json:"names"`
}

// Place puts the data that came in its place and makes this machine the main one. Cut off anywhere, it goes on the next
// time. When the data cannot be used nothing was moved yet, and the machine is role.Waits again with a code.
func Place(ctx context.Context, data, dir, wishes string, now time.Time) error {
	return place(ctx, data, dir, wishes, now, func(string) {})
}

func place(ctx context.Context, data, dir, wishes string, now time.Time, hook func(point string)) error {
	r, err := role.Read(dir)
	if err != nil || r.State != role.Begun {
		return errors.Join(err, role.Next(r.State, role.Main, false))
	}
	var a wire.MainBegins
	if err := readNote(filepath.Join(dir, beginFile), &a); err != nil {
		return err
	}
	coming, gone := filepath.Join(data, Coming), filepath.Join(data, Gone)
	if _, err := os.Stat(coming); err == nil {
		var s swap
		err := readNote(filepath.Join(dir, swapFile), &s)
		if errors.Is(err, os.ErrNotExist) {
			if err := turned(ctx, dir, coming, a, r); err != nil {
				if ctx.Err() != nil {
					return err
				}
				return spoiled(data, dir, r, now)
			}
			hook("turned")
			top, err := os.ReadDir(coming)
			if err != nil {
				return err
			}
			for _, e := range top {
				if goes(e.Name()) && !strings.HasPrefix(e.Name(), partFile) {
					s.Names = append(s.Names, e.Name())
				}
			}
			if err := writeNote(filepath.Join(dir, swapFile), s); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err := swapped(data, coming, gone, s.Names, hook); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else if _, err := os.Stat(filepath.Join(dir, swapFile)); errors.Is(err, os.ErrNotExist) {
		// Nothing was moved and the copy is gone. What lies in its place may be of an earlier time as the main server.
		return spoiled(data, dir, r, now)
	} else if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(data, database)); err != nil {
		return err
	}
	if err := writeNote(filepath.Join(dir, "term.json"), a.Term); err != nil {
		return err
	}
	if err := writeNote(CameFile(dir), swap{}); err != nil {
		return err
	}
	hook("term")
	if err := errors.Join(keepBond(dir), drop(dir, ofHelper...), drop(wishes, "image"), settle(dir)); err != nil {
		return err
	}
	hook("main")
	return role.Change(dir, role.Role{}, false, now)
}

// spoiled keeps the copy until the role is on the disk.
func spoiled(data, dir string, r role.Role, now time.Time) error {
	if err := role.Change(dir, role.Role{State: role.Waits, Job: r.Job, Code: codeData}, false, now); err != nil {
		return err
	}
	return drop(data, Coming)
}

func swapped(data, coming, gone string, names []string, hook func(string)) error {
	if err := os.MkdirAll(gone, 0o700); err != nil {
		return err
	}
	top, err := os.ReadDir(data)
	if err != nil {
		return err
	}
	for _, e := range top {
		if (goes(e.Name()) || e.Name() == database+"-shm") && !slices.Contains(names, e.Name()) {
			if err := os.Rename(filepath.Join(data, e.Name()), filepath.Join(gone, e.Name())); err != nil {
				return err
			}
		}
	}
	for _, name := range names {
		from, to := filepath.Join(coming, name), filepath.Join(data, name)
		if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if _, err := os.Lstat(to); err == nil {
			if err := os.Rename(to, filepath.Join(gone, name)); err != nil {
				return err
			}
		}
		hook("away " + name)
		if err := os.Rename(from, to); err != nil {
			return err
		}
		hook("in " + name)
	}
	if err := errors.Join(settle(gone), settle(coming), settle(data)); err != nil {
		return err
	}
	return errors.Join(os.RemoveAll(coming), settle(data))
}

// turned changes the rows in the copy, before anything of this machine is touched.
func turned(ctx context.Context, dir, coming string, a wire.MainBegins, r role.Role) error {
	var b bond
	if err := readNote(filepath.Join(dir, "main.json"), &b); err != nil {
		return err
	}
	var c came
	if err := readNote(filepath.Join(dir, cameFile), &c); err != nil {
		return err
	}
	st, err := store.Open(ctx, filepath.Join(coming, database))
	if err != nil {
		return err
	}
	err = inRows(ctx, st, a, r, b, c.Found.Panel)
	// The end of the last connection takes the log into the file.
	if err = errors.Join(err, st.Close()); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(coming, database), os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(flush(f), f.Close(), settle(coming))
}

func inRows(ctx context.Context, st *store.Store, a wire.MainBegins, r role.Role, b bond, panel string) error {
	name := ""
	if row, err := st.Q.MachineGet(ctx, a.Was); err == nil {
		name = row.Name
	}
	t := Turned{Was: a.Was, To: b.Joined.Machine, Key: a.Key, Main: b.Joined.Main, Address: a.Address.String(), Name: name, Since: time.Unix(r.Since, 0)}
	t.ClearAt = t.Since
	if a.Keep {
		t.ClearAt = t.Since.Add(KeepsFor)
	}
	if err := Turn(ctx, st, t); err != nil {
		return err
	}
	job, err := st.Q.ServerJobGet(ctx, a.Job)
	if err != nil {
		return err
	}
	var d Data
	if err := json.Unmarshal([]byte(job.Data), &d); err != nil {
		return err
	}
	d.Term, d.Sum = a.Term, a.Sum
	if d.Panel == "" {
		d.Panel = panel
	}
	text, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if n, err := st.Q.ServerJobStep(ctx, db.ServerJobStepParams{Step: string(machines.MainFollows), Data: string(text), ID: a.Job}); err != nil || n != 1 {
		return errors.Join(err, notOne(n))
	}
	origin, err := st.Q.GetSetting(ctx, originSetting)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// A name goes along with its record or its tunnel. A bare address is that of the old machine.
	if !bare(origin) {
		return nil
	}
	if panel == "" {
		return st.Q.DeleteSetting(ctx, originSetting)
	}
	return st.Q.PutSetting(ctx, db.PutSettingParams{Key: originSetting, Value: panel, UpdatedAt: t.Since.Unix()})
}

func bare(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	_, err = netip.ParseAddr(u.Hostname())
	return err == nil
}

// Tidied removes what a move left on the new main server once that runs.
func tidied(data, dir string) error {
	return errors.Join(drop(data, Gone, Coming), drop(dir, cameFile, beginFile, swapFile))
}
