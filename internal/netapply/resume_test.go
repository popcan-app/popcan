package netapply_test

import (
	"context"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exits/fake"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

func TestDownloadsGoOnWhenAnAppMayReachTheNetworkAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, append([]string{deviceapi.FeatureDownloadsRetry}, byAppFeatures...), []deviceapi.NetUID{tvApp, notesApp}, kernel)
		ctx := context.Background()
		home := e.exit(t)
		if _, err := e.n.SetSafety(ctx, routing.Safety{KillSwitch: true}, nil); err != nil {
			t.Fatal(err)
		}
		pool := fake.New()
		e.o.Pool, e.o.Now = pool, nil
		e.a = netapply.New(e.o)
		want := [][]int{}
		is := func(when string, more ...int) {
			t.Helper()
			time.Sleep(2 * time.Minute)
			synctest.Wait()
			if len(more) > 0 {
				want = append(want, more)
			}
			if got := e.srv().State().DownloadsRetried; len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: %v, want %v", when, got, want)
			}
		}
		e.choose(t, "com.example.tv", routing.ExitBlock)
		runEnvUntilDone(t, e)
		is("blocked")
		e.choose(t, "com.example.tv", home)
		is("from the block to a VPN", tvApp.UID)
		pool.SetDown(home, true)
		is("the VPN is lost")
		pool.SetDown(home, false)
		is("the VPN is back", tvApp.UID)
		pool.SetDown(home, true)
		time.Sleep(6 * time.Second)
		pool.SetDown(home, false)
		time.Sleep(6 * time.Second)
		pool.SetDown(home, true)
		time.Sleep(6 * time.Second)
		pool.SetDown(home, false)
		time.Sleep(6 * time.Second)
		synctest.Wait()
		want = append(want, []int{tvApp.UID})
		if got := e.srv().State().DownloadsRetried; !reflect.DeepEqual(got, want) {
			t.Fatalf("a VPN that comes and goes: %v, want %v", got, want)
		}
		is("it stays", tvApp.UID)
		e.choose(t, "com.example.tv", routing.ExitBlock)
		is("blocked again")
		e.choose(t, "com.example.tv", network.ExitDefault)
		is("direct, which the phone sees")
	})
}

func TestAPhoneWithoutTheRetryIsNotAsked(t *testing.T) {
	e := newEnv(t, byAppFeatures, []deviceapi.NetUID{tvApp}, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.apply(t)
	e.choose(t, "com.example.tv", e.exit(t))
	e.apply(t)
	if got := e.srv().State().DownloadsRetried; len(got) != 0 {
		t.Fatal(got)
	}
}
