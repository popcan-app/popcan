package local_test

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/speech/local"
)

const probe = "AGFzbQEAAAA="

func about(name string, b []byte) obj {
	return obj{"file": name, "bytes": len(b), "sha256": sum(b)}
}

func with(a obj, more obj) obj {
	maps.Copy(a, more)
	return a
}

// forBrowsers is what an image of a version carries for a browser.
func forBrowsers(t *testing.T, version string, change func(l obj, files map[string][]byte)) map[string][]byte {
	t.Helper()
	files := map[string][]byte{"hear.js": []byte("worker " + version), "hear-relaxed.wasm": []byte("fast " + version), "hear-simd.wasm": []byte("plain " + version), "clip-en-de.s16": []byte("en clip"), "clip-lt.s16": []byte("lt clip")}
	l := obj{
		"format": 1, "version": version, "worker": about("hear.js", files["hear.js"]),
		"programs": []obj{with(about("hear-relaxed.wasm", files["hear-relaxed.wasm"]), obj{"probe": probe}), with(about("hear-simd.wasm", files["hear-simd.wasm"]), obj{"probe": probe})},
		"clips": []obj{
			with(about("clip-en-de.s16", files["clip-en-de.s16"]), obj{"model": "en-de", "language": "en", "text": "Good morning."}),
			with(about("clip-lt.s16", files["clip-lt.s16"]), obj{"model": "lt", "language": "lt", "text": "Labas rytas."}),
		},
	}
	if change != nil {
		change(l, files)
	}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	files[local.BrowserList] = b
	return files
}

func (w *world) browsers(image string, files map[string][]byte) {
	if w.box.Browsers == nil {
		w.box.Browsers = map[string]map[string][]byte{}
	}
	w.box.Browsers[image] = files
}

func (w *world) content(sum string) (string, string) {
	w.t.Helper()
	f, kind, err := w.m.OpenOffered(sum)
	if errors.Is(err, local.ErrNotFound) {
		return "", ""
	}
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(b), kind
}

func TestADeviceGetsTheFilesOfTheOwnersLanguagesAlone(t *testing.T) {
	w := newWorld(t)
	w.browsers(oldImage, forBrowsers(t, "1.0.0", nil))
	if o := w.m.Offered(); o.Worker != nil || len(o.Programs) != 0 || len(o.Models) != 0 || o.Programs == nil || o.Models == nil {
		t.Fatalf("%+v", o)
	}
	w.mustAdd(nil, "en")
	check := func(when string) {
		t.Helper()
		o := w.m.Offered()
		if o.Worker == nil || len(o.Programs) != 2 || !slices.Equal(o.Programs[0].Needs, []string{"relaxed-simd"}) || o.Programs[1].Needs == nil || len(o.Programs[1].Needs) != 0 || o.Programs[0].Probe != probe {
			t.Fatalf("%s: %+v", when, o)
		}
		if len(o.Models) != 2 || o.Models[0].Name != "vad" || o.Models[0].Clip != nil || o.Models[1].Name != "en-de" {
			t.Fatalf("%s: %+v", when, o.Models)
		}
		m := o.Models[1]
		if len(m.Languages) != 1 || m.Languages[0].Code != "en" || m.Clip == nil || m.Clip.Text != "Good morning." || len(m.Files) != 1 {
			t.Fatalf("%s: %+v", when, m)
		}
		for sum, want := range map[string][2]string{
			o.Worker.SHA256: {"worker 1.0.0", local.TypeWorker}, o.Programs[1].SHA256: {"plain 1.0.0", "application/wasm"},
			m.Clip.SHA256: {"en clip", "application/octet-stream"}, o.Models[0].Files[0].SHA256: {"vad", "application/octet-stream"},
		} {
			if b, kind := w.content(sum); b != want[0] || kind != want[1] {
				t.Fatalf("%s: %q %q, not %q", when, b, kind, want)
			}
		}
	}
	check("added")
	w.restart()
	check("after a restart")
	voice := sum([]byte("amy speaks"))
	if _, err := os.Stat(filepath.Join(w.dir, "files", voice)); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{voice, sum([]byte("lt clip")), sum([]byte("lt hears")), sum([]byte("nothing")), "", "..", "../files/" + voice, "browser.json", strings.ToUpper(w.m.Offered().Worker.SHA256)} {
		if b, _ := w.content(s); b != "" {
			t.Errorf("%q gives %q", s, b)
		}
	}
	w.mustAdd([]string{"kind"}, "de")
	if m := w.m.Offered().Models[1]; len(m.Languages) != 2 || m.Languages[1].Code != "de" {
		t.Fatalf("%+v", m)
	}
	if err := w.m.Remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	if o := w.m.Offered(); o.Worker != nil || w.kept("browser") != 0 {
		t.Fatalf("%+v", o)
	}
}

