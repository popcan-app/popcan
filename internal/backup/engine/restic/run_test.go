package restic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

type script func(ctx context.Context, c engine.Command) (int, error)

func (s script) Run(ctx context.Context, c engine.Command) (int, error) {
	if err := c.Check(); err != nil {
		return 0, err
	}
	return s(ctx, c)
}

const id = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func away() engine.Area {
	return engine.Area{Name: "one", Key: engine.NewSecret("key of all"), Hint: id, Reach: engine.Reach{
		URL: "s3:https://s3.example.com/bucket/one", Ends: []engine.End{{Host: "s3.example.com", Port: 443}},
		Options: []engine.Word{engine.Text("s3.region=x")}, Files: []engine.File{{Name: "s3", Data: engine.NewSecret("key of the place")}},
		Env: []engine.Var{{Name: "AWS_SHARED_CREDENTIALS_FILE", Value: engine.PathOf("s3")}},
	}}
}

func here(t *testing.T) engine.Area {
	return engine.Area{Name: "one", Key: engine.NewSecret("key of all"), Reach: engine.Reach{Folder: t.TempDir()}}
}

func want(t *testing.T, err, is error) {
	t.Helper()
	if !errors.Is(err, is) {
		t.Fatalf("got %v, want %v", err, is)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestEndsBecomeErrors(t *testing.T) {
	t.Parallel()
	final := func(s string) string { return fmt.Sprintf(`{"message_type":"exit_error","code":1,"message":%q}`, s) }
	for _, c := range []struct {
		code int
		said string
		want error
	}{
		{10, "", engine.ErrNoArea},
		{11, "", engine.ErrLocked},
		{12, "", engine.ErrKey},
		{130, "", engine.ErrInterrupted},
		{137, "", engine.ErrInterrupted},
		{1, final("Fatal: LoadRaw(<key/d928996410>): invalid data returned"), engine.ErrKey},
		{3, "", engine.ErrFailed},
		{2, "", engine.ErrFailed},
		{77, final("Fatal: something new"), engine.ErrFailed},
		{1, final("Fatal: maximum number of keys reached"), engine.ErrKey},
		{1, final("Fatal: create repository at x failed: config file already exists"), engine.ErrExists},
		{1, final("unable to create lock in backend: write x: no space left on device"), engine.ErrNoSpace},
		{1, final("unexpected HTTP response (403): 403 Forbidden"), engine.ErrRefused},
		{1, final("Fatal: unable to open config file: Stat: Access Denied."), engine.ErrRefused},
		{1, final("Fatal: unable to open repository at x: dial tcp: lookup s3.example.com: no such host"), engine.ErrPlaceGone},
		{1, final("Fatal: unable to open repository at x: unable to start the sftp session, error: EOF"), engine.ErrPlaceGone},
		{1, "subprocess popcan: " + engine.HostKeyChanged + "\n" + final("Fatal: unable to start the sftp session, error: EOF"), engine.ErrHostKey},
		{1, "subprocess popcan: " + engine.HostRefused + "\n" + final("Fatal: unable to start the sftp session, error: EOF"), engine.ErrRefused},
		{1, "subprocess popcan: " + engine.HostGone + "\n" + final("Fatal: unable to start the sftp session, error: EOF"), engine.ErrPlaceGone},
		{1, "Load(<data/ba60420c59>, 0, 0) failed: open x: no such file or directory\n" + final("Fatal: There were 1 errors"), engine.ErrDamaged},
		{1, final("failed to load snapshot 01234567: LoadRaw(<snapshot/0123456789>): invalid data returned"), engine.ErrDamaged},
		{1, "Load(<snapshot/0123456789>, 0, 0) failed: connection refused\n" + final("Fatal: ciphertext verification failed"), engine.ErrDamaged},
	} {
		e := New(script(func(_ context.Context, r engine.Command) (int, error) {
			_, err := io.WriteString(r.Err, c.said)
			return c.code, err
		}))
		if err := e.Prune(t.Context(), away()); !errors.Is(err, c.want) {
			t.Errorf("%d %q: got %v, want %v", c.code, c.said, err, c.want)
		} else if c.said != "" && strings.Contains(err.Error(), c.said) {
			t.Errorf("the words of the program are in the error: %v", err)
		}
	}
}

func TestSilenceEndsARun(t *testing.T) {
	t.Parallel()
	status := func(n int) string {
		return fmt.Sprintf(`{"message_type":"status","seconds_elapsed":%d,"bytes_done":%d}`+"\n", time.Now().Unix(), n)
	}
	talk := func(line func(i int) string, times int) script {
		return func(ctx context.Context, c engine.Command) (int, error) {
			for i := range times {
				select {
				case <-ctx.Done():
					return 0, context.Cause(ctx)
				case <-time.After(5 * time.Minute):
				}
				if _, err := io.WriteString(c.Out, line(i)); err != nil {
					return 0, err
				}
			}
			return 0, nil
		}
	}
	for name, c := range map[string]struct {
		line func(int) string
		area engine.Area
		want error
		last time.Duration
	}{
		"gets on":            {status, away(), nil, 50 * time.Minute},
		"says the same":      {func(int) string { return status(7) }, away(), engine.ErrPlaceGone, 15 * time.Minute},
		"the same, here":     {func(int) string { return status(7) }, here(t), engine.ErrInterrupted, 15 * time.Minute},
		"only the clock":     {func(i int) string { return fmt.Sprintf("[%d:00] 3.00%%  1 / 2 packs\n", i) }, away(), engine.ErrPlaceGone, 15 * time.Minute},
		"counts":             {func(i int) string { return fmt.Sprintf("[%d:00] 3.00%%  %d / 20 packs\n", i, i) }, away(), nil, 50 * time.Minute},
		"half a line at all": {func(int) string { return "." }, away(), engine.ErrPlaceGone, 10 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				err := New(talk(c.line, 10)).Prune(t.Context(), c.area)
				if !errors.Is(err, c.want) || time.Since(began) != c.last {
					t.Fatalf("%v after %v, want %v after %v", err, time.Since(began), c.want, c.last)
				}
			})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		_, err := New(script(func(ctx context.Context, c engine.Command) (int, error) {
			for ctx.Err() == nil {
				_, _ = io.WriteString(c.Err, "Stat(<config/>) returned error, retrying after 1.2s: Access Denied.\n")
				time.Sleep(time.Second)
			}
			return 130, nil
		})).List(t.Context(), away())
		if want(t, err, engine.ErrRefused); time.Since(began) > 31*time.Second {
			t.Fatal(time.Since(began))
		}
	})
}

