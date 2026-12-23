package deviceapi_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestDexoptAgainstFake(t *testing.T) {
	for _, on := range []bool{false, true} {
		st := deviceapitest.Default()
		if on {
			st.Features = append(st.Features, deviceapi.FeatureDexopt)
		}
		srv := deviceapitest.New(st)
		c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		err = c.Dexopt(t.Context())
		if !on {
			if deviceapi.Code(err) != "unknown_method" {
				t.Fatal(err)
			}
			continue
		}
		if err != nil || srv.State().Dexopts != 1 {
			t.Fatal(err, srv.State().Dexopts)
		}
		if got, err := c.DexoptState(t.Context()); err != nil || !got.Running {
			t.Fatalf("%+v %v", got, err)
		}
		if got, err := c.CancelDexopt(t.Context()); err != nil || got.Running || got.Result != deviceapi.DexoptCancelled {
			t.Fatalf("%+v %v", got, err)
		}
		if got, err := c.DexoptState(t.Context()); err != nil || got.Running || got.Result != deviceapi.DexoptCancelled {
			t.Fatalf("%+v %v", got, err)
		}
	}
}
