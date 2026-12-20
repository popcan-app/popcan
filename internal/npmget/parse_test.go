package npmget

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestPinsAreExactVersionsOfRegistryPackages(t *testing.T) {
	ok := `{"name":"weather","scripts":{"postinstall":"rm -rf /"},"dependencies":{"openmeteo":"1.2.3","@scope/pkg":"0.0.1-beta.2+b1"}}`
	pins, err := ParsePins([]byte(ok))
	if err != nil || len(pins) != 2 || pins["openmeteo"] != "1.2.3" || pins["@scope/pkg"] != "0.0.1-beta.2+b1" {
		t.Fatalf("got %v, %v", pins, err)
	}
	if got := pins.Names(); strings.Join(got, ",") != "@scope/pkg,openmeteo" {
		t.Fatalf("names %v", got)
	}
	if empty, err := ParsePins([]byte(`{}`)); err != nil || len(empty) != 0 {
		t.Fatalf("no dependencies is no pins, got %v, %v", empty, err)
	}
	bad := map[string]string{
		"range":       `{"dependencies":{"a":"^1.2.3"}}`,
		"tag":         `{"dependencies":{"a":"latest"}}`,
		"url":         `{"dependencies":{"a":"https://x.example/a.tgz"}}`,
		"git":         `{"dependencies":{"a":"github:x/y"}}`,
		"alias":       `{"dependencies":{"a":"npm:b@1.0.0"}}`,
		"file":        `{"dependencies":{"a":"file:../a"}}`,
		"leading v":   `{"dependencies":{"a":"v1.0.0"}}`,
		"leading 0":   `{"dependencies":{"a":"01.0.0"}}`,
		"upper":       `{"dependencies":{"Lodash":"1.0.0"}}`,
		"traversal":   `{"dependencies":{"../a":"1.0.0"}}`,
		"popcan":      `{"dependencies":{"popcan":"1.0.0"}}`,
		"not text":    `{"dependencies":{"a":1}}`,
		"not object":  `[]`,
		"broken":      `{"dependencies":`,
		"two scopes":  `{"dependencies":{"@a/b/c":"1.0.0"}}`,
		"empty scope": `{"dependencies":{"@/b":"1.0.0"}}`,
	}
	for name, src := range bad {
		if _, err := ParsePins([]byte(src)); !errors.Is(err, ErrManifest) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	many := map[string]string{}
	for i := range MaxPackages + 1 {
		many[strings.Repeat("a", i+1)] = "1.0.0"
	}
	b, _ := json.Marshal(map[string]any{"dependencies": many})
	if _, err := ParsePins(b); !errors.Is(err, ErrManifest) {
		t.Fatalf("41 pins pass: %v", err)
	}
	if _, err := ParsePins(bytes.Repeat([]byte(" "), MaxManifest+1)); !errors.Is(err, ErrManifest) {
		t.Fatalf("a large file passes: %v", err)
	}
}

func TestPinsKeyFollowsThePinsOnly(t *testing.T) {
	a := Pins{"a": "1.0.0", "b": "2.0.0"}
	if a.Key() != (Pins{"b": "2.0.0", "a": "1.0.0"}).Key() || a.Key() == (Pins{"a": "1.0.1", "b": "2.0.0"}).Key() {
		t.Fatal("the key is not the pins")
	}
}

func TestModulesOfNodeAndBunCannotBePinned(t *testing.T) {
	for _, name := range []string{"bun", "events", "buffer", "punycode", "ws", "undici", "fs", "string_decoder"} {
		_, err := ParsePins([]byte(`{"dependencies":{"` + name + `":"1.0.0"}}`))
		if !errors.Is(err, ErrManifest) || !strings.Contains(err.Error(), "module of Node or Bun") {
			t.Errorf("%s: %v", name, err)
		}
		if !ValidName(name) {
			t.Errorf("%s is no longer a name the tree may carry", name)
		}
	}
	if _, err := ParsePins([]byte(`{"dependencies":{"eventemitter3":"5.0.1","@scope/events":"1.0.0","bunyan":"1.8.15"}}`)); err != nil {
		t.Fatal(err)
	}
}

func TestTheBuiltinsAreBunsOwn(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("no bun")
	}
	out, err := exec.CommandContext(t.Context(), bun, "-e", `console.log(require("node:module").builtinModules.join("\n"))`).Output()
	if err != nil {
		t.Skip("bun did not run")
	}
	for m := range strings.FieldsSeq(string(out)) {
		m = strings.TrimPrefix(m, "node:")
		if strings.ContainsAny(m, "/:") || !ValidName(m) {
			continue
		}
		if !Builtin(m) {
			t.Errorf("Bun has %s, which is not in builtins", m)
		}
	}
}

