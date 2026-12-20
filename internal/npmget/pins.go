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

// builtins are the modules Node and Bun bring themselves (Bun's builtinModules, without node: and subpaths): Bun
// always loads its own, so a pin of one could never be imported. A package of the tree may still carry such a name.
var builtins = map[string]bool{
	"assert": true, "async_hooks": true, "buffer": true, "bun": true, "child_process": true, "cluster": true,
	"console": true, "constants": true, "crypto": true, "dgram": true, "diagnostics_channel": true, "dns": true,
	"domain": true, "events": true, "fs": true, "http": true, "http2": true, "https": true, "inspector": true,
	"module": true, "net": true, "os": true, "path": true, "perf_hooks": true, "process": true, "punycode": true,
	"querystring": true, "readline": true, "repl": true, "sqlite": true, "stream": true, "string_decoder": true,
	"sys": true, "test": true, "timers": true, "tls": true, "trace_events": true, "tty": true, "undici": true,
	"url": true, "util": true, "v8": true, "vm": true, "wasi": true, "worker_threads": true, "ws": true, "zlib": true,
}

// Builtin says whether name is a module of Node or Bun, which a module may not pin.
func Builtin(name string) bool { return builtins[name] }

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
		if Builtin(name) {
			return nil, fmt.Errorf("%w: %s is a module of Node or Bun, which Bun always loads itself; import it without a pin", ErrManifest, name)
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

func clipText(s string) string {
	if len(s) > 80 {
		s = s[:80]
	}
	return strings.ToValidUTF8(s, "")
}
