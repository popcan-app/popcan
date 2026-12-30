// Command shelf fetches what the shop shows of the apps on the shelf: the files of the public list, their icons and pictures.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/sync/errgroup"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const (
	maxFile   = 24 << 20
	maxSide   = 10000
	maxPixels = 40e6
	iconSide  = shelf.IconSide
	wide      = shelf.PictureWidth
	tall      = shelf.PictureHeight
	encoder   = "1.6.0"
)

var errPicture = errors.New("this is no picture that can be used")

type source struct {
	address, licence string
}

const (
	icons     = "https://raw.githubusercontent.com/homarr-labs/dashboard-icons/a3b1928ca23eb004d33577c7473474aeb0d58bef/png/"
	mealie    = "https://raw.githubusercontent.com/mealie-recipes/mealie/2b4abd8b3e3eafe4e0a8e5444b4ac0276860d3b5/docs/docs/assets/img/home/"
	paperless = "https://raw.githubusercontent.com/paperless-ngx/paperless-ngx/057824234b998fb48446b70985804db1e8e53026/docs/assets/screenshots/"
	browser   = "https://raw.githubusercontent.com/filebrowser/filebrowser/833d908884d5c801f30f5c098d7977177eb3a36b/docs/static/"
)

// beside is what the list has no picture for.
var (
	besideIcons = map[string]source{
		"dsh-harness": {icons + "deepseek.png", "Apache-2.0"},
		"filebrowser": {icons + "filebrowser.png", "Apache-2.0"},
		"mealie":      {icons + "mealie.png", "Apache-2.0"},
		"paperless":   {icons + "paperless-ngx.png", "Apache-2.0"},
	}
	besidePictures = map[string][]source{
		"filebrowser": {{browser + "1.jpg", "Apache-2.0"}, {browser + "2.jpg", "Apache-2.0"}, {browser + "3.jpg", "Apache-2.0"}},
		"mealie":      {{mealie + "recipe-page.webp", "AGPL-3.0"}, {mealie + "meal-planner.webp", "AGPL-3.0"}, {mealie + "shopping-list.webp", "AGPL-3.0"}},
		"paperless":   {{paperless + "dashboard.png", "GPL-3.0"}, {paperless + "documents-smallcards.png", "GPL-3.0"}, {paperless + "documents-filter.png", "GPL-3.0"}},
	}
)

func main() {
	log.SetFlags(0)
	archive := flag.String("archive", "", "the archive of the list at its commit, when it is here already")
	to := flag.String("to", "internal/serverapps/shelf", "the folder of the shelf")
	flag.Parse()
	if err := run(context.Background(), *archive, *to); err != nil {
		log.Print(err)
		os.Exit(1) //nolint:forbidigo // a program of its own, like those in cmd/
	}
}