func TestTheCallerEndsARun(t *testing.T) {
	t.Parallel()
	why := errors.New("the owner stopped it")
	for name, end := range map[string]func(context.Context) (int, error){
		"with the cause": func(ctx context.Context) (int, error) { return 0, context.Cause(ctx) },
		"with a code":    func(context.Context) (int, error) { return 130, nil },
	} {
		ctx, cancel := context.WithCancelCause(t.Context())
		err := New(script(func(ctx context.Context, _ engine.Command) (int, error) {
			cancel(why)
			<-ctx.Done()
			return end(ctx)
		})).Prune(ctx, away())
		if !errors.Is(err, engine.ErrInterrupted) || !errors.Is(err, why) {
			t.Errorf("%s: %v", name, err)
		}
	}
	err := New(script(func(context.Context, engine.Command) (int, error) { return 0, errors.New("words of the engine") })).Prune(t.Context(), away())
	if !errors.Is(err, engine.ErrFailed) || strings.Contains(err.Error(), "words") {
		t.Error(err)
	}
}

func TestADumpThatIsStoppedOrLies(t *testing.T) {
	t.Parallel()
	src := engine.Source{Dump: &engine.Dump{Name: "a.sql", Command: []string{"x"}}}
	const failed = `{"message_type":"error","error":{"message":"command failed: signal: terminated"},"during":"archival","item":"/a.sql"}`
	why := errors.New("the owner stopped it")
	ctx, cancel := context.WithCancelCause(t.Context())
	_, err := New(script(func(_ context.Context, c engine.Command) (int, error) {
		_, _ = io.WriteString(c.Err, failed+"\n")
		cancel(why)
		return 1, nil
	})).Backup(ctx, here(t), src, nil, nil)
	want(t, err, engine.ErrInterrupted)
	want(t, err, why)

	summary := func(id string) string {
		return fmt.Sprintf(`{"message_type":"summary","snapshot_id":%q}`+"\n", id)
	}
	other := strings.Repeat("f", 64)
	s, err := New(script(func(_ context.Context, c engine.Command) (int, error) {
		_, _ = io.WriteString(c.Out, summary(id))
		_, _ = io.WriteString(c.Err, summary(other))
		return 0, nil
	})).Backup(t.Context(), here(t), src, nil, nil)
	must(t, err)
	if s.ID != id {
		t.Fatal("the dump named the snapshot")
	}
}

