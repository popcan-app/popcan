package npmget

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func FuzzParsePins(f *testing.F) {
	f.Add([]byte(`{"dependencies":{"a":"1.0.0","@s/b":"2.0.0-rc.1"}}`))
	f.Add([]byte(`{"dependencies":{"a":"^1"}}`))
	f.Add([]byte(`{"dependencies":{"a":"1.0.0","a":"2.0.0"}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		pins, err := ParsePins(b)
		if err != nil {
			return
		}
		if len(pins) > MaxPackages {
			t.Fatal("too many pins")
		}
		for name, v := range pins {
			if _, err := ParseVersion(v); err != nil || !ValidName(name) || !ValidNeed(Need(name, v)) {
				t.Fatalf("bad pin %q %q", name, v)
			}
		}
	})
}

func FuzzParseRange(f *testing.F) {
	for _, s := range []string{"^1.2.3", "~0.1", "1.x || >=2 <3", "1.2.3 - 2", ">=1.0.0-beta.1", "*", ""} {
		f.Add(s, "1.2.3")
	}
	f.Fuzz(func(t *testing.T, r, v string) {
		rg, err := ParseRange(r)
		if err != nil {
			return
		}
		ver, err := ParseVersion(v)
		if err != nil {
			return
		}
		same := ver
		if ver.Compare(same) != 0 || ver.String() != v {
			t.Fatal("a version is not itself")
		}
		_ = rg.Satisfies(ver)
	})
}

func FuzzLicence(f *testing.F) {
	for _, s := range []string{`"MIT"`, `"(MIT OR Apache-2.0) AND ISC"`, `{"type":"BSD"}`, `"((((MIT"`, `"A WITH B"`} {
		f.Add([]byte(s), []byte(`[{"type":"MIT"}]`))
	}
	f.Fuzz(func(t *testing.T, a, b []byte) {
		_, _ = LicenceOK(json.RawMessage(a), json.RawMessage(b))
	})
}

func FuzzDecodePackument(f *testing.F) {
	f.Add([]byte(`{"name":"a","versions":{"1.0.0":{"name":"a","dependencies":{"b":"^1"},"dist":{"integrity":"sha512-x"}}},"time":{"1.0.0":"2020-01-01T00:00:00Z"}}`))
	f.Add([]byte(`{"versions":{"1.0.0":null},"readme":[[[[{}]]]]}`))
	f.Add([]byte(`{"time":{"a":1}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := DecodePackument(bytes.NewReader(b))
		if err != nil {
			return
		}
		if len(p.Versions) > maxVersions || len(p.Time) > maxVersions+2 {
			t.Fatal("caps exceeded")
		}
	})
}

func FuzzUnpack(f *testing.F) {
	f.Add(tgz(f, entry{name: "package/package.json", body: "{}"}, entry{name: "package/a.js", body: "x"}))
	f.Add(tgz(f, entry{name: "package/package.json", body: "{}"}, entry{name: "package/l", kind: tar.TypeSymlink, link: "../../x"}))
	f.Add(tgz(f, entry{name: "package/../x", body: "x"}))
	f.Add([]byte("\x1f\x8b\x08\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		u, err := Unpack(b, 1<<20)
		if err != nil {
			return
		}
		var size int64
		for p, data := range u.Files {
			size += int64(len(data))
			if strings.HasPrefix(p, "/") || p == ".." || strings.HasPrefix(p, "../") || strings.Contains(p, "/../") || strings.ContainsAny(p, "\\\x00") {
				t.Fatalf("a path leaves the package: %q", p)
			}
		}
		if size != u.Size || size > 1<<20 {
			t.Fatalf("size %d, counted %d", size, u.Size)
		}
	})
}
