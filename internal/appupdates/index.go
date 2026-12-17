package appupdates

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math"
	"path"
	"runtime"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxIndexBytes   = 128 << 20
	MaxEntryBytes   = 64 << 10
	MaxPackages     = 50_000
	maxVersions     = 200
	maxPermissions  = 300
	maxSigners      = 8
	MaxAPKBytes     = 1 << 30
	deviceSDK       = 36
	maxFileNameSize = 1024
	// MaxPackageBytes caps the entry of one package or of the repository, which is held in memory while it is read.
	MaxPackageBytes = 8 << 20
)

var ErrIndex = errors.New("appupdates: malformed index")

type Entry struct {
	Index struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	} `json:"index"`
}

type Version struct {
	Package     string   `json:"package"`
	VersionCode int64    `json:"versionCode"`
	VersionName string   `json:"versionName,omitempty"`
	File        string   `json:"-"`
	SHA256      string   `json:"sha256"`
	Size        int64    `json:"size"`
	Signers     []string `json:"signers"`
	Permissions []string `json:"permissions"`
	ABIs        []string `json:"abis,omitempty" doc:"The processors the file has code for; empty runs everywhere"`
}

func DecodeEntry(r io.Reader) (Entry, error) {
	var e Entry
	if err := json.NewDecoder(io.LimitReader(r, MaxEntryBytes)).Decode(&e); err != nil {
		return Entry{}, ErrIndex
	}
	if !validFile(e.Index.Name) || !validHash(e.Index.SHA256) || e.Index.Size <= 0 || e.Index.Size > MaxIndexBytes {
		return Entry{}, ErrIndex
	}
	e.Index.SHA256 = strings.ToLower(e.Index.SHA256)
	return e, nil
}

func validHash(h string) bool {
	if len(h) != 64 {
		return false
	}
	_, err := hex.DecodeString(h)
	return err == nil
}

func validFile(name string) bool {
	if name == "" || len(name) > maxFileNameSize || !strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return false
	}
	if path.Clean(name) != name {
		return false
	}
	for _, r := range name {
		if r < 0x21 || r == 0x7f || r == '?' || r == '#' || r == '%' {
			return false
		}
	}
	return true
}

type rawVersion struct {
	File struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	} `json:"file"`
	Manifest struct {
		VersionName string `json:"versionName"`
		VersionCode int64  `json:"versionCode"`
		UsesSdk     *struct {
			MinSdkVersion int `json:"minSdkVersion"`
		} `json:"usesSdk"`
		Signer *struct {
			SHA256 []string `json:"sha256"`
		} `json:"signer"`
		UsesPermission []struct {
			Name string `json:"name"`
		} `json:"usesPermission"`
		NativeCode []string `json:"nativecode"`
	} `json:"manifest"`
}

type rawPackage struct {
	Versions map[string]rawVersion `json:"versions"`
}

// Sink takes the index piece by piece. What it got counts only once ReadIndex returned without an error.
type Sink struct {
	Repo    func(raw json.RawMessage) error
	Package func(name string, raw json.RawMessage) error
	// Wants skips packages without holding them in memory.
	Wants func(name string) bool
}

type meter struct {
	r    io.Reader
	left int64
}

func (m *meter) Read(p []byte) (int, error) {
	if m.left <= 0 {
		return 0, ErrIndex
	}
	if int64(len(p)) > m.left {
		p = p[:m.left]
	}
	n, err := m.r.Read(p)
	m.left -= int64(n)
	return n, err
}

// WalkIndex reads an index v2 as a stream and holds one entry of at most MaxPackageBytes in memory at a time.
func WalkIndex(r io.Reader, sink Sink) error {
	const all = math.MaxInt64
	m := &meter{r: io.LimitReader(r, MaxIndexBytes), left: all}
	dec := json.NewDecoder(m)
	value := func() (json.RawMessage, error) {
		var raw json.RawMessage
		m.left = MaxPackageBytes
		err := dec.Decode(&raw)
		m.left = all
		if err != nil {
			return nil, ErrIndex
		}
		return raw, nil
	}
	if err := expectDelim(dec, '{'); err != nil {
		return err
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return ErrIndex
		}
		if key == "repo" && sink.Repo != nil {
			raw, err := value()
			if err == nil {
				err = sink.Repo(raw)
			}
			if err != nil {
				return err
			}
			continue
		}
		if key != "packages" {
			if err := skip(dec); err != nil {
				return err
			}
			continue
		}
		if err := expectDelim(dec, '{'); err != nil {
			return err
		}
		for n := 0; dec.More(); n++ {
			if n >= MaxPackages {
				return ErrIndex
			}
			tok, err := dec.Token()
			name, ok := tok.(string)
			if err != nil || !ok {
				return ErrIndex
			}
			if !deviceapi.ValidPackage(name) || sink.Wants != nil && !sink.Wants(name) {
				if err := skip(dec); err != nil {
					return err
				}
				continue
			}
			raw, err := value()
			if err == nil {
				err = sink.Package(name, raw)
			}
			if err != nil {
				return err
			}
		}
		if err := expectDelim(dec, '}'); err != nil {
			return err
		}
	}
	return expectDelim(dec, '}')
}