func TestACheckNamesWhatItFoundHoweverLongItTook(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		shut := false
		e := New(script(func(ctx context.Context, c engine.Command) (int, error) {
			words := fmt.Sprint(c.Args)
			switch {
			case strings.Contains(words, "check"):
				for i := range 20 {
					select {
					case <-ctx.Done():
						return 0, context.Cause(ctx)
					case <-time.After(5 * time.Minute):
					}
					if !strings.Contains(words, "--json") {
						_, _ = fmt.Fprintf(c.Out, "[0:00] %d / 20 packs\n", i)
					}
				}
				_, _ = io.WriteString(c.Err, "restic repair packs "+id+"\nrestic repair snapshots --forget\nFatal: repository contains errors\n")
				return 1, nil
			case strings.Contains(words, "find"):
				_, _ = fmt.Fprintf(c.Out, `[{"snapshot":%q}]`, id)
			case shut:
				_, _ = io.WriteString(c.Err, "Fatal: unexpected HTTP response (403): 403 Forbidden\n")
				return 1, nil
			default:
				_, _ = io.WriteString(c.Out, "[]")
			}
			return 0, nil
		}))
		r, err := e.Check(t.Context(), away(), 1, 1)
		want(t, err, engine.ErrDamaged)
		if !slices.Equal(r.Packs, []string{id}) || !slices.Equal(r.Snapshots, []string{id}) || r.Index {
			t.Fatalf("%+v", r)
		}
		shut = true
		_, err = e.Check(t.Context(), away(), 1, 1)
		want(t, err, engine.ErrRefused)
	})
}