func run(ctx context.Context, archive, to string) error {
	out, err := exec.CommandContext(ctx, "cwebp", "-version").Output()
	if err != nil || !strings.HasPrefix(string(out), encoder) {
		return fmt.Errorf("cwebp %s is needed: %w", encoder, cmp.Or(err, errPicture))
	}
	s, err := shelf.Embedded()
	if err != nil {
		return err
	}
	of, err := list(ctx, s.Source(), archive)
	if err != nil {
		return err
	}
	folders, offered := map[string]string{}, []shelf.Other{}
	for _, o := range s.Others() {
		folders[o.Name] = path.Dir(o.Path)
		if o.Why == "" {
			offered = append(offered, o)
		}
	}
	names := []string{}
	for _, a := range s.Apps() {
		names = append(names, a.Name)
	}
	for _, o := range offered {
		if !slices.Contains(names, o.Name) {
			names = append(names, o.Name)
		}
	}
	slices.Sort(names)
	if err := pack(filepath.Join(to, shelf.ListedFile), of, offered); err != nil {
		return err
	}
	for _, dir := range []string{"icons", "pictures"} {
		if err := os.RemoveAll(filepath.Join(to, dir)); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(to, dir), 0o755); err != nil { //nolint:gosec // files of the repository
			return err
		}
	}
	about := make([]shelf.Pictures, len(names))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(max(1, runtime.NumCPU()-2))
	for i, name := range names {
		g.Go(func() (err error) {
			about[i], err = draws(ctx, to, name, folders[name], s.Source().Licence, of)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	b := bytes.Buffer{}
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	all := map[string]shelf.Pictures{}
	for i, name := range names {
		all[name] = about[i]
	}
	if err := e.Encode(all); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(to, shelf.PicturesFile), b.Bytes(), 0o644) //nolint:gosec // a file of the repository
}

// list keeps the files, icons and pictures of the archive in memory, by their path below Apps.
func list(ctx context.Context, src shelf.Source, archive string) (map[string][]byte, error) {
	var r io.Reader
	if archive != "" {
		f, err := os.Open(archive) //nolint:gosec // named by whoever runs this
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	} else {
		res, err := ask(ctx, strings.Replace(src.Page, "https://github.com/", "https://codeload.github.com/", 1)+"/tar.gz/"+src.Commit)
		if err != nil {
			return nil, err
		}
		defer res.Close()
		r = res
	}
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	of := map[string][]byte{}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return of, nil
		}
		if err != nil {
			return nil, err
		}
		_, at, ok := strings.Cut(h.Name, "/Apps/")
		base := path.Base(at)
		if !ok || h.Typeflag != tar.TypeReg || h.Size > maxFile || strings.Count(at, "/") != 1 ||
			base != "docker-compose.yml" && !strings.HasPrefix(base, "icon.") && !strings.HasPrefix(base, "screenshot") {
			continue
		}
		if of[at], err = io.ReadAll(io.LimitReader(t, maxFile)); err != nil {
			return nil, err
		}
	}
}

func ask(ctx context.Context, address string) (io.ReadCloser, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fmt.Errorf("%s: %s", address, res.Status)
	}
	return res.Body, nil
}

// pack writes the files that are offered, byte for byte. Equal files make an equal pack.
func pack(to string, of map[string][]byte, offered []shelf.Other) error {
	b := bytes.Buffer{}
	z := zip.NewWriter(&b)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestCompression) })
	for _, o := range offered {
		file := of[o.Path]
		if shelf.Sum(string(file)) != o.Sum {
			return fmt.Errorf("%s: another file than the one that is known", o.Name)
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: o.Name, Method: zip.Deflate, Modified: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return err
		}
		if _, err := w.Write(file); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	return os.WriteFile(to, b.Bytes(), 0o644) //nolint:gosec // a file of the repository
}

func draws(ctx context.Context, to, name, folder, licence string, of map[string][]byte) (shelf.Pictures, error) {
	type found struct {
		source
		data []byte
	}
	var icon found
	var shots []found
	for _, at := range slices.Sorted(maps.Keys(of)) {
		if path.Dir(at) != folder {
			continue
		}
		x := found{source{at, licence}, of[at]}
		switch base := path.Base(at); {
		case strings.HasPrefix(base, "screenshot"):
			shots = append(shots, x)
		case base == "icon.png" || base == "icon.svg" && icon.data == nil:
			icon = x
		}
	}
	fetch := func(x source) (found, error) {
		body, err := ask(ctx, x.address)
		if err != nil {
			return found{}, err
		}
		defer body.Close()
		b, err := io.ReadAll(io.LimitReader(body, maxFile))
		return found{x, b}, err
	}
	var err error
	if x, ok := besideIcons[name]; ok {
		if icon, err = fetch(x); err != nil {
			return shelf.Pictures{}, err
		}
	}
	for _, x := range besidePictures[name] {
		f, err := fetch(x)
		if err != nil {
			return shelf.Pictures{}, err
		}
		shots = append(shots, f)
	}
	out := shelf.Pictures{Pictures: []shelf.Picture{}}
	if icon.data != nil {
		p, err := small(ctx, icon.data, iconSide, iconSide, true, filepath.Join(to, shelf.IconAt(name)))
		if err != nil {
			return out, fmt.Errorf("%s: %w", icon.address, err)
		}
		p.From, p.Licence = icon.address, icon.licence
		out.Icon = &p
	}
	for _, x := range shots {
		if len(out.Pictures) == shelf.MaxPictures {
			break
		}
		p, err := small(ctx, x.data, wide, tall, false, filepath.Join(to, shelf.PictureAt(name, len(out.Pictures)+1)))
		if errors.Is(err, errPicture) {
			log.Printf("%s: left out: %v", x.address, err)
			continue
		}
		if err != nil {
			return out, fmt.Errorf("%s: %w", x.address, err)
		}
		p.From, p.Licence = x.address, x.licence
		out.Pictures = append(out.Pictures, p)
	}
	return out, nil
}

