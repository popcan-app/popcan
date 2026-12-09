package mesh

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

func FuzzDecodeDevices(f *testing.F) {
	server := peer(5, false).ID
	f.Add([]byte(`[{"id":"dabc","name":"Pixel","kind":"phone","state":"running","created":"2026-01-02T03:04:05Z","features":["screen"]}]`))
	f.Add([]byte(`[{"id":"dabc","kind":"phone","state":"running","created":"9999-12-31T23:59:59-05:00"}]`))
	f.Add([]byte(`[null,{},{"id":"x"}]`))
	f.Fuzz(func(t *testing.T, b []byte) {
		list, err := DecodeDevices(b, server)
		if err != nil {
			return
		}
		if len(list) > maxDevices {
			t.Fatal("too many devices")
		}
		for _, d := range list {
			if _, s, ok := ParseID(d.ID); !ok || s != server || !devices.ValidName(d.Name) || len(d.Features) > maxFeatures {
				t.Fatalf("device %q", d.ID)
			}
		}
		if _, err := json.Marshal(list); err != nil {
			t.Fatal(err)
		}
	})
}

func FuzzParseID(f *testing.F) {
	f.Add(FormatID("dabc", peer(5, false).ID))
	f.Add("dabc.pop1")
	f.Fuzz(func(t *testing.T, v string) {
		d, s, ok := ParseID(v)
		if ok && (FormatID(d, s) != v || strings.ContainsAny(v, "/%?#")) {
			t.Fatalf("%q", v)
		}
	})
}
