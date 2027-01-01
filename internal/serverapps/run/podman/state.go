package podman

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// record is what this machine knows of an app. It outlives Remove, for the placement.
type record struct {
	Placement int64 `json:"placement"`
	Removed   bool  `json:"removed"`
	// Empty says that a removal took the data too, Before that the app is from before this machine joined.
	Empty  bool `json:"empty,omitempty"`
	Before bool `json:"before,omitempty"`
	// Seat is the disk of the folders, empty for the main one.
	Seat string `json:"seat,omitempty"`
	// Laid is the placement whose folders were made on a further disk, so they have to be there from then on.
	Laid int64 `json:"laid,omitempty"`
	// Next is the plan prepared last, Runs the one started last. A mark also tells other secrets for the same plan.
	Next     string `json:"next"`
	NextMark string `json:"nextMark"`
	Runs     string `json:"runs"`
	RunsMark string `json:"runsMark"`
	Wanted   bool   `json:"wanted"`
	// GaveUp is the code of an end the runtime decided itself.
	GaveUp Code      `json:"gaveUp"`
	Until  time.Time `json:"until"`
	Since  time.Time `json:"since"`
	// Done names the services, with a space between, that ended by themselves with nothing left to do. A stop of the
	// machine, of Popcan or of the part leaves the same exit code behind and is not written here.
	Done string `json:"done,omitempty"`
	// Lost names those that ended too often, while the app goes on without them.
	Lost string `json:"lost,omitempty"`
	// Address is where the page opened when the app was prepared last, Host the inner host it takes instead.
	Address string `json:"address,omitempty"`
	Host    string `json:"host,omitempty"`
	// Memory is the room the app has, for when its plan cannot be read.
	Memory int64 `json:"memory,omitempty"`
	// Volumes names, with a space between, the nameless volumes with data that containers of the app left behind, the
	// newest last. Behind = stands the folder of the place each was mounted at.
	Volumes string `json:"volumes,omitempty"`
}

func (x record) done(service string) bool {
	return slices.Contains(strings.Fields(x.Done), service)
}

func (x record) lost(service string) bool {
	return slices.Contains(strings.Fields(x.Lost), service)
}

// idle says that the app does nothing for anybody: every service is done, or those of its pages.
func (x record) idle(p spec.Plan) bool {
	shown := slices.ContainsFunc(p.Webs(), func(w spec.Web) bool { return !x.done(w.Service) })
	return p.Web != nil && !shown || !slices.ContainsFunc(p.Services, func(s spec.Service) bool { return !x.done(s.Name) })
}

func (x *record) setDone(service string, done bool) { x.Done = with(x.Done, service, done) }
func (x *record) setLost(service string)            { x.Lost = with(x.Lost, service, true) }

func with(list, service string, in bool) string {
	names := slices.DeleteFunc(strings.Fields(list), func(n string) bool { return n == service })
	if in {
		names = append(names, service)
	}
	return strings.Join(names, " ")
}

type kept struct {
	// Owner is what the machine was called by the Popcan these apps belong to.
	Owner string `json:"owner,omitempty"`
	// Broken says that an earlier list could not be read, so apps may be here that nobody knows.
	Broken bool `json:"broken,omitempty"`
	// Salt keeps the marks from telling anything about a secret.
	Salt string            `json:"salt"`
	Apps map[string]record `json:"apps"`
}

// files keeps apps.json and the plans, with references where secrets belong.
type files struct{ dir string }

func (f files) load() (kept, error) {
	k := kept{Apps: map[string]record{}}
	b, err := os.ReadFile(filepath.Join(f.dir, "apps.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return k, nil
	}
	if err != nil {
		return k, err
	}
	if json.Unmarshal(b, &k) != nil {
		at := filepath.Join(f.dir, "apps.json")
		if err := os.Rename(at, at+".broken"); err != nil {
			return k, err
		}
		k = kept{Apps: map[string]record{}, Broken: true}
		return k, f.save(k)
	}
	if k.Apps == nil {
		k.Apps = map[string]record{}
	}
	return k, nil
}

// Adopt gives the apps in a machine's folder to the Popcan that calls it by this name now, and they go on: the main
// machine becomes one that helps. No Runtime may be open meanwhile.
func Adopt(dir, machine string) error {
	f := files{dir}
	k, err := f.load()
	if err != nil || k.Owner == machine {
		return err
	}
	k.Owner = machine
	return f.save(k)
}

func (f files) save(k kept) error {
	b, err := json.MarshalIndent(k, "", "\t")
	if err != nil {
		return err
	}
	return f.write("apps.json", b)
}

func (f files) write(name string, b []byte) error {
	at := filepath.Join(f.dir, name)
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(at), ".new-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(t.Name()) }()
	if _, err = t.Write(b); err == nil {
		err = t.Sync()
	}
	if err = errors.Join(err, t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), at)
}

// plan has the folders this machine gave the places of the images too, raw is what came from the main machine.
func (f files) plan(app, hash string) (spec.Plan, error) {
	p, err := f.raw(app, hash)
	if err != nil {
		return p, err
	}
	b, err := os.ReadFile(filepath.Join(f.dir, "apps", app, hash+keptEnd))
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	places := map[string][]string{}
	if err == nil && json.Unmarshal(b, &places) != nil {
		err = spec.ErrPlan
	}
	return p.Keeping(places), err
}

const keptEnd = ".kept.json"

func (f files) raw(app, hash string) (spec.Plan, error) {
	b, err := os.ReadFile(filepath.Join(f.dir, "apps", app, hash+".json"))
	if err != nil {
		return spec.Plan{}, err
	}
	p, err := spec.Decode(b)
	if err == nil && p.App != app {
		err = spec.ErrPlan
	}
	return p, err
}

func (f files) putPlan(p spec.Plan, hash string, kept map[string][]string) error {
	b, err := spec.Encode(p)
	if err != nil {
		return err
	}
	at := filepath.Join("apps", p.App, hash+keptEnd)
	if len(kept) == 0 {
		err = os.RemoveAll(filepath.Join(f.dir, at))
	} else if k, bad := json.Marshal(kept); bad != nil {
		err = bad
	} else {
		err = f.write(at, k)
	}
	if err != nil {
		return err
	}
	return f.write(filepath.Join("apps", p.App, hash+".json"), b)
}

// erase forgets every app and every plan.
func (f files) erase(k kept) error {
	return errors.Join(f.save(k), os.RemoveAll(filepath.Join(f.dir, "apps")), os.RemoveAll(filepath.Join(f.dir, ownStore)))
}

// keepPlans removes every plan of the app but these.
func (f files) keepPlans(app string, hashes ...string) {
	dir := filepath.Join(f.dir, "apps", app)
	list, _ := os.ReadDir(dir)
	left := 0
	for _, e := range list {
		keep := false
		for _, h := range hashes {
			keep = keep || h != "" && (e.Name() == h+".json" || e.Name() == h+keptEnd)
		}
		if keep {
			left++
		} else {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	if left == 0 {
		_ = os.Remove(dir)
	}
}
