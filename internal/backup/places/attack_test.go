package places

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
)

func TestEverySavedPlaceIsReadAgain(t *testing.T) {
	t.Parallel()
	for _, region := range []string{"EU-Central-1", "home", "us_east", "eu-central-1"} {
		o := options(t)
		p := bucket()
		p.Address, p.Region = "s3.amazonaws.com", region
		if _, err := open(t, o).Save(t.Context(), p, nil); err != nil && !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
		if _, err := Open(o); err != nil {
			t.Errorf("%s: %v", region, err)
		}
	}
}

func TestARemovedPlaceDoesNotComeBackAsASuggestion(t *testing.T) {
	t.Parallel()
	old := open(t, options(t))
	p := save(t, old, bucket())
	raw, err := old.Export()
	must(t, err)
	o := options(t)
	b := open(t, o)
	must(t, b.Suggest(raw))
	_, err = b.Accept(t.Context(), p.ID, nil)
	must(t, err)
	if _, err := os.Stat(filepath.Join(o.Keys, fileFound)); !errors.Is(err, os.ErrNotExist) {
		t.Error("an accepted place stays among the suggestions")
	}
	must(t, b.keepFound(b.now()))
	must(t, b.Remove(p.ID))
	if len(b.Suggested()) != 0 {
		t.Error("it is suggested again")
	}
	files, err := filepath.Glob(filepath.Join(o.Keys, "*"))
	must(t, err)
	for _, at := range files {
		if raw, _ := os.ReadFile(at); strings.Contains(string(raw), secretText) {
			t.Error("its secret stays in", filepath.Base(at))
		}
	}
}

func TestACutWriteLeavesNoSecretBehind(t *testing.T) {
	t.Parallel()
	o := options(t)
	save(t, open(t, o), disk())
	for _, name := range []string{fileList, fileFound} {
		must(t, os.WriteFile(filepath.Join(o.Keys, name+"-tmp-123"), []byte(secretText), 0o600))
	}
	open(t, o)
	if left, _ := filepath.Glob(filepath.Join(o.Keys, "*-tmp-*")); len(left) != 0 {
		t.Fatalf("%d files stay", len(left))
	}
}

func TestAHostileDiskHoldsAndMovesNothing(t *testing.T) {
	t.Parallel()
	o := options(t)
	b := open(t, o)
	p := save(t, b, disk())
	own := filepath.Join(disks(o).Root, "usb", backupsDir, prefix+p.Server)
	at := filepath.Join(own, marker)
	must(t, os.Remove(at))
	must(t, syscall.Mkfifo(at, 0o600))
	done := make(chan error, 1)
	go func() {
		_, err := b.At(p).Reach(t.Context(), "popcan")
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, engine.ErrPlaceGone) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a pipe instead of the marker holds the server")
	}

	out := t.TempDir()
	must(t, os.RemoveAll(own))
	must(t, os.WriteFile(filepath.Join(out, marker), []byte(p.ID), 0o600))
	must(t, os.Symlink(out, own))
	if _, err := b.At(p).Reach(t.Context(), "popcan"); !errors.Is(err, engine.ErrPlaceGone) {
		t.Error(err)
	}
	must(t, b.Remove(p.ID))
	if _, err := b.Save(t.Context(), disk(), nil); !errors.Is(err, engine.ErrPlaceGone) {
		t.Error(err)
	}
	if files, _ := os.ReadDir(out); len(files) != 1 {
		t.Error("something was made behind the link")
	}
	if raw, _ := os.ReadFile(filepath.Join(out, marker)); string(raw) != p.ID {
		t.Error("a file behind the link was written")
	}
}

func TestAWriterThatCannotBeFollowedIsAnError(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	a := engine.Area{Name: "popcan-x", Key: key, Reach: engine.Reach{Folder: "/x"}}
	fake := enginetest.NewFake()
	must(t, fake.Init(t.Context(), a, nil))
	_, err := fake.AddKey(t.Context(), a, nobody(), "popcan-writer-999999999-"+strings.Repeat("a", 16))
	must(t, err)
	if _, err := b.Take(t.Context(), fake, Place{}, a, OffAll); !errors.Is(err, ErrTaken) {
		t.Fatal("the area counts as taken over and is not:", err)
	}
}

type noCurrent struct{ engine.Engine }

func (noCurrent) Keys(context.Context, engine.Area) ([]engine.Key, error) { return nil, nil }

func TestATestDoesNotPassWithoutTheKeyInUse(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	p := save(t, b, disk())
	if got, err := b.Try(t.Context(), noCurrent{enginetest.NewFake()}, p, Trial{Thing: "popcan", Key: key}); !errors.Is(err, engine.ErrKey) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestADamagedListStopsNoBackupOnThisServer(t *testing.T) {
	t.Parallel()
	o := options(t)
	must(t, os.MkdirAll(o.Keys, 0o700))
	must(t, os.WriteFile(filepath.Join(o.Keys, fileList), []byte("{"), 0o600))
	b, err := Open(o)
	if !errors.Is(err, ErrFile) {
		t.Fatal(err)
	}
	a, err := b.Area(t.Context(), b.here(), "popcan", key, "")
	must(t, err)
	fake := enginetest.NewFake()
	must(t, fake.Init(t.Context(), a, nil))
	must(t, b.Hold(t.Context(), fake, a))
}

func TestLookShowsTheKeyAndNotItsCertificate(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	host, ca := signer(t), signer(t)
	cert := &ssh.Certificate{Key: host.PublicKey(), CertType: ssh.HostCert, ValidPrincipals: []string{"127.0.0.1"}, ValidBefore: ssh.CertTimeInfinity}
	must(t, cert.SignCert(rand.Reader, ca))
	both, err := ssh.NewCertSigner(cert, host)
	must(t, err)
	s := serve(t, byPassword("x"), "-", "")
	s.show(both, host)
	k, err := b.Look(t.Context(), "127.0.0.1", s.port)
	must(t, err)
	if k.Fingerprint != ssh.FingerprintSHA256(host.PublicKey()) {
		t.Fatal("the owner compares a fingerprint no server prints")
	}
	p := nas(t, b, s)
	p.Password, p.HostKey = engine.NewSecret("x"), line(cert)
	if _, err := b.Save(t.Context(), p, nil); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
}
