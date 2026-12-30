package sipua

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestForgottenContactsLeaveNoFile(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "contacts.json")
	b := openBindings(file, slog.New(slog.DiscardHandler), time.Now)
	gone := func() bool { _, err := os.Stat(file); return errors.Is(err, fs.ErrNotExist) }
	b.change("line", 1, nil, []string{"sip:a@192.0.2.1"}, time.Now().Add(time.Hour))
	if gone() {
		t.Fatal("a contact is not kept")
	}
	b.forget()
	if !gone() || len(b.list("line", 1)) != 0 {
		t.Fatal("a contact outlives the reset")
	}
	b.change("line", 1, []string{"sip:a@192.0.2.1"}, nil, time.Time{})
	if !gone() {
		t.Fatal("a line that signs off late brings the file back")
	}
}