func TestEveryCommand(t *testing.T) {
	t.Parallel()
	a, b := here(t), away()
	b.Name = "two"
	var seen []string
	e := New(script(func(_ context.Context, c engine.Command) (int, error) {
		var words strings.Builder
		for _, w := range c.Args {
			words.WriteString(" " + w.Text + w.Path)
		}
		line := words.String()
		if strings.Contains(fmt.Sprintf("%+v", c), "key of") {
			t.Error("a secret can be read in", line)
		}
		locks := !strings.Contains(line, " --no-lock") || strings.Contains(line, " copy")
		for _, m := range c.Mounts {
			if m.Name == engine.NameArea && m.Write != locks {
				t.Error("a run writes to the area exactly when it takes a lock:", line)
			}
		}
		if c.Area == "two" && (!strings.Contains(line, " --key-hint="+id) || !strings.Contains(line, " --option=s3.region=x") || len(c.Ends) != 1) {
			t.Error("without what the place needs:", line)
		}
		seen = append(seen, line)
		return 0, nil
	}))
	ctx := t.Context()
	for _, x := range []engine.Area{a, b} {
		_ = e.Init(ctx, x, nil)
		_, _ = e.Keys(ctx, x)
		_, _ = e.AddKey(ctx, x, engine.NewSecret("key of the next"), "next")
		_ = e.RemoveKey(ctx, x, id)
		_, _ = e.Backup(ctx, x, engine.Source{Volume: "phone"}, []string{"why:test"}, nil)
		_, _ = e.List(ctx, x)
		_, _ = e.Read(ctx, x, id, "manifest.json", 10)
		_ = e.Restore(ctx, x, id, "skills", engine.Target{Volume: "phone"}, nil)
		_ = e.Forget(ctx, x, []string{id})
		_ = e.Prune(ctx, x)
		_, _ = e.Check(ctx, x, 2, 7)
		_ = e.Repair(ctx, x, engine.Report{Index: true, Packs: []string{id}})
		_ = e.Unlock(ctx, x)
	}
	_ = e.Copy(ctx, a, b, []string{id})
	_ = e.Copy(ctx, b, a, []string{id})
	_ = e.Init(ctx, b, &a)
	if len(seen) != 2*14+3 {
		t.Fatalf("%d runs:\n%s", len(seen), strings.Join(seen, "\n"))
	}
	if i := slices.IndexFunc(seen, func(s string) bool { return strings.Contains(s, " check ") }); !strings.HasSuffix(seen[i], " check --read-data-subset=2/7") {
		t.Error(seen[i])
	}
}

func TestLines(t *testing.T) {
	t.Parallel()
	var got []string
	l := &lines{take: func(s string) { got = append(got, s) }}
	for _, s := range []string{"one\ntw", "o\n\n", strings.Repeat("x", longest), "x\nthree\r\n", strings.Repeat("y", longest+1), "\nfour"} {
		if n, err := l.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatal(n, err)
		}
	}
	l.end()
	if !slices.Equal(got, []string{"one", "two", "three", "four"}) {
		t.Fatalf("%.80q", got)
	}
	m, ok := read(`{"message_type":"status","total_bytes":18446744073709551615,"bytes_restored":9223372036854775807,"bytes_skipped":9}`)
	if !ok || m.TotalBytes != math.MaxInt64 || m.Bytes != math.MaxInt64 {
		t.Fatalf("%+v", m)
	}
}

func TestAFolderThatIsNotThere(t *testing.T) {
	t.Parallel()
	e := New(script(func(context.Context, engine.Command) (int, error) {
		t.Error("started")
		return 0, nil
	}))
	a := here(t)
	_, err := e.Backup(t.Context(), a, engine.Source{Folder: filepath.Join(t.TempDir(), "gone")}, nil, nil)
	want(t, err, engine.ErrSource)
	a.Reach.Folder = filepath.Join(a.Reach.Folder, "gone")
	want(t, e.Unlock(t.Context(), a), engine.ErrNoArea)
}

func FuzzLines(f *testing.F) {
	for _, s := range []string{
		`{"message_type":"summary","snapshot_id":"` + id + `","total_files_processed":3,"data_added_packed":10,"backup_start":"2026-01-02T03:04:05Z"}` + "\n",
		`{"message_type":"error","error":{"message":"open a: permission denied"},"during":"archival","item":"a"}` + "\nsignal terminated received, cleaning up\n",
		`{"message_type":"exit_error","code":1,"message":"Fatal: repository contains errors"}`,
		"[0:05] 12.00%  3 / 25 packs\n[0:10] 12.00%  3 / 25 packs\n",
		"{\"message_type\":\"status\",\"bytes_done\":-1}\n{\n[]\nnull\n",
	} {
		f.Add([]byte(s), uint8(7))
	}
	f.Fuzz(func(t *testing.T, b []byte, step uint8) {
		hear := func(step int) (*heard, []message) {
			var said []message
			h := &heard{limit: time.Hour, timer: time.NewTimer(time.Hour), said: func(m message) { said = append(said, m) }}
			defer h.timer.Stop()
			out, bad := &lines{take: h.line}, &lines{take: h.fault}
			for c := range slices.Chunk(b, step) {
				if n, err := out.Write(c); n != len(c) || err != nil {
					t.Fatal(n, err)
				}
				_, _ = bad.Write(c)
			}
			out.end()
			bad.end()
			return h, said
		}
		whole, all := hear(len(b) + 1)
		_, parts := hear(int(step) + 1)
		if len(all) != len(parts) {
			t.Fatal("the pieces of the output change what is read")
		}
		for _, m := range all {
			if m.Files < 0 || m.TotalFiles < 0 || m.Bytes < 0 || m.TotalBytes < 0 || m.Added < 0 || m.Type == "" {
				t.Fatalf("%+v", m)
			}
		}
		if len(whole.ends) > most || len(whole.faults) > most || whole.ended(1) == nil || whole.ended(1).Error() == "" {
			t.Fatal("what a failed run said")
		}
	})
}