func TestVersionsAreOrderedAsSemverSays(t *testing.T) {
	order := []string{"0.0.1", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "1.10.0", "2.0.0"}
	for i := 1; i < len(order); i++ {
		a, _ := ParseVersion(order[i-1])
		b, _ := ParseVersion(order[i])
		if a.Compare(b) >= 0 || b.Compare(a) <= 0 {
			t.Fatalf("%s is not before %s", a, b)
		}
	}
	a, _ := ParseVersion("1.0.0+a")
	b, _ := ParseVersion("1.0.0+b")
	if a.Compare(b) != 0 {
		t.Fatal("build metadata counts")
	}
	for _, s := range []string{"", "1", "1.0", "1.0.0.0", "1.0.0-", "1.0.0-01", "1.0.0-a..b", "1.0.0+", " 1.0.0", "1.0.x", "99999999999999999.0.0"} {
		if _, err := ParseVersion(s); err == nil {
			t.Errorf("%q is a version", s)
		}
	}
}

func TestRangesFollowNpm(t *testing.T) {
	cases := []struct {
		r   string
		in  []string
		out []string
	}{
		{"^1.2.3", []string{"1.2.3", "1.9.9"}, []string{"1.2.2", "2.0.0", "2.0.0-0", "1.3.0-beta"}},
		{"^0.2.3", []string{"0.2.3", "0.2.9"}, []string{"0.3.0", "0.2.2"}},
		{"^0.0.3", []string{"0.0.3"}, []string{"0.0.4"}},
		{"^1.x", []string{"1.0.0", "1.9.0"}, []string{"2.0.0"}},
		{"^0.x", []string{"0.0.1", "0.9.0"}, []string{"1.0.0"}},
		{"^0.0.x", []string{"0.0.9"}, []string{"0.1.0"}},
		{"^1.2.3-beta.2", []string{"1.2.3-beta.2", "1.2.3-beta.4", "1.2.3", "1.5.0"}, []string{"1.2.3-beta.1", "1.2.4-beta.1"}},
		{"~1.2.3", []string{"1.2.3", "1.2.9"}, []string{"1.3.0"}},
		{"~1.2", []string{"1.2.0", "1.2.9"}, []string{"1.3.0"}},
		{"~1", []string{"1.0.0", "1.9.9"}, []string{"2.0.0"}},
		{"~> 1.2.1", []string{"1.2.5"}, []string{"1.3.0"}},
		{"1.2.x", []string{"1.2.0", "1.2.7"}, []string{"1.3.0"}},
		{"1", []string{"1.0.0", "1.5.5"}, []string{"2.0.0"}},
		{"*", []string{"0.0.0", "9.9.9"}, []string{"1.0.0-rc.1"}},
		{"", []string{"3.1.4"}, nil},
		{"1.2.3", []string{"1.2.3"}, []string{"1.2.4"}},
		{"=1.2.3", []string{"1.2.3"}, []string{"1.2.2"}},
		{"v1.2.3", []string{"1.2.3"}, nil},
		{">=1.2.3 <2", []string{"1.2.3", "1.99.0"}, []string{"2.0.0", "1.2.2"}},
		{">= 1.2.3 < 2.0.0", []string{"1.5.0"}, []string{"2.0.0"}},
		{">1.2", []string{"1.3.0"}, []string{"1.2.9"}},
		{"<=1.2", []string{"1.2.9"}, []string{"1.3.0"}},
		{"<1.2", []string{"1.1.9"}, []string{"1.2.0", "1.2.0-beta"}},
		{">x", nil, []string{"1.0.0"}},
		{"1.2.3 - 2.3.4", []string{"1.2.3", "2.3.4"}, []string{"2.3.5"}},
		{"1.2 - 2.3", []string{"1.2.0", "2.3.9"}, []string{"2.4.0", "1.1.9"}},
		{"1.2.3 - 2", []string{"2.9.9"}, []string{"3.0.0"}},
		{"^1.0.0 || ^2.0.0", []string{"1.1.0", "2.1.0"}, []string{"3.0.0"}},
		{"1.x || >=2.5.0 || 5.0.0 - 7.2.3", []string{"1.2.3", "2.5.0", "6.0.0"}, []string{"2.4.0"}},
	}
	for _, c := range cases {
		r, err := ParseRange(c.r)
		if err != nil {
			t.Fatalf("%q: %v", c.r, err)
		}
		for _, s := range c.in {
			if v, _ := ParseVersion(s); !r.Satisfies(v) {
				t.Errorf("%q should hold %s", c.r, s)
			}
		}
		for _, s := range c.out {
			if v, _ := ParseVersion(s); r.Satisfies(v) {
				t.Errorf("%q should not hold %s", c.r, s)
			}
		}
	}
	for _, s := range []string{"latest", "next", "https://x.example/a.tgz", "git+https://x", "file:../a", "npm:b@^1", "workspace:*", "github:a/b", "1.2.3.4", "~a", strings.Repeat("1 || ", 30) + "1", strings.Repeat("x", 300)} {
		if _, err := ParseRange(s); err == nil {
			t.Errorf("%q is a range", s)
		}
	}
}

