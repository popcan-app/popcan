package sftp

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/sftp/sftptest"
)

func TestTheHelperReadsItsFileAndSaysWhatFailed(t *testing.T) {
	t.Parallel()
	s := sftptest.Serve(t, "127.0.0.1", echo)
	other, _ := sftptest.NewKey(t)
	changed, refused, gone := s, s, s
	changed.HostKey = string(ssh.MarshalAuthorizedKey(other.PublicKey()))
	refused.Password = engine.NewSecret("wrong")
	gone.Port = 1
	for want, s := range map[string]engine.SFTP{"": s, engine.HostKeyChanged: changed, engine.HostRefused: refused, engine.HostGone: gone} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			f, err := s.File("sftp")
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "sftp")
			if err := os.WriteFile(file, []byte(f.Data.Open()), 0o400); err != nil {
				t.Fatal(err)
			}
			var out, said bytes.Buffer
			began := time.Now()
			err = Helper(t.Context(), []string{file}, strings.NewReader("hello"), &out, &said)
			if want == "" {
				if err != nil || out.String() != "hello" || said.Len() != 0 {
					t.Fatal(err, out.String(), said.String())
				}
			} else if err == nil || said.String() != want+"\n" || time.Since(began) < heard {
				t.Fatal(err, said.String(), time.Since(began))
			}
		})
	}
	if err := Helper(t.Context(), nil, strings.NewReader(""), io.Discard, io.Discard); err == nil {
		t.Error("no file")
	}
}
