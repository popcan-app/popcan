package skills_test

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/secrets"
	secretsmemory "github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const stuck = 20 * time.Second

func within[T any](t *testing.T, what string, f func() (T, error)) (T, error) {
	t.Helper()
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := f()
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-time.After(stuck):
		t.Fatalf("%s is still blocked after %s", what, stuck)
		panic("unreachable")
	}
}

func TestPushToSilentServerKeepsTheRepositoryUsable(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := ln.Accept(); err == nil {
			accepted <- c
		}
	}()
	var peer net.Conn
	t.Cleanup(func() {
		_ = ln.Close()
		if peer != nil {
			_ = peer.Close()
		}
	})
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	repo := skills.MemoryRepo(clock)
	rm := skills.NewRemote(skills.RemoteOptions{Repo: repo, Q: st.Q, Secrets: secretsmemory.New(), Transport: skills.SSHTransport{}, Now: clock, Timeout: 500 * time.Millisecond})
	if _, err := repo.Save("demo", scripthost.Files{"index.ts": "export const v = 1"}, "v1", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.Configure(t.Context(), "ssh://git@"+ln.Addr().String()+"/team/skills.git", ""); err != nil {
		t.Fatal(err)
	}
	pushed := make(chan error, 1)
	go func() {
		_, err := rm.Push(t.Context())
		pushed <- err
	}()
	peer = <-accepted
	if _, err := within(t, "reading a skill during a push", func() (string, error) {
		_, tree, err := repo.Files("demo", "")
		return tree, err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := within(t, "the push", func() (struct{}, error) { return struct{}{}, <-pushed }); !errors.Is(err, skills.ErrRemoteTimeout) {
		t.Fatal(err)
	}
}

type failingDB struct {
	db.DBTX
	fail func(query string) bool
}

func (f *failingDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if f.fail != nil && f.fail(query) {
		return nil, errors.New("disk full")
	}
	return f.DBTX.ExecContext(ctx, query, args...)
}

type hookedSecrets struct {
	*secretsmemory.Store
	onPut func()
}

func (c *hookedSecrets) Put(ctx context.Context, id string, s secrets.Secret) (string, error) {
	id, err := c.Store.Put(ctx, id, s)
	if c.onPut != nil {
		c.onPut()
	}
	return id, err
}

func (c *hookedSecrets) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.Store.Delete(ctx, id)
}

func TestDeployKeyPairStaysTogether(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*skills.Remote, *failingDB, *hookedSecrets, func() string) {
		t.Helper()
		st, err := store.Open(t.Context(), ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		fdb := &failingDB{DBTX: st.DB}
		q := db.New(fdb)
		sec := &hookedSecrets{Store: secretsmemory.New()}
		rm := skills.NewRemote(skills.RemoteOptions{Repo: skills.MemoryRepo(clock), Q: q, Secrets: sec, Transport: skills.SSHTransport{}, Now: clock})
		return rm, fdb, sec, func() string {
			t.Helper()
			row, err := q.GetSkillRemote(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			priv, err := sec.Value(t.Context(), row.SecretID, "test")
			if err != nil {
				t.Fatal(err)
			}
			if !samePair(t, priv, row.PublicKey) {
				t.Fatal("the shown public key does not belong to the sealed private key")
			}
			if sec.Len() != 1 {
				t.Fatalf("%d sealed keys, want 1", sec.Len())
			}
			return row.PublicKey
		}
	}
	const url = "git@git.example.com:team/skills.git"
	failWrite := func(query string) bool { return strings.Contains(query, "INTO skill_remote") }

	t.Run("rotation whose write fails", func(t *testing.T) {
		rm, fdb, _, pair := setup(t)
		if _, err := rm.Configure(t.Context(), url, ""); err != nil {
			t.Fatal(err)
		}
		before := pair()
		fdb.fail = failWrite
		if _, err := rm.RotateKey(t.Context()); !errors.Is(err, skills.ErrStorage) {
			t.Fatal(err)
		}
		fdb.fail = nil
		if pair() != before {
			t.Fatal("a failed rotation changed the key")
		}
	})
	t.Run("rotation whose client leaves", func(t *testing.T) {
		rm, _, sec, pair := setup(t)
		if _, err := rm.Configure(t.Context(), url, ""); err != nil {
			t.Fatal(err)
		}
		before := pair()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		sec.onPut = cancel
		_, _ = rm.RotateKey(ctx)
		if pair() == before {
			t.Fatal("a rotation that had started was abandoned")
		}
	})
	t.Run("first configuration whose write fails", func(t *testing.T) {
		rm, fdb, sec, _ := setup(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		sec.onPut = cancel
		fdb.fail = failWrite
		if _, err := rm.Configure(ctx, url, ""); !errors.Is(err, skills.ErrStorage) || sec.Len() != 0 {
			t.Fatal("a key was left behind", err, sec.Len())
		}
	})
	t.Run("rotation after the key was deleted from the Stash", func(t *testing.T) {
		rm, _, sec, pair := setup(t)
		if _, err := rm.Configure(t.Context(), url, ""); err != nil {
			t.Fatal(err)
		}
		if err := sec.Delete(t.Context(), "sec1"); err != nil {
			t.Fatal(err)
		}
		if _, err := rm.RotateKey(t.Context()); err != nil {
			t.Fatal(err)
		}
		pair()
	})
}
