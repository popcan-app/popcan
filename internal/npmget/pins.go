package npmget

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

const (
	// MaxPackages is the most packages one module's tree may hold, its pins and what they depend on.
	MaxPackages = 40
	// MaxManifest is the largest package.json of a module that is read.
	MaxManifest = 64 << 10
	maxName     = 214
	// NeedPrefix starts the need every function of a module gets for each package of its lock: npm:<name>@<version>.
	NeedPrefix = "npm:"
	// rules names the vet rules; a change of them makes every lock new.
	rules = "npmget/1"
)

var (
	ErrManifest = errors.New("npmget: package.json")
	nameRe      = regexp.MustCompile(`^(@[a-z0-9~-][a-z0-9._~-]*/)?[a-z0-9~-][a-z0-9._~-]*$`)
)

// Pins are the packages a widget module imports, each at one exact version.
type Pins map[string]string

// ValidName says whether s is a package name of the registry that a module may import.
func ValidName(s string) bool {
	return len(s) <= maxName && nameRe.MatchString(s) && !strings.HasPrefix(s, "popcan")
}

// ParsePins reads the dependencies of a module's package.json. Only exact versions are pins; every other
// field is ignored and nothing of it runs.
func ParsePins(src []byte) (Pins, error) {
	if len(src) > MaxManifest {
		return nil, fmt.Errorf("%w: larger than 64 KiB", ErrManifest)
	}
	var m struct {
		Dependencies map[string]json.RawMessage `json:"dependencies"`
	}
	d := json.NewDecoder(bytes.NewReader(src))
	if err := d.Decode(&m); err != nil {
		return nil, fmt.Errorf("%w: must be a JSON object", ErrManifest)
	}
	if len(m.Dependencies) > MaxPackages {
		return nil, fmt.Errorf("%w: more than %d dependencies", ErrManifest, MaxPackages)
	}
	out := Pins{}
	for _, name := range slices.Sorted(maps.Keys(m.Dependencies)) {
		if !ValidName(name) {
			return nil, fmt.Errorf("%w: %q is not a package of the registry", ErrManifest, clipText(name))
		}
		var v string
		if json.Unmarshal(m.Dependencies[name], &v) != nil {
			return nil, fmt.Errorf("%w: the version of %s must be text", ErrManifest, name)
		}
		if _, err := ParseVersion(v); err != nil {
			return nil, fmt.Errorf("%w: %s must name one exact version such as 1.2.3, not %q", ErrManifest, name, clipText(v))
		}
		out[name] = v
	}
	return out, nil
}

// Key names the pins and the vet rules: a lock is made once per key and kept.
func (p Pins) Key() string {
	b, _ := json.Marshal(map[string]any{"rules": rules, "pins": map[string]string(p)})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Names are the pinned packages in order: what a module may import.
func (p Pins) Names() []string { return slices.Sorted(maps.Keys(p)) }

// Need is the need a function gets for one package of its module's lock.
func Need(name, version string) string { return NeedPrefix + name + "@" + version }

// ValidNeed says whether n is a need for a package: npm:<name>@<exact version>.
func ValidNeed(n string) bool {
	rest, ok := strings.CutPrefix(n, NeedPrefix)
	if !ok {
		return false
	}
	at := strings.LastIndexByte(rest, '@')
	if at <= 0 {
		return false
	}
	_, err := ParseVersion(rest[at+1:])
	return ValidName(rest[:at]) && err == nil
}

func clipText(s string) string {
	if len(s) > 80 {
		s = s[:80]
	}
	return strings.ToValidUTF8(s, "")
}
