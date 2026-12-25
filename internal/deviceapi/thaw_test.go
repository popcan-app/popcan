package deviceapi_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestANotificationWakesItsApp(t *testing.T) {
	t.Parallel()
	const pkg, key = "com.example.notes", "0|com.example.notes|1|null|10071"
	for name, use := range map[string]func(*deviceapi.Client) error{
		"opened":   func(c *deviceapi.Client) error { return c.OpenNotification(t.Context(), key, 0) },
		"answered": func(c *deviceapi.Client) error { return c.NotificationAction(t.Context(), key, 0, 0, nil) },
	} {
		st := deviceapitest.Default()
		st.Features = append(st.Features, deviceapi.FeatureAppFreeze)
		srv := deviceapitest.New(st)
		c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if _, err := c.FreezeApp(t.Context(), pkg, 0, true); err != nil {
			t.Fatal(err)
		}
		if err := use(c); err != nil {
			t.Fatal(name, err)
		}
		if srv.State().Frozen[pkg] {
			t.Fatal(name, "the app is still frozen")
		}
	}
}