// read decodes a picture whose size was looked at first. A drawing is made into one by a program of its own, without the net.
func read(ctx context.Context, b []byte) (image.Image, error) {
	if head := bytes.TrimSpace(b[:min(len(b), 512)]); bytes.HasPrefix(head, []byte("<")) && bytes.Contains(b, []byte("<svg")) {
		c := exec.CommandContext(ctx, "rsvg-convert", "--width", "256", "--height", "256", "--keep-aspect-ratio", "--format", "png")
		c.Stdin = bytes.NewReader(b)
		drawn, err := c.Output()
		if err != nil {
			return nil, fmt.Errorf("rsvg-convert: %w", err)
		}
		b = drawn
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > maxSide || c.Height > maxSide || c.Width*c.Height > maxPixels {
		return nil, errPicture
	}
	in, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errPicture
	}
	return in, nil
}

func small(ctx context.Context, b []byte, w, h int, square bool, to string) (shelf.Picture, error) {
	in, err := read(ctx, b)
	if err != nil {
		return shelf.Picture{}, err
	}
	size := in.Bounds().Size()
	scale := min(float64(w)/float64(size.X), float64(h)/float64(size.Y))
	if !square {
		scale = min(scale, 1)
	}
	fit := image.Rect(0, 0, max(1, int(float64(size.X)*scale+.5)), max(1, int(float64(size.Y)*scale+.5)))
	whole := fit
	if square {
		whole = image.Rect(0, 0, w, h)
		fit = fit.Add(image.Pt((w-fit.Dx())/2, (h-fit.Dy())/2))
	}
	drawn := image.NewNRGBA(whole)
	xdraw.CatmullRom.Scale(drawn, fit, in, in.Bounds(), draw.Src, nil)
	dir, err := os.MkdirTemp("", "shelf")
	if err != nil {
		return shelf.Picture{}, err
	}
	defer os.RemoveAll(dir)
	raw := bytes.Buffer{}
	if err := png.Encode(&raw, drawn); err != nil {
		return shelf.Picture{}, err
	}
	at := filepath.Join(dir, "in.png")
	if err := os.WriteFile(at, raw.Bytes(), 0o600); err != nil {
		return shelf.Picture{}, err
	}
	quality := "65"
	if square {
		quality = "80"
	}
	if said, err := exec.CommandContext(ctx, "cwebp", "-quiet", "-m", "6", "-q", quality, "-metadata", "none", at, "-o", to).CombinedOutput(); err != nil { //nolint:gosec // paths of this program
		return shelf.Picture{}, fmt.Errorf("cwebp: %w: %s", err, said)
	}
	made, err := os.ReadFile(to) //nolint:gosec // written above
	if err != nil {
		return shelf.Picture{}, err
	}
	return shelf.Picture{Width: whole.Dx(), Height: whole.Dy(), Sum: shelf.Sum(string(made))}, nil
}
