package phonefit

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (m made) all() map[string]string {
	m.t.Helper()
	out := map[string]string{}
	if err := filepath.WalkDir(m.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(m.dir, p)
		out[name] = string(m.read(name))
		return err
	}); err != nil {
		m.t.Fatal(err)
	}
	return out
}

func copied(t *testing.T, from made) made {
	t.Helper()
	to := made{t, t.TempDir()}
	if err := os.CopyFS(to.dir, os.DirFS(from.dir)); err != nil {
		t.Fatal(err)
	}
	return to
}

func TestAnAppGetsTheFileBackItHadHere(t *testing.T) {
	here, kept := phone(t), t.TempDir()
	want := here.read("app/~~x==/org.swap/base.apk")
	split := here.read("app/~~x==/org.swap/split_config.x86_64.apk")
	if r := Run(here.dir, kept, Job{Arch: "amd64", Save: true, Kept: []string{"org.swap", "org.gone"}}); r.Fault() != nil || r.Changed {
		t.Fatalf("%+v", r)
	}
	away := phone(t)
	file := apk(t, "lib/arm64-v8a/libb.so")
	away.put(dropDir+"/"+sum(file)+".apk", file)
	if r := Run(away.dir, "", Job{Arch: "arm64", Swaps: []Swap{{"org.swap", 12, sum(file)}}}); r.Fault() != nil {
		t.Fatalf("%+v", r)
	}
	if r := Run(copied(t, away).dir, "", Job{Arch: "amd64"}); r.Fault() != nil || fates(r)["org.swap"] != Off {
		t.Fatalf("without the files: %+v", r)
	}
	back := copied(t, away)
	job := Job{Arch: "amd64", Kept: []string{"org.swap", "org.grey"}}
	r := Run(back.dir, kept, job)
	if r.Fault() != nil || fates(r)["org.swap"] != Swapped || fates(r)["org.grey"] != Runs {
		t.Fatalf("%+v", r)
	}
	if !bytes.Equal(back.read("app/~~x==/org.swap/base.apk"), want) || !bytes.Equal(back.read("app/~~x==/org.swap/split_config.x86_64.apk"), split) || back.enabled()["org.swap"] != 0 {
		t.Fatal("the app is not as it was", back.enabled())
	}

	for name, spoil := range map[string]func(string, made){
		"an older one": func(dir string, _ made) { swapText(t, dir, `"code":12`, `"code":11`) },
		"another signature": func(dir string, _ made) {
			swapText(t, dir, sum([]byte("certificate")), sum([]byte("other")))
		},
		"a name that leads out": func(dir string, _ made) { swapText(t, dir, `"base.apk"`, `"../base.apk"`) },
		"no list":               func(dir string, _ made) { _ = os.Remove(filepath.Join(dir, keptList)) },
	} {
		dir, m := t.TempDir(), copied(t, away)
		if err := os.CopyFS(dir, os.DirFS(kept)); err != nil {
			t.Fatal(err)
		}
		spoil(dir, m)
		if r := Run(m.dir, dir, job); r.Fault() != nil || fates(r)["org.swap"] != Off || !bytes.Equal(m.read("app/~~x==/org.swap/base.apk"), file) {
			t.Errorf("%s: %+v", name, r)
		}
	}
	bad := t.TempDir()
	if err := os.CopyFS(bad, os.DirFS(kept)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, keptName(0, 0)), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := copied(t, away)
	if r := Run(m.dir, bad, job); r.Fault() == nil || !bytes.Equal(m.read("app/~~x==/org.swap/base.apk"), file) {
		t.Fatalf("a damaged file: %+v", r)
	}
}

func swapText(t *testing.T, dir, from, to string) {
	t.Helper()
	p := filepath.Join(dir, keptList)
	b, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(b), from) {
		t.Fatal(string(b), err)
	}
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(string(b), from, to)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestARunThatIsCutAnywhereEndsAsOneThatIsNot(t *testing.T) {
	kept := t.TempDir()
	if r := Run(phone(t).dir, kept, Job{Arch: "amd64", Save: true, Kept: []string{"org.swap"}}); r.Fault() != nil {
		t.Fatalf("%+v", r)
	}
	file := apk(t, "lib/arm64-v8a/libb.so")
	away := phone(t)
	away.put(dropDir+"/"+sum(file)+".apk", file)
	there := Job{Arch: "arm64", Swaps: []Swap{{"org.swap", 12, sum(file)}}}
	home := copied(t, away)
	if r := Run(home.dir, "", there); r.Fault() != nil {
		t.Fatalf("%+v", r)
	}
	type cut struct{}
	defer func() { point = func() {} }()
	for name, c := range map[string]struct {
		from made
		kept string
		job  Job
	}{"there": {away, "", there}, "home": {home, kept, Job{Arch: "amd64", Kept: []string{"org.swap"}}}} {
		point = func() {}
		whole := copied(t, c.from)
		if r := Run(whole.dir, c.kept, c.job); r.Fault() != nil {
			t.Fatalf("%+v", r)
		}
		want := whole.all()
		cuts := 0
		for at := 1; ; at++ {
			m, n := copied(t, c.from), 0
			point = func() {
				if n++; n == at {
					panic(cut{})
				}
			}
			was := func() (was bool) {
				defer func() {
					if x := recover(); x != nil {
						if _, ok := x.(cut); !ok {
							panic(x)
						}
						was = true
					}
				}()
				Run(m.dir, c.kept, c.job)
				return false
			}()
			point = func() {}
			if !was {
				break
			}
			cuts++
			if r := Run(m.dir, c.kept, c.job); r.Fault() != nil {
				t.Fatalf("%s cut at %d: %+v", name, at, r)
			}
			if got := m.all(); !maps.Equal(got, want) {
				for f := range want {
					if got[f] != want[f] {
						t.Errorf("%s cut at %d: %s differs", name, at, f)
					}
				}
				for f := range got {
					if _, ok := want[f]; !ok {
						t.Errorf("%s cut at %d: %s is too much", name, at, f)
					}
				}
			}
		}
		if cuts < 20 {
			t.Fatal(name, "was cut only", cuts, "times")
		}
	}
}
