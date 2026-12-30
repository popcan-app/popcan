package local

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/textcap"
)

// ErrNoBrowser is an image without files for a browser.
var ErrNoBrowser = errors.New("speech: this version has nothing for a browser")

const (
	TypeWorker  = "text/javascript; charset=utf-8"
	typeProgram = "application/wasm"
	typeOther   = "application/octet-stream"

	// BrowserList is the list among the files for a browser, MaxBrowserFile the longest of them and MaxBrowser all together.
	BrowserList    = "browser.json"
	MaxBrowserFile = 16 << 20
	MaxBrowser     = 64 << 20

	maxBuilds = 2
	maxProbe  = 2 << 10
	maxText   = 4000
	needRelax = "relaxed-simd"
)

// Asset is a file for a device, fetched by its checksum.
type Asset struct {
	File   string `json:"file"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Build is one build of the recogniser for a browser.
type Build struct {
	Asset
	Needs []string `json:"needs" enum:"relaxed-simd" doc:"What a device must have beyond plain SIMD"`
	Probe string   `json:"probe" doc:"A tiny WebAssembly module in Base64. Take the first build whose probe passes WebAssembly.validate"`
}

type DeviceLanguage struct {
	Code  string   `json:"code" doc:"As the settings know it"`
	Codes []string `json:"codes" doc:"As the program knows it"`
}

type Clip struct {
	Asset
	Language string `json:"language" doc:"One of codes, for the program"`
	Text     string `json:"text" doc:"What the program has to write for it"`
}

type DeviceModel struct {
	Name      string           `json:"name"`
	Kind      string           `json:"kind" enum:"recognizer,speech,language" doc:"speech finds voices and language guesses the language; both belong to every recognizer"`
	Languages []DeviceLanguage `json:"languages,omitempty" doc:"Of a recognizer: those the owner has. When two know a language the first counts"`
	Files     []Asset          `json:"files"`
	Clip      *Clip            `json:"clip,omitempty" doc:"Of a recognizer: 16 kHz mono PCM16 little-endian, for the trial of a device"`
}

// Offered is what a device can fetch to write speech down itself.
type Offered struct {
	Worker   *Asset
	Programs []Build
	Models   []DeviceModel
}

// browser is what a version of the program brings for a browser.
type browser struct {
	Format   int     `json:"format"`
	Version  string  `json:"version"`
	Worker   Asset   `json:"worker"`
	Programs []Build `json:"programs"`
	Clips    []struct {
		Clip
		Model string `json:"model"`
	} `json:"clips"`
}

func (a Asset) good() bool {
	return listName.MatchString(a.File) && a.File != BrowserList && a.Bytes > 0 && a.Bytes <= MaxBrowserFile && listSum.MatchString(a.SHA256)
}

// parseBrowser reads browser.json of the image that carries l.
func parseBrowser(b []byte, l *List) (*browser, error) {
	var out browser
	if len(b) > MaxList || json.Unmarshal(b, &out) != nil || out.Format != 1 || out.Version != l.Version || !out.Worker.good() ||
		len(out.Programs) == 0 || len(out.Programs) > maxBuilds || len(out.Clips) > maxModels {
		return nil, ErrInvalid
	}
	for i := range out.Programs {
		p := &out.Programs[i]
		wasm, err := base64.StdEncoding.DecodeString(p.Probe)
		if !p.good() || err != nil || len(wasm) > maxProbe || !strings.HasPrefix(string(wasm), "\x00asm") {
			return nil, ErrInvalid
		}
		// The best comes first and the last one runs everywhere.
		p.Needs = []string{}
		if i < len(out.Programs)-1 {
			p.Needs = []string{needRelax}
		}
	}
	seen := map[string]bool{}
	for _, c := range out.Clips {
		if !c.good() || seen[c.Model] || l.models[c.Model] == nil || !words(c.Language) || c.Text == "" || textcap.Line(c.Text, maxText) != c.Text {
			return nil, ErrInvalid
		}
		seen[c.Model] = true
	}
	return &out, nil
}

func (b *browser) assets() []Asset {
	out := []Asset{b.Worker}
	for _, p := range b.Programs {
		out = append(out, p.Asset)
	}
	for _, c := range b.Clips {
		out = append(out, c.Asset)
	}
	return out
}

func (b *browser) clip(model string) *Clip {
	for _, c := range b.Clips {
		if c.Model == model {
			return &c.Clip
		}
	}
	return nil
}

func same(path string, a Asset) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, a.Bytes+1))
	return err == nil && n == a.Bytes && hex.EncodeToString(h.Sum(nil)) == a.SHA256
}

func (d folders) browser(version string) string { return d.at(dirBrowser, version) }

// readBrowser gives the files for a browser that lie here, or nothing.
func (d folders) readBrowser(l *List) *browser {
	b, err := os.ReadFile(filepath.Join(d.browser(l.Version), BrowserList))
	if err != nil {
		return nil
	}
	out, err := parseBrowser(b, l)
	if err != nil {
		return nil
	}
	return out
}

// unpack takes the files for a browser out of an image. Without them the server hears as before, so no job fails for it.
func (m *Manager) unpack(ctx context.Context, image string, l *List, fresh bool) {
	if !fresh && m.d.readBrowser(l) != nil {
		return
	}
	err := errors.Join(os.RemoveAll(m.d.browser(l.Version)), m.unpacked(ctx, image, l))
	if err != nil && !errors.Is(err, ErrNoBrowser) && ctx.Err() == nil {
		m.o.Log.Warn("devices cannot write speech down themselves", "err", err)
	}
}

func (m *Manager) unpacked(ctx context.Context, image string, l *List) error {
	part, to := m.d.at(dirParts, "browser"), m.d.browser(l.Version)
	defer func() { _ = os.RemoveAll(part) }()
	if err := errors.Join(os.RemoveAll(part), os.Mkdir(part, 0o755)); err != nil {
		return err
	}
	if err := m.o.Programs.Browser(ctx, image, part); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(part, BrowserList))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNoBrowser
	}
	if err != nil {
		return err
	}
	list, err := parseBrowser(b, l)
	if err != nil {
		return err
	}
	for _, a := range list.assets() {
		if !same(filepath.Join(part, a.File), a) {
			return errChanged
		}
	}
	return os.Rename(part, to)
}

func assets(files []file) []Asset {
	out := make([]Asset, len(files))
	for i, f := range files {
		out[i] = Asset{File: f.File, Bytes: f.Bytes, SHA256: f.SHA256}
	}
	return out
}

func (g *listLanguage) codes() []string {
	if len(g.Understood.Codes) == 0 {
		return []string{g.Code}
	}
	return slices.Clone(g.Understood.Codes)
}

// Offered names the files for the languages the owner has, or none.
func (m *Manager) Offered() Offered {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.offered()
}

func (m *Manager) offered() Offered {
	none := Offered{Programs: []Build{}, Models: []DeviceModel{}}
	if m.browser == nil {
		return none
	}
	var hears []DeviceModel
	for _, code := range m.hears {
		at := m.heard(m.list.languages[code])
		if at == nil || at.Kind != "recognizer" || slices.ContainsFunc(hears, func(d DeviceModel) bool { return d.Name == at.Name }) {
			continue
		}
		d := DeviceModel{Name: at.Name, Kind: at.Kind, Files: assets(at.Files), Clip: m.browser.clip(at.Name)}
		for _, c := range m.hears {
			if g := m.list.languages[c]; slices.Contains(g.Understood.Models, at.Name) {
				d.Languages = append(d.Languages, DeviceLanguage{Code: c, Codes: g.codes()})
			}
		}
		if d.Clip == nil || !slices.ContainsFunc(d.Languages, func(l DeviceLanguage) bool { return slices.Contains(l.Codes, d.Clip.Language) }) {
			continue
		}
		hears = append(hears, d)
	}
	if len(hears) == 0 {
		return none
	}
	out := none
	out.Worker, out.Programs = &m.browser.Worker, slices.Clone(m.browser.Programs)
	for _, at := range m.named(m.list, m.list.Always) {
		out.Models = append(out.Models, DeviceModel{Name: at.Name, Kind: at.Kind, Files: assets(at.Files)})
	}
	out.Models = append(out.Models, hears...)
	return out
}

// OpenOffered opens a file of Offered with its type. Any other checksum is not found.
func (m *Manager) OpenOffered(sum string) (*os.File, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.offered()
	at, kind := "", ""
	find := func(all []Asset, in, k string) {
		for _, a := range all {
			if a.SHA256 != sum {
				continue
			}
			if at, kind = m.d.at(dirFiles, a.SHA256), k; in != "" {
				at = filepath.Join(in, a.File)
			}
		}
	}
	dir := m.d.browser(m.list.Version)
	if o.Worker != nil {
		find([]Asset{*o.Worker}, dir, TypeWorker)
	}
	for _, p := range o.Programs {
		find([]Asset{p.Asset}, dir, typeProgram)
	}
	for _, d := range o.Models {
		find(d.Files, "", typeOther)
		if d.Clip != nil {
			find([]Asset{d.Clip.Asset}, dir, typeOther)
		}
	}
	if at == "" {
		return nil, "", ErrNotFound
	}
	f, err := os.Open(at)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", ErrNotFound
	}
	return f, kind, err
}