func TestLicences(t *testing.T) {
	for raw, want := range map[string]bool{
		`"MIT"`: true, `"ISC"`: true, `"BSD-2-Clause"`: true, `"BSD-3-Clause"`: true, `"Apache-2.0"`: true, `"0BSD"`: true,
		`"mit"`: true, `"(MIT OR GPL-3.0)"`: true, `"MIT AND ISC"`: true, `"(MIT AND GPL-3.0) OR Apache-2.0"`: true,
		`"GPL-3.0"`: false, `"MIT AND GPL-3.0"`: false, `"UNLICENSED"`: false, `"SEE LICENSE IN LICENSE"`: false,
		`"Apache-2.0 WITH LLVM-exception"`: false, `"(MIT"`: false, `"MIT)"`: false, `"MIT OR"`: false, `""`: false,
		`{"type":"MIT"}`: true, `{"type":"WTFPL"}`: false, `null`: false, `42`: false,
		`"` + strings.Repeat("(", 40) + "MIT" + strings.Repeat(")", 40) + `"`: false,
	} {
		if _, got := LicenceOK(json.RawMessage(raw), nil); got != want {
			t.Errorf("%s: got %v", raw, got)
		}
	}
	if _, ok := LicenceOK(nil, json.RawMessage(`[{"type":"GPL-2.0"},{"type":"MIT"}]`)); !ok {
		t.Error("one allowed licence of a list is enough")
	}
	if _, ok := LicenceOK(nil, json.RawMessage(`[{"type":"GPL-2.0"}]`)); ok {
		t.Error("a list without an allowed licence passes")
	}
}

func TestAPackumentIsReadAsItStreams(t *testing.T) {
	doc := `{"_id":"a","name":"a","readme":"` + strings.Repeat("x", 1<<20) + `","versions":{"1.0.0":{"name":"a","version":"1.0.0","dependencies":{"b":"^2"},"license":"MIT","dist":{"tarball":"https://r.example/a/-/a-1.0.0.tgz","integrity":"sha512-x"}}},"time":{"created":"2020-01-01T00:00:00.000Z","1.0.0":"2020-01-02T00:00:00.000Z","bad":"yesterday"},"extra":[1,{"x":[2]}]}`
	p, err := DecodePackument(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "a" || p.Versions["1.0.0"].Dependencies["b"] != "^2" || p.Time["1.0.0"].Year() != 2020 || len(p.Time) != 2 {
		t.Fatalf("got %+v", p)
	}
	for name, doc := range map[string]string{
		"not object": `[]`, "cut": `{"name":"a","versions":{`, "bad version": `{"versions":{"1.0.0":[1]}}`,
	} {
		if _, err := DecodePackument(strings.NewReader(doc)); !errors.Is(err, ErrPackument) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	huge := &endless{head: []byte(`{"readme":"`)}
	if _, err := DecodePackument(huge); !errors.Is(err, ErrPackument) {
		t.Fatalf("a document over 64 MiB passes: %v", err)
	}
}

type endless struct {
	head []byte
	at   int
}

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		if e.at < len(e.head) {
			p[i] = e.head[e.at]
		} else {
			p[i] = 'x'
		}
		e.at++
	}
	return len(p), nil
}

