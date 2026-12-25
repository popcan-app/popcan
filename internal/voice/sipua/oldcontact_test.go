package sipua

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
)

func TestAServerCallsOnlyTheLiveContact(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]siptest.Options{
		"several contacts":           {Keeps: true},
		"one contact a request, 400": {Keeps: true, OneHeader: 400},
		"one contact a request, 403": {Keeps: true, OneHeader: 403},
		"one contact at all":         {OneContact: 403},
		"both":                       {OneContact: 503, OneHeader: 400},
		"its own form of contacts":   {Keeps: true, Rewrites: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := siptest.New(t, o)
			p := newPhone(t, Options{}, f)
			if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
				t.Fatal(err)
			}
			waitRegistered(t, p)
			if o.OneContact == 0 {
				f.Bind("desk")
			}
			for range 3 {
				before := ours(f)
				f.Drop()
				soon(t, "single new contact", func() bool { c := ours(f); return len(c) == 1 && c[0] != before[0] })
				waitRegistered(t, p)
			}
			if o.OneContact == 0 && len(f.Contacts("desk")) != 1 {
				t.Fatal("another phone lost its registration")
			}
		})
	}
}

func ours(f *siptest.Provider) []string {
	all, desk := f.Contacts(""), f.Contacts("desk")
	var out []string
	for _, c := range all {
		if len(desk) == 0 || c != desk[0] {
			out = append(out, c)
		}
	}
	return out
}

func TestAContactLeftByACrashIsTakenBack(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{Keeps: true})
	file := filepath.Join(t.TempDir(), "contacts.json")
	p := newPhone(t, Options{Contacts: file}, f)
	if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	f.Bind("desk")
	kept, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if i, err := os.Stat(file); err != nil || i.Mode().Perm() != 0o600 {
		t.Fatal("others can read the contacts", err)
	}
	before := ours(f)
	again := filepath.Join(t.TempDir(), "contacts.json")
	if err := os.WriteFile(again, kept, 0o600); err != nil {
		t.Fatal(err)
	}
	q := newPhone(t, Options{Contacts: again}, f)
	if err := q.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, q)
	if now := ours(f); len(now) != 1 || now[0] == before[0] || len(f.Contacts("desk")) != 1 {
		t.Fatalf("%v, before %v", now, before)
	}
}

func TestAnEditedLineLeavesNoContactBehind(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{Keeps: true})
	p := newPhone(t, Options{}, f)
	c := f.SecureConfig()
	if err := p.Configure(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	for range 5 {
		before := ours(f)
		c.Trunks[0].Expiry += 1e9
		if err := p.Configure(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		soon(t, "single new contact", func() bool { c := ours(f); return len(c) == 1 && c[0] != before[0] })
		waitRegistered(t, p)
	}
}

func TestAStrangeContactsFileIsNoObstacle(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "null", "[]", `{"far alex@far.example":[{"uri":"*","until":"2999-01-01T00:00:00Z"},{"uri":"x y","until":"2999-01-01T00:00:00Z"}]}`} {
		f := siptest.New(t, siptest.Options{Keeps: true})
		file := filepath.Join(t.TempDir(), "contacts.json")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		f.Bind("desk")
		p := newPhone(t, Options{Contacts: file}, f)
		if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
			t.Fatal(err)
		}
		waitRegistered(t, p)
		if len(f.Contacts("desk")) != 1 {
			t.Fatal("another phone lost its registration")
		}
	}
}

func TestALineComesBackAfterTheServerForbadeIt(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{OneContact: 403})
	p := newPhone(t, Options{}, f)
	if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	before := ours(f)
	f.Forbid(true)
	f.Drop()
	soon(t, "refused registration", func() bool {
		r := p.Registrations()
		return len(r) == 1 && r[0].Error == voice.RegRefused
	})
	f.Forbid(false)
	soon(t, "single new contact", func() bool { c := ours(f); return len(c) == 1 && c[0] != before[0] })
	waitRegistered(t, p)
}