func DecodeIndex(r io.Reader, wanted map[string]bool) (map[string][]Version, error) {
	out := map[string][]Version{}
	err := WalkIndex(r, versionSink(wanted, out))
	if err != nil {
		return nil, err
	}
	return out, nil
}

func versionSink(wanted map[string]bool, out map[string][]Version) Sink {
	return Sink{
		Wants: func(name string) bool { return wanted[name] },
		Package: func(name string, raw json.RawMessage) error {
			vs, err := Versions(name, raw)
			if err == nil {
				out[name] = vs
			}
			return err
		},
	}
}

// Versions reads the builds of one package entry, highest first.
func Versions(pkg string, raw json.RawMessage) ([]Version, error) {
	var p rawPackage
	if json.Unmarshal(raw, &p) != nil {
		return nil, ErrIndex
	}
	return versionsOf(pkg, p), nil
}

func versionsOf(pkg string, p rawPackage) []Version {
	var vs []Version
	for _, k := range slices.Sorted(maps.Keys(p.Versions)) {
		rv := p.Versions[k]
		m := rv.Manifest
		if m.VersionCode <= 0 || !validFile(rv.File.Name) || !validHash(rv.File.SHA256) || rv.File.Size <= 0 || rv.File.Size > MaxAPKBytes {
			continue
		}
		if m.UsesSdk != nil && m.UsesSdk.MinSdkVersion > deviceSDK {
			continue
		}
		v := Version{Package: pkg, VersionCode: m.VersionCode, VersionName: textcap.Line(m.VersionName, 64), File: rv.File.Name, SHA256: strings.ToLower(rv.File.SHA256), Size: rv.File.Size, Signers: []string{}, Permissions: []string{}}
		if m.Signer != nil {
			for _, s := range m.Signer.SHA256 {
				if validHash(s) && len(v.Signers) < maxSigners {
					v.Signers = append(v.Signers, strings.ToLower(s))
				}
			}
		}
		for _, perm := range m.UsesPermission {
			if len(v.Permissions) < maxPermissions && validPermission(perm.Name) {
				v.Permissions = append(v.Permissions, perm.Name)
			}
		}
		for _, abi := range m.NativeCode {
			if len(v.ABIs) < 8 && slices.Contains(KnownABIs, abi) && !slices.Contains(v.ABIs, abi) {
				v.ABIs = append(v.ABIs, abi)
			}
		}
		if len(m.NativeCode) > 0 && len(v.ABIs) == 0 {
			continue
		}
		slices.Sort(v.ABIs)
		slices.Sort(v.Permissions)
		v.Permissions = slices.Compact(v.Permissions)
		vs = append(vs, v)
	}
	slices.SortStableFunc(vs, func(a, b Version) int {
		if a.VersionCode != b.VersionCode {
			return int(b.VersionCode - a.VersionCode)
		}
		return strings.Compare(a.SHA256, b.SHA256)
	})
	if len(vs) > maxVersions {
		vs = vs[:maxVersions]
	}
	return vs
}

func validPermission(p string) bool {
	if p == "" || len(p) > 256 {
		return false
	}
	for _, r := range p {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '.' && r != '_' {
			return false
		}
	}
	return true
}

func expectDelim(dec *json.Decoder, d json.Delim) error {
	tok, err := dec.Token()
	if err != nil || tok != d {
		return ErrIndex
	}
	return nil
}

func skip(dec *json.Decoder) error {
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return ErrIndex
		}
		switch tok {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

var KnownABIs = []string{"arm64-v8a", "armeabi", "armeabi-v7a", "mips", "mips64", "x86", "x86_64"}

// Runs says whether a file runs on a phone with this server's processor. Files without native code run everywhere.
func Runs(arch string, abis []string) bool {
	if len(abis) == 0 {
		return true
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch arch {
	case "arm64":
		return slices.Contains(abis, "arm64-v8a")
	case "amd64":
		return slices.Contains(abis, "x86_64")
	}
	return true
}

func running(arch string, vs []Version) []Version {
	return slices.DeleteFunc(slices.Clone(vs), func(v Version) bool { return !Runs(arch, v.ABIs) })
}

func Best(vs []Version, installedCode int64, signers []string) (Version, bool) {
	for _, v := range vs {
		if v.VersionCode <= installedCode {
			return Version{}, false
		}
		if len(signers) > 0 && !slices.ContainsFunc(v.Signers, func(s string) bool { return slices.Contains(signers, s) }) {
			continue
		}
		return v, true
	}
	return Version{}, false
}