func TestADoorKnowsBetterWhyARunFailed(t *testing.T) {
	var args []string
	run := script(func(_ context.Context, c engine.Command) (int, error) {
		for _, w := range c.Args {
			args = append(args, w.Text)
		}
		return 1, nil
	})
	a := engine.Area{Name: "popcan", Key: engine.NewSecret("k"), Reach: engine.Reach{
		URL: "rest:http://cloud.popcan.invalid:8000/x/", Ends: []engine.End{{Host: "cloud.popcan.invalid", Port: 8000}},
		Pack: 64, Why: func() error { return engine.ErrSignedOut },
	}}
	if err := New(run).Init(t.Context(), a, nil); !errors.Is(err, engine.ErrSignedOut) {
		t.Errorf("answered %v", err)
	}
	if !slices.Contains(args, "--pack-size=64") {
		t.Errorf("no size of packs in %q", args)
	}
	a.Reach.Pack = 200
	if err := New(run).Init(t.Context(), a, nil); !errors.Is(err, engine.ErrInvalid) {
		t.Errorf("a pack of 200 MiB: %v", err)
	}
}

func TestARunThatEndsOverItsCacheIsRepeatedOnce(t *testing.T) {
	t.Parallel()
	const crash = "unable to open cache: readVersion: readVersion: strconv.ParseUint: parsing \"\": invalid syntax\n" +
		`{"message_type":"exit_error","code":1,"message":"strconv.ParseUint: parsing \"\": invalid syntax\nreadVersion\ngithub.com/restic/restic/internal/backend/cache.readVersion\n\t/restic/internal/backend/cache/cache.go:37"}` + "\n"
	for name, x := range map[string]struct {
		says   string
		answer string
		broken int
		runs   int
		err    error
	}{
		"the cache":             {crash, "", 1, 2, nil},
		"the cache, and again":  {crash, "", 9, 2, engine.ErrFailed},
		"after an answer":       {crash, "[]", 1, 1, engine.ErrFailed},
		"something else":        {"Fatal: wrong password or no key found\n", "", 1, 1, engine.ErrKey},
		"a file with that name": {"can not open /data/unable to open cache: x\n", "", 1, 1, engine.ErrFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runs := 0
			e := New(script(func(_ context.Context, c engine.Command) (int, error) {
				runs++
				if none := c.Args[0].Text == "--no-cache"; none != (runs == 2) {
					t.Errorf("run %d: %v", runs, c.Args)
				}
				if runs > x.broken {
					_, err := io.WriteString(c.Out, "[]")
					return 0, err
				}
				_, _ = io.WriteString(c.Out, x.answer)
				_, _ = io.WriteString(c.Err, x.says)
				return 1, nil
			}))
			if _, err := e.Keys(t.Context(), away()); !errors.Is(err, x.err) || runs != x.runs {
				t.Errorf("%d runs: %v", runs, err)
			}
		})
	}
}
