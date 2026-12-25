package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestASecretNeverPrintsItself(t *testing.T) {
	const text = "canary-text"
	type around struct{ inner Area }
	a := Area{Name: "a", Key: NewSecret(text), Reach: Reach{Files: []File{{Name: "s3", Data: NewSecret(text)}}}}
	var out bytes.Buffer
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		fmt.Fprintf(&out, verb+verb+verb+verb, a.Key, a, &a, around{a})
	}
	for _, v := range []any{a.Key, a, &a} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(b)
	}
	slog.New(slog.NewTextHandler(&out, nil)).Info("x", "key", a.Key, "area", a)
	slog.New(slog.NewJSONHandler(&out, nil)).Info("x", "key", a.Key, "area", a)
	if s := out.String(); strings.Contains(s, text) || strings.Contains(s, fmt.Sprintf("%x", text)) {
		t.Fatal(s)
	}
	if a.Key.Open() != text || !a.Key.Equal(NewSecret(text)) || a.Key.Equal(Secret{}) || !(Secret{}).Empty() {
		t.Fatal("the text itself")
	}
}

func TestChecks(t *testing.T) {
	key := NewSecret("k")
	here := Area{Name: "here", Key: key, Reach: Reach{Folder: "/areas/a"}}
	s3 := Area{Name: "away", Key: key, Reach: Reach{
		URL: "s3:https://s3.example/b/a", Options: []Word{Text("s3.bucket-lookup=path")},
		Env: []Var{{"AWS_SHARED_CREDENTIALS_FILE", PathOf("s3")}}, Files: []File{{"s3", key}}, Ends: []End{{"s3.example", 443}},
	}}
	with := func(a Area, f func(*Area)) Area { f(&a); return a }
	run := Command{Area: "here", Args: []Word{Text("snapshots"), Text("-r"), PathOf(NameArea)}, Dir: NameArea, Mounts: []Mount{{Name: NameArea, Folder: "/areas/a"}}}
	for name, c := range map[string]struct {
		err error
		ok  bool
	}{
		"folder":             {here.Check(), true},
		"address":            {s3.Check(), true},
		"no key":             {with(here, func(a *Area) { a.Key = Secret{} }).Check(), false},
		"name":               {with(here, func(a *Area) { a.Name = "../a" }).Check(), false},
		"both":               {with(s3, func(a *Area) { a.Reach.Folder = "/a" }).Check(), false},
		"relative":           {with(here, func(a *Area) { a.Reach.Folder = "a" }).Check(), false},
		"no ends":            {with(s3, func(a *Area) { a.Reach.Ends = nil }).Check(), false},
		"password in it":     {with(s3, func(a *Area) { a.Reach.URL = "rest:https://me:pass@s3.example/a" }).Check(), false},
		"only a user in it":  {with(s3, func(a *Area) { a.Reach.URL = "sftp://me@[::1]:22/a" }).Check(), true},
		"file not given":     {with(s3, func(a *Area) { a.Reach.Files = nil }).Check(), false},
		"name of the engine": {with(s3, func(a *Area) { a.Reach.Files = []File{{NameKey, key}, {"s3", key}} }).Check(), false},
		"pair":               {CheckPair(here, s3), true},
		"two outside":        {CheckPair(s3, s3), false},
		"source":             {Source{Folder: "/a"}.Check(), true},
		"two sources":        {Source{Folder: "/a", Volume: "v"}.Check(), false},
		"no source":          {Source{}.Check(), false},
		"dump":               {Source{Dump: &Dump{"a.sql", []string{"x"}}}.Check(), true},
		"dump elsewhere":     {Source{Dump: &Dump{"../a.sql", []string{"x"}}}.Check(), false},
		"target":             {Target{Volume: "v"}.Check(), true},
		"no target":          {Target{}.Check(), false},
		"command":            {run.Check(), true},
		"mount not given":    {Command{Area: "here", Args: run.Args}.Check(), false},
		"dir not given":      {Command{Area: "here", Args: []Word{Text("x")}, Dir: NameData}.Check(), false},
	} {
		if (c.err == nil) != c.ok || c.err != nil && !errors.Is(c.err, ErrInvalid) {
			t.Errorf("%s: %v", name, c.err)
		}
	}
}

func TestSFTPFile(t *testing.T) {
	s := SFTP{Host: "nas.example", Port: 22, User: "u", HostKey: "ssh-ed25519 AAAA", Password: NewSecret("p")}
	f, err := s.File("sftp")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadSFTP([]byte(f.Data.Open()))
	if err != nil || got.Host != s.Host || got.Port != 22 || got.User != "u" || got.HostKey != s.HostKey || !got.Password.Equal(s.Password) || !got.Key.Empty() {
		t.Fatalf("%+v %v", got, err)
	}
	s.Key = NewSecret("k")
	if _, err := s.File("sftp"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	for _, b := range []string{"", "{}", `{"host":"a","port":70000}`} {
		if _, err := ReadSFTP([]byte(b)); !errors.Is(err, ErrInvalid) {
			t.Fatal(b, err)
		}
	}
}
