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

func FuzzDecodeAppsData(f *testing.F) {
	server := peer(5, false).ID
	f.Add([]byte(`[{"id":"dabc","name":"Pixel","kind":"phone","source":"live","apps":[{"package":"com.example","databases":[{"path":"data/databases/a.db"}]}]}]`))
	f.Add([]byte(`[null,{},{"id":"x","apps":[{"package":"../x"}]}]`))
	f.Fuzz(func(t *testing.T, b []byte) {
		list, err := DecodeAppsData(b, server)
		if err != nil {
			return
		}
		for _, d := range list {
			if _, s, ok := ParseID(d.ID); !ok || s != server || len(d.Apps) > maxDataApps {
				t.Fatalf("device %q", d.ID)
			}
			for _, a := range d.Apps {
				for _, db := range a.Databases {
					if !validDBPath(db.Path) || strings.Contains(db.Path, "..") && strings.Contains("/"+db.Path+"/", "/../") {
						t.Fatalf("path %q", db.Path)
					}
				}
			}
		}
	})
}

func FuzzDecodeDevice(f *testing.F) {
	server := peer(5, false).ID
	f.Add([]byte(`{"id":"dabc","name":"Pixel","kind":"phone","state":"running","image":"x:1"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		d, err := DecodeDevice(b, server)
		if err != nil {
			return
		}
		if _, s, ok := ParseID(d.ID); !ok || s != server || (d.Image != "" && !validImage(d.Image)) {
			t.Fatalf("device %+v", d)
		}
	})
}

func FuzzSafeDisposition(f *testing.F) {
	f.Add(`attachment; filename="a.db"`)
	f.Add(`attachment; filename*=UTF-8''%E2%80%AE.db`)
	f.Fuzz(func(t *testing.T, v string) {
		out := safeDisposition(v)
		if strings.ContainsAny(out, "\r\n\x00") || (out != "" && !strings.HasPrefix(out, "attachment")) {
			t.Fatalf("%q", out)
		}
	})
}