type entry struct {
	name string
	body string
	kind byte
	link string
	size int64
}

func tgz(t testing.TB, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		kind := e.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		size := int64(len(e.body))
		if e.size != 0 {
			size = e.size
		}
		h := &tar.Header{Name: e.name, Typeflag: kind, Mode: 0o644, Size: size, Linkname: e.link}
		if kind != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if kind == tar.TypeReg {
			_, _ = tw.Write([]byte(e.body))
			if pad := size - int64(len(e.body)); pad > 0 {
				_, _ = tw.Write(make([]byte, pad))
			}
		}
	}
	_ = tw.Close()
	_ = zw.Close()
	return buf.Bytes()
}

func TestUnpackKeepsTheFilesOfThePackageOnly(t *testing.T) {
	u, err := Unpack(tgz(t, entry{name: "package/", kind: tar.TypeDir}, entry{name: "package/package.json", body: "{}"}, entry{name: "package/lib/a.js", body: "x"}), MaxTree)
	if err != nil || string(u.Files["lib/a.js"]) != "x" || u.Size != 3 {
		t.Fatalf("got %v, %v", u, err)
	}
	pj := entry{name: "package/package.json", body: "{}"}
	refused := map[string][]entry{
		"traversal":   {pj, {name: "package/../../etc/x", body: "x"}},
		"dot dot":     {pj, {name: "package/a/../../x", body: "x"}},
		"absolute":    {pj, {name: "/etc/passwd", body: "x"}},
		"absolute in": {pj, {name: "package//etc/passwd", body: "x"}},
		"backslash":   {pj, {name: "package/a\\..\\x", body: "x"}},
		"symlink":     {pj, {name: "package/link", kind: tar.TypeSymlink, link: "/etc/passwd"}},
		"hard link":   {pj, {name: "package/link", kind: tar.TypeLink, link: "package/package.json"}},
		"device":      {pj, {name: "package/dev", kind: tar.TypeChar}},
		"fifo":        {pj, {name: "package/fifo", kind: tar.TypeFifo}},
		"twice":       {pj, {name: "package/a.js", body: "1"}, {name: "package/a.js", body: "2"}},
		"addon":       {pj, {name: "package/build/Release/x.node", body: "\x7fELF"}},
		"gyp":         {pj, {name: "package/binding.gyp", body: "{}"}},
		"big wasm":    {pj, {name: "package/a.wasm", size: MaxWasm + 1}},
		"nested":      {pj, {name: "package/node_modules/b/index.js", body: "x"}},
		"no manifest": {{name: "package/a.js", body: "x"}},
		"no folder":   {{name: "package.json", body: "{}"}},
		"over budget": {pj, {name: "package/big.js", size: MaxTree}},
	}
	for name, es := range refused {
		if _, err := Unpack(tgz(t, es...), MaxTree); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := Unpack(tgz(t, pj, entry{name: "package/a.wasm", size: MaxWasm}), MaxTree); err != nil {
		t.Errorf("WebAssembly of 2 MiB is refused: %v", err)
	}
	if _, err := Unpack([]byte("not gzip"), MaxTree); !errors.Is(err, ErrTarball) {
		t.Errorf("got %v", err)
	}
}

func TestOnlyCodeGoesToTheBundler(t *testing.T) {
	u := Unpacked{Files: map[string][]byte{"package.json": nil, "a.js": nil, "a.d.ts": nil, "a.js.map": nil, "README.md": nil, ".npmrc": nil, ".github/x.js": nil, "w.wasm": nil, "x.cjs": nil}}
	got := map[string][]byte{}
	forBundle("@s/a", u, got)
	want := []string{"node_modules/@s/a/a.js", "node_modules/@s/a/package.json", "node_modules/@s/a/w.wasm", "node_modules/@s/a/x.cjs"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for _, p := range want {
		if _, ok := got[p]; !ok {
			t.Errorf("missing %s", p)
		}
	}
}
