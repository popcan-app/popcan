// Command packs writes the server apps of the shelf as packs: go run ./scripts/packs <folder>.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const (
	shelfFolder = "internal/serverapps/shelf"
	// firstPopcan is the first release, which brings packs.
	firstPopcan = "0.1.0"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "packs: name the folder to write to")
		os.Exit(2) //nolint:forbidigo // a program of its own, like those in cmd/
	}
	if err := write(os.DirFS(shelfFolder), os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "packs:", err)
		os.Exit(1) //nolint:forbidigo // a program of its own, like those in cmd/
	}
}

func write(from fs.FS, to string) error {
	all, err := packs(from)
	if err != nil {
		return err
	}
	for id, files := range all {
		for at, b := range files {
			file := filepath.Join(to, id, filepath.FromSlash(at))
			if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, b, 0o644)); err != nil {
				return err
			}
		}
	}
	return nil
}

func packs(from fs.FS) (map[string]map[string][]byte, error) {
	s, err := shelf.Load(from)
	if err != nil {
		return nil, err
	}
	var icons map[string]shelf.Icon
	b, err := fs.ReadFile(from, shelf.IconsFile)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &icons); err != nil {
		return nil, err
	}
	out := map[string]map[string][]byte{}
	for _, a := range s.Apps() {
		files, err := pack(from, s, a, icons[a.Name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a.Name, err)
		}
		_, problems := packfile.Read(a.Name, files, true)
		for _, p := range problems {
			err = errors.Join(err, fmt.Errorf("%s: %s:%d: %s", a.Name, p.File, p.Line, p.Text))
		}
		if err != nil {
			return nil, err
		}
		out[a.Name] = files
	}
	return out, nil
}

func pack(from fs.FS, s *shelf.Shelf, a shelf.App, icon shelf.Icon) (map[string][]byte, error) {
	title, err := titleOf(a.Compose)
	if err != nil {
		return nil, err
	}
	facts := s.Facts(a.Name)
	h := packfile.Header{
		ID: a.Name, Format: packfile.Format, Version: 1, Name: title, Text: a.Text,
		Authors: []packfile.Author{{GitHub: "popcan-app", Name: "Popcan"}}, Popcan: firstPopcan,
		Server: &packfile.ServerApp{
			Purpose: string(a.Purpose), Words: a.Words, Replaces: a.Replaces, Download: a.Download, Disk: a.Disk, Processors: a.Processors,
			Does: a.About.Does, Phones: a.About.Phones, Site: a.About.Site, Code: a.About.Code, Maker: facts.Maker, Licence: a.About.Licence,
			Reach: a.About.Reach, Person: a.Person,
		},
	}
	for _, p := range facts.Pictures {
		h.Server.Pictures = append(h.Server.Pictures, packfile.Picture{Address: p.Address(s.Source()), SHA256: p.Sum, Width: p.Width, Height: p.Height})
	}
	files := map[string][]byte{packfile.FilesFolder + "/server/" + a.Name + "/compose.yaml": []byte(a.Compose)}
	if files["test.json"], err = fs.ReadFile(from, path.Join("apps", a.Name, "test.json")); err != nil {
		return nil, err
	}
	if b, ok := s.Icon(a.Name); ok {
		at := shelf.Picture{From: icon.From}.Address(s.Source())
		if at == "" {
			return nil, errors.New("nobody knows where the icon is from")
		}
		files["icon.webp"] = b
		h.From = []packfile.Origin{{Address: at, Licence: icon.Licence, What: "The picture icon.webp, made smaller."}}
	}
	if files[packfile.File], err = packfile.Write(h); err != nil {
		return nil, err
	}
	files["README.md"] = readme(h)
	return files, nil
}

func titleOf(compose string) (string, error) {
	var doc struct {
		Casa struct {
			Title map[string]string `yaml:"title"`
		} `yaml:"x-casaos"`
	}
	if err := yaml.Unmarshal([]byte(compose), &doc); err != nil {
		return "", err
	}
	if doc.Casa.Title["en_us"] == "" {
		return "", errors.New("the compose file has no title")
	}
	return doc.Casa.Title["en_us"], nil
}

func readme(h packfile.Header) []byte {
	var b strings.Builder
	a := h.Server
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("# %s\n\n%s", h.Name, h.Text)
	if len(a.Does) > 0 {
		line("\n## What it does\n")
		for _, s := range a.Does {
			line("- %s", s)
		}
	}
	if a.Phones != "" {
		line("\n## On a phone\n\n%s", a.Phones)
	}
	line("\n## What it can reach\n")
	for _, at := range slices.Sorted(maps.Keys(a.Reach)) {
		line("- %s: %s", reached(at), a.Reach[at])
	}
	line("\n## What it needs\n")
	line("- %s to download and %s on the disk to begin with", size(a.Download), size(a.Disk))
	line("- A server with %s", strings.Join(a.Processors, " or "))
	line("\n## Who makes it\n")
	if a.Maker != "" {
		line("- Made by %s", a.Maker)
	}
	if a.Site != "" {
		line("- Page of the app: <%s>", a.Site)
	}
	if a.Code != "" {
		line("- Source code: <%s>", a.Code)
	}
	if a.Licence != "" {
		line("- Licence of the app: %s", a.Licence)
	}
	line("\nThe name and the logo belong to the makers of the app. This pack only installs it and has no part in it.")
	return []byte(b.String())
}

func reached(at string) string {
	kind, what, _ := strings.Cut(at, ":")
	switch {
	case kind == "own":
		return "Its own folder"
	case kind == "internet":
		return "The internet"
	case kind == "outside":
		return "Open to the outside"
	case kind == "shared" && what == ".":
		return "All shared folders"
	case kind == "shared":
		return "The shared folder " + what
	}
	return "The app " + what
}

func size(n int64) string {
	if n >= 1<<30 {
		return strings.Replace(fmt.Sprintf("%.1f GB", float64(n)/(1<<30)), ".0 ", " ", 1)
	}
	return fmt.Sprintf("%d MB", (n+1<<20-1)>>20)
}
