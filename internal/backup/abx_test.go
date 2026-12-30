package backup

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// abxOf writes the binary XML Android writes.
type abxOf struct {
	b     []byte
	names map[string]int
}

func newABX() *abxOf { return &abxOf{b: []byte(abxMagic + "\x10"), names: map[string]int{}} }

func (w *abxOf) sized(s string) {
	w.b = append(binary.BigEndian.AppendUint16(w.b, uint16(len(s))), s...)
}

func (w *abxOf) name(s string) {
	if i, ok := w.names[s]; ok {
		w.b = binary.BigEndian.AppendUint16(w.b, uint16(i))
		return
	}
	w.names[s] = len(w.names)
	w.b = append(w.b, 0xff, 0xff)
	w.sized(s)
}

func (w *abxOf) open(tag string) *abxOf {
	w.b = append(w.b, 0x32)
	w.name(tag)
	return w
}

func (w *abxOf) shut(tag string) *abxOf {
	w.b = append(w.b, 0x33)
	w.name(tag)
	return w
}

func (w *abxOf) attr(name string, v any) *abxOf {
	kind := map[string]byte{"string": 2, "[]uint8": 4, "int": 6, "int64": 8, "bool": 12, "float32": 10}[reflect.TypeOf(v).String()]
	w.b = append(w.b, kind<<4|abxAttribute)
	w.name(name)
	switch v := v.(type) {
	case string:
		w.sized(v)
	case []byte:
		w.sized(string(v))
	case int:
		w.b = binary.BigEndian.AppendUint32(w.b, uint32(v))
	case int64:
		w.b = binary.BigEndian.AppendUint64(w.b, uint64(v))
	case float32:
		w.b = append(w.b, 0, 0, 0, 0)
	}
	return w
}

func (w *abxOf) done() string { return string(append(w.b, 0x11)) }

type listed struct {
	pkg, code string
	version   int64
	certs     []int
	past      []int
}

func certOf(i int) []byte { return []byte{'c', 'e', 'r', 't', byte(i)} }

func digest(i int) string {
	s := sha256.Sum256(certOf(i))
	return hex.EncodeToString(s[:])
}

func packagesXML(apps ...listed) string {
	w, told := newABX(), map[int]bool{}
	cert := func(i int) {
		w.open("cert").attr("index", i)
		if !told[i] {
			w.attr("key", certOf(i))
		}
		told[i] = true
		w.shut("cert")
	}
	w.open("packages").open("version").attr("sdkVersion", 36).attr("ratio", float32(1)).shut("version")
	for _, a := range apps {
		w.open("package").attr("name", a.pkg).attr("codePath", a.code).attr("version", a.version).attr("isOrphaned", true)
		w.open("sigs").attr("count", len(a.certs))
		for _, i := range a.certs {
			cert(i)
		}
		if len(a.past) > 0 {
			w.open("pastSigs")
			for _, i := range a.past {
				cert(i)
			}
			w.shut("pastSigs")
		}
		w.shut("sigs").shut("package")
	}
	return w.shut("packages").done()
}

func TestTheAppsInABackupOfThePhone(t *testing.T) {
	t.Parallel()
	whole := packagesXML(
		listed{pkg: "com.example.bank", code: "/data/app/~~x==/com.example.bank-y==", version: 1 << 33, certs: []int{1}, past: []int{2}},
		listed{pkg: "com.example.shop", code: "/data/app/shop", version: 7, certs: []int{2, 1}},
		listed{pkg: "app.popcan.device", code: "/system/priv-app/Device", version: 7, certs: []int{3}},
		listed{pkg: "../evil", code: "/data/app/x", version: 7, certs: []int{3}},
	)
	got, err := appsIn([]byte(whole))
	if err != nil || !reflect.DeepEqual(got, map[string]savedApp{
		"com.example.bank": {Version: 1 << 33, Signers: []string{digest(1)}},
		"com.example.shop": {Version: 7, Signers: []string{digest(2), digest(1)}},
	}) {
		t.Fatalf("%+v %v", got, err)
	}
	for n := range len(whole) {
		if _, err := appsIn([]byte(whole[:n])); !errors.Is(err, ErrArchive) {
			t.Fatalf("cut at %d: %v", n, err)
		}
	}
	deep := newABX()
	for range abxDepth + 1 {
		deep.open("a")
	}
	for name, b := range map[string]string{
		"plain":         "<?xml version='1.0'?><packages/>",
		"no name":       abxMagic + "\x10\x32\x00\x07",
		"stray end":     newABX().shut("a").done(),
		"other end":     newABX().open("a").shut("b").done(),
		"open":          newABX().open("a").done(),
		"stray attr":    newABX().attr("a", "b").done(),
		"unknown value": newABX().open("a").shut("a").done()[:5] + "\xf2",
		"too deep":      deep.done(),
	} {
		if _, err := appsIn([]byte(b)); !errors.Is(err, ErrArchive) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzPackagesXML(f *testing.F) {
	f.Add([]byte(packagesXML(listed{pkg: "com.example.shop", code: "/data/app/shop", version: 7, certs: []int{2, 1}, past: []int{3}})))
	f.Add([]byte(abxMagic))
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := appsIn(b)
		if err != nil && !errors.Is(err, ErrArchive) && !errors.Is(err, ErrTooLarge) {
			t.Fatal(err)
		}
		for pkg, a := range got {
			if strings.Contains(pkg, "/") || len(a.Signers) > mostSigs {
				t.Fatalf("%q %+v", pkg, a)
			}
		}
	})
}
