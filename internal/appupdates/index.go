package appupdates

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"path"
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
	} `json:"manifest"`
}

type rawPackage struct {
	Versions map[string]rawVersion `json:"versions"`
}

func DecodeIndex(r io.Reader, wanted map[string]bool) (map[string][]Version, error) {
	dec := json.NewDecoder(io.LimitReader(r, MaxIndexBytes))
	out := map[string][]Version{}
	if err := expectDelim(dec, '{'); err != nil {
		return nil, err
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, ErrIndex
		}
		if key != "packages" {
			if err := skip(dec); err != nil {
				return nil, err
			}
			continue
		}
		if err := expectDelim(dec, '{'); err != nil {
			return nil, err
		}
		for n := 0; dec.More(); n++ {
			if n >= MaxPackages {
				return nil, ErrIndex
			}
			tok, err := dec.Token()
			name, ok := tok.(string)
			if err != nil || !ok {
				return nil, ErrIndex
			}
			if !wanted[name] || !deviceapi.ValidPackage(name) {
				if err := skip(dec); err != nil {
					return nil, err
				}
				continue
			}
			var p rawPackage
			if err := dec.Decode(&p); err != nil {
				return nil, ErrIndex
			}
			out[name] = versionsOf(name, p)
		}
		if err := expectDelim(dec, '}'); err != nil {
			return nil, err
		}
	}
	return out, expectDelim(dec, '}')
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
