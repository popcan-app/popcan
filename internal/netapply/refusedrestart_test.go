package netapply_test

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netapply"
)

func TestARefusedAppIsNamedAgainAfterARestartOfTheServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
		e.o.Now = nil
		refuseApp(e, tvApp.UID, "bad_params")
		e.choose(t, "com.example.tv", e.exit(t))
		if err := netapply.New(e.o).Apply(t.Context()); err == nil {
			t.Fatal("no error")
		}
		a := netapply.New(e.o)
		status := func() netapply.Status {
			t.Helper()
			st, err := a.Status(t.Context())
			if err != nil || st.Error != "net.apps.set:partial" {
				t.Fatal("the panel shows all well", st, err)
			}
			return st
		}
		status()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { a.Run(ctx); close(done) }()
		defer func() { cancel(); <-done; synctest.Wait() }()
		time.Sleep(time.Second)
		synctest.Wait()
		if st := status(); !slices.Equal(st.Held, []string{"com.example.tv"}) {
			t.Fatal(st)
		}
	})
}
