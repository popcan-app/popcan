package npmget

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	// MaxPackument is the largest registry document of one package that is read.
	MaxPackument = 64 << 20
	maxVersions  = 20_000
	maxDeps      = 1_000
)

var ErrPackument = fmt.Errorf("%w: the registry's document of a package cannot be read", ErrRefused)

// Manifest is what the registry says of one version of a package: only what resolving and vetting need.
type Manifest struct {
	Name                 string                     `json:"name"`
	Version              string                     `json:"version"`
	Dependencies         map[string]string          `json:"dependencies"`
	PeerDependencies     map[string]string          `json:"peerDependencies"`
	PeerDependenciesMeta map[string]json.RawMessage `json:"peerDependenciesMeta"`
	OptionalDependencies map[string]string          `json:"optionalDependencies"`
	BundleDependencies   json.RawMessage            `json:"bundleDependencies"`
	BundledDependencies  json.RawMessage            `json:"bundledDependencies"`
	Scripts              map[string]json.RawMessage `json:"scripts"`
	GypFile              json.RawMessage            `json:"gypfile"`
	Binary               json.RawMessage            `json:"binary"`
	HasInstallScript     bool                       `json:"hasInstallScript"`
	License              json.RawMessage            `json:"license"`
	Licenses             json.RawMessage            `json:"licenses"`
	Dist                 struct {
		Tarball   string `json:"tarball"`
		Integrity string `json:"integrity"`
	} `json:"dist"`
}

// Packument is the registry's document of a package: its versions and when each was published.
type Packument struct {
	Name     string
	Versions map[string]*Manifest
	Time     map[string]time.Time
}

type capped struct {
	r    io.Reader
	left int64
}

func (c *capped) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, fmt.Errorf("%w: larger than 64 MiB", ErrPackument)
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

// DecodePackument reads a registry document as it streams, keeping one version at a time in memory.
func DecodePackument(r io.Reader) (*Packument, error) {
	d := json.NewDecoder(&capped{r: r, left: MaxPackument})
	out := &Packument{Versions: map[string]*Manifest{}, Time: map[string]time.Time{}}
	if err := open(d, '{'); err != nil {
		return nil, err
	}
	for d.More() {
		key, err := text(d)
		if err != nil {
			return nil, err
		}
		switch key {
		case "name":
			if err := d.Decode(&out.Name); err != nil {
				return nil, bad(err)
			}
		case "versions":
			if err := out.versions(d); err != nil {
				return nil, err
			}
		case "time":
			if err := out.times(d); err != nil {
				return nil, err
			}
		default:
			if err := skip(d); err != nil {
				return nil, err
			}
		}
	}
	if _, err := d.Token(); err != nil {
		return nil, bad(err)
	}
	return out, nil
}

func (p *Packument) versions(d *json.Decoder) error {
	if err := open(d, '{'); err != nil {
		return err
	}
	for d.More() {
		v, err := text(d)
		if err != nil {
			return err
		}
		if len(p.Versions) >= maxVersions {
			return fmt.Errorf("%w: more than %d versions", ErrPackument, maxVersions)
		}
		m := &Manifest{}
		if err := d.Decode(m); err != nil {
			return bad(err)
		}
		if len(m.Dependencies)+len(m.PeerDependencies)+len(m.OptionalDependencies) > maxDeps {
			return fmt.Errorf("%w: %s has too many dependencies", ErrPackument, clipText(v))
		}
		p.Versions[v] = m
	}
	_, err := d.Token()
	return bad(err)
}

func (p *Packument) times(d *json.Decoder) error {
	if err := open(d, '{'); err != nil {
		return err
	}
	for d.More() {
		k, err := text(d)
		if err != nil {
			return err
		}
		var at string
		if err := d.Decode(&at); err != nil {
			return bad(err)
		}
		if len(p.Time) >= maxVersions+2 {
			return fmt.Errorf("%w: too many times", ErrPackument)
		}
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			p.Time[k] = t
		}
	}
	_, err := d.Token()
	return bad(err)
}

func open(d *json.Decoder, want json.Delim) error {
	t, err := d.Token()
	if err != nil {
		return bad(err)
	}
	if t != want {
		return fmt.Errorf("%w: expected %v", ErrPackument, want)
	}
	return nil
}

func text(d *json.Decoder) (string, error) {
	t, err := d.Token()
	if err != nil {
		return "", bad(err)
	}
	s, ok := t.(string)
	if !ok {
		return "", fmt.Errorf("%w: expected a key", ErrPackument)
	}
	return s, nil
}

// skip passes over one value token by token, so a long readme is never held whole.
func skip(d *json.Decoder) error {
	depth := 0
	for {
		t, err := d.Token()
		if err != nil {
			return bad(err)
		}
		switch t {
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

func bad(err error) error {
	if err == nil || errors.Is(err, ErrPackument) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrPackument, clipText(err.Error()))
}
