package backup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/store"
)

func TestARestoreDoesNotBringAnOlderAnswerBack(t *testing.T) {
	t.Parallel()
	for name, fail := range map[string]bool{"at once": false, "cut off half way": true} {
		t.Run(name, func(t *testing.T) {
			svc, st, data, _ := setup(t)
			ctx := t.Context()
			s := agreements.New(agreements.Options{Store: st})
			say := func(on bool) {
				c := agreements.Choice{Service: agreements.Store, On: on, Version: 1}
				if err := s.Decide(ctx, "owner", []agreements.Choice{c}); err != nil {
					t.Fatal(err)
				}
			}
			say(true)
			it, err := svc.Create(ctx, "manual")
			if err != nil {
				t.Fatal(err)
			}
			say(false)
			if _, err := svc.Restore(ctx, it.ID, RestoreRequest{}); err != nil {
				t.Fatal(err)
			}
			_ = st.Close()
			if fail {
				n := 0
				_, err := applyPending(data, func(from, to string) error {
					if n++; filepath.Base(to) == nameDB && filepath.Dir(to) == data {
						return errors.New("power cut")
					}
					return os.Rename(from, to)
				})
				if err == nil || n == 0 {
					t.Fatal("not cut off")
				}
			}
			if _, err := ApplyPending(data); err != nil {
				t.Fatal(err)
			}
			again, err := store.Open(ctx, filepath.Join(data, nameDB))
			if err != nil {
				t.Fatal(err)
			}
			defer again.Close()
			s = agreements.New(agreements.Options{Store: again})
			if s.Allowed(ctx, agreements.Store) != nil {
				t.Fatal("the backup has no older answer")
			}
			if err := s.KeepSaved(ctx, filepath.Join(data, KeptAnswers)); err != nil {
				t.Fatal(err)
			}
			if err := s.Allowed(ctx, agreements.Store); !errors.Is(err, agreements.ErrOff) {
				t.Fatal("the store runs against the owner's last word:", err)
			}
			if _, err := os.Stat(filepath.Join(data, KeptAnswers)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("kept for the next start:", err)
			}
		})
	}
}