func TestANewVersionBringsItsOwnFiles(t *testing.T) {
	w := newWorld(t)
	w.browsers(oldImage, forBrowsers(t, "1.0.0", nil))
	w.mustAdd(nil, "en")
	old := w.m.Offered().Worker.SHA256
	w.box.Remote[newImage] = w.list("1.1.0", nil)
	w.browsers(newImage, forBrowsers(t, "1.1.0", nil))
	w.rel = release{version: "1.1.0", image: newImage}
	w.update(local.Done)
	if b, _ := w.content(w.m.Offered().Worker.SHA256); b != "worker 1.1.0" {
		t.Fatalf("%q", b)
	}
	if b, _ := w.content(old); b != "" || w.kept("browser") != 1 {
		t.Fatal("the files of the old version stay")
	}
}

func TestWithoutGoodFilesTheServerStillHears(t *testing.T) {
	for name, change := range map[string]func(l obj, files map[string][]byte){
		"nothing":             nil,
		"another version":     func(l obj, _ map[string][]byte) { l["version"] = "9.9.9" },
		"another format":      func(l obj, _ map[string][]byte) { l["format"] = 2 },
		"a changed program":   func(_ obj, files map[string][]byte) { files["hear-simd.wasm"] = []byte("evil 1.0.0!") },
		"a missing clip":      func(_ obj, files map[string][]byte) { delete(files, "clip-lt.s16") },
		"a way out":           func(l obj, _ map[string][]byte) { l["worker"].(obj)["file"] = "../sets/x" },
		"a hidden name":       func(l obj, _ map[string][]byte) { l["worker"].(obj)["file"] = ".hear" },
		"a huge file":         func(l obj, _ map[string][]byte) { l["worker"].(obj)["bytes"] = local.MaxBrowserFile + 1 },
		"no programs":         func(l obj, _ map[string][]byte) { l["programs"] = []obj{} },
		"a probe of nothing":  func(l obj, _ map[string][]byte) { l["programs"].([]obj)[0]["probe"] = "AAAA" },
		"a clip of no model":  func(l obj, _ map[string][]byte) { l["clips"].([]obj)[0]["model"] = "fr" },
		"two clips of one":    func(l obj, _ map[string][]byte) { l["clips"].([]obj)[0]["model"] = "lt" },
		"a clip of two lines": func(l obj, _ map[string][]byte) { l["clips"].([]obj)[0]["text"] = "a\nb" },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			if change != nil {
				w.browsers(oldImage, forBrowsers(t, "1.0.0", change))
			}
			w.mustAdd(nil, "en")
			if o := w.m.Offered(); o.Worker != nil || len(o.Programs)+len(o.Models) != 0 || w.kept("browser") != 0 {
				t.Fatalf("%+v", o)
			}
			if u := w.m.Understood(); !slices.Equal(u, []string{"en"}) {
				t.Fatal(u)
			}
		})
	}
}

func TestTheClipOfAModelNeedsNoLanguageOfTheOwner(t *testing.T) {
	w := newWorld(t)
	w.browsers(oldImage, forBrowsers(t, "1.0.0", func(l obj, _ map[string][]byte) { l["clips"].([]obj)[0]["language"] = "de" }))
	w.mustAdd(nil, "en")
	o := w.m.Offered()
	if len(o.Models) != 2 || len(o.Models[1].Languages) != 1 || o.Models[1].Languages[0].Code != "en" || o.Models[1].Clip.Language != "de" {
		t.Fatalf("%+v", o.Models)
	}
}
