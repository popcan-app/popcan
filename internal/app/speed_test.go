package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/exitspeed"
	"github.com/popcan-app/popcan/internal/settings"
)

func TestSpeedTestDefaults(t *testing.T) {
	want := map[string]string{"network.speedTestDownload": exitspeed.DefaultDownload, "network.speedTestUpload": exitspeed.DefaultUpload}
	for _, d := range settings.Builtin {
		if v, ok := want[d.Key]; ok {
			if d.Default != v {
				t.Errorf("%s default %q, want %q", d.Key, d.Default, v)
			}
			if _, err := exitspeed.CheckURL(d.Default); err != nil {
				t.Errorf("%s: %v", d.Key, err)
			}
			delete(want, d.Key)
		}
	}
	if len(want) != 0 {
		t.Fatal("missing settings", want)
	}
}
