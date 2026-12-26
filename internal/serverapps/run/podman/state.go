package podman

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// record is what this machine knows of an app. It outlives Remove, for the placement.
type record struct {
	Placement int64 `json:"placement"`
	Removed   bool  `json:"removed"`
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
}

type kept struct {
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
	if err := json.Unmarshal(b, &k); err != nil {
		return k, err
	}
	if k.Apps == nil {
		k.Apps = map[string]record{}
	}
	return k, nil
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

func (f files) plan(app, hash string) (spec.Plan, error) {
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

func (f files) putPlan(p spec.Plan, hash string) error {
	b, err := spec.Encode(p)
	if err != nil {
		return err
	}
	return f.write(filepath.Join("apps", p.App, hash+".json"), b)
}

// erase forgets every app and every plan.
func (f files) erase(k kept) error {
	return errors.Join(f.save(k), os.RemoveAll(filepath.Join(f.dir, "apps")))
}

// keepPlans removes every plan of the app but these.
func (f files) keepPlans(app string, hashes ...string) {
	dir := filepath.Join(f.dir, "apps", app)
	list, _ := os.ReadDir(dir)
	left := 0
	for _, e := range list {
		keep := false
		for _, h := range hashes {
			keep = keep || h != "" && strings.TrimSuffix(e.Name(), ".json") == h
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
