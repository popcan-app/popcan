package backup

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	abxMagic     = "ABX\x00"
	abxStartTag  = 2
	abxEndTag    = 3
	abxEndDoc    = 1
	abxAttribute = 15
	abxDepth     = 64
	abxAttrs     = 256

	mostApps  = 5000
	mostCerts = 20000
	mostSigs  = 8
)

type abxValue struct {
	text  string
	bytes []byte
	num   int64
}

// abx reads the binary XML Android writes its own lists in.
type abx struct {
	b     []byte
	names []string
	bad   bool
}

func (r *abx) take(n int) []byte {
	if r.bad || len(r.b) < n {
		r.bad = true
		return make([]byte, min(n, 8))
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *abx) sized() []byte { return r.take(int(binary.BigEndian.Uint16(r.take(2)))) }

func (r *abx) name() string {
	i := int(binary.BigEndian.Uint16(r.take(2)))
	switch {
	case r.bad:
	case i == 0xffff:
		s := string(r.sized())
		if len(r.names) < 0xffff {
			r.names = append(r.names, s)
		}
		return s
	case i < len(r.names):
		return r.names[i]
	}
	r.bad = true
	return ""
}

func (r *abx) value(kind byte) abxValue {
	switch kind {
	case 1, 13:
	case 2:
		return abxValue{text: string(r.sized())}
	case 3:
		return abxValue{text: r.name()}
	case 4, 5:
		return abxValue{bytes: r.sized()}
	case 6, 7:
		return abxValue{num: int64(int32(binary.BigEndian.Uint32(r.take(4))))} //nolint:gosec // Android writes it signed
	case 8, 9:
		return abxValue{num: int64(binary.BigEndian.Uint64(r.take(8)))} //nolint:gosec // Android writes it signed
	case 10:
		r.take(4)
	case 11:
		r.take(8)
	case 12:
		return abxValue{num: 1}
	default:
		r.bad = true
	}
	return abxValue{}
}

// readABX calls open for each tag with its attributes, and shut for its end.
func readABX(b []byte, open func(tag string, a map[string]abxValue), shut func(tag string)) error {
	if len(b) < len(abxMagic) || string(b[:len(abxMagic)]) != abxMagic {
		return ErrArchive
	}
	r := &abx{b: b[len(abxMagic):]}
	var tags []string
	var attrs map[string]abxValue
	begun := func() {
		if attrs != nil {
			open(tags[len(tags)-1], attrs)
			attrs = nil
		}
	}
	for !r.bad && len(r.b) > 0 {
		token := r.take(1)[0]
		event, kind := token&15, token>>4
		if event == abxAttribute {
			name := r.name()
			v := r.value(kind)
			if attrs == nil || len(attrs) == abxAttrs {
				return ErrArchive
			}
			attrs[name] = v
			continue
		}
		begun()
		v := r.value(kind)
		switch event {
		case abxStartTag:
			if len(tags) == abxDepth {
				return ErrArchive
			}
			tags, attrs = append(tags, v.text), map[string]abxValue{}
		case abxEndTag:
			if r.bad || len(tags) == 0 || tags[len(tags)-1] != v.text {
				return ErrArchive
			}
			shut(v.text)
			tags = tags[:len(tags)-1]
		case abxEndDoc:
			if r.bad || len(tags) > 0 {
				return ErrArchive
			}
			return nil
		}
	}
	return ErrArchive
}

// savedApp is what the phone wrote down of an app when the backup was made.
type savedApp struct {
	Version int64    `json:"version"`
	Signers []string `json:"signers"`
}

// appsIn reads the apps that were installed out of Android's packages.xml. Those of the system itself are left out: they
// belong to the image.
func appsIn(b []byte) (map[string]savedApp, error) {
	out, certs := map[string]savedApp{}, map[int64]string{}
	var at []string
	var pkg string
	var app savedApp
	over := false
	err := readABX(b, func(tag string, a map[string]abxValue) {
		at = append(at, tag)
		switch path := strings.Join(at, "/"); {
		case path == "packages/package":
			pkg, app = "", savedApp{Version: a["version"].num}
			if name := a["name"].text; deviceapi.ValidPackage(name) && strings.HasPrefix(a["codePath"].text, "/data/app/") {
				pkg = name
			}
		case tag == "cert" && len(at) > 1 && (at[len(at)-2] == "sigs" || at[len(at)-2] == "pastSigs"):
			i := a["index"].num
			if key := a["key"].bytes; len(key) > 0 {
				sum := sha256.Sum256(key)
				certs[i] = hex.EncodeToString(sum[:])
				over = over || len(certs) > mostCerts
			}
			if path == "packages/package/sigs/cert" && certs[i] != "" && len(app.Signers) < mostSigs {
				app.Signers = append(app.Signers, certs[i])
			}
		}
	}, func(string) {
		if len(at) == 2 && at[1] == "package" && pkg != "" {
			out[pkg] = app
			over = over || len(out) > mostApps
		}
		at = at[:len(at)-1]
	})
	if err == nil && over {
		err = ErrTooLarge
	}
	return out, err
}
