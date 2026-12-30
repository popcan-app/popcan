// Command shelf fetches what the shop shows of the apps on the shelf: the files of the public list and the icons.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"compress/gzip"
	"context"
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
	encoder   = "1.6.0"
)

var errPicture = errors.New("this is no picture that can be used")

type source struct {
	address, licence string
}

const (
	icons = "https://raw.githubusercontent.com/homarr-labs/dashboard-icons/a3b1928ca23eb004d33577c7473474aeb0d58bef/png/"
)

// beside are the icons the list has not.
var beside = map[string]source{
	"dsh-harness": {icons + "deepseek.png", "Apache-2.0"},
	"filebrowser": {icons + "filebrowser-quantum.png", "Apache-2.0"},
	"mealie":      {icons + "mealie.png", "Apache-2.0"},
	"paperless":   {icons + "paperless-ngx.png", "Apache-2.0"},
}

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
	of, pics, err := list(ctx, s.Source(), archive)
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
	if err := os.RemoveAll(filepath.Join(to, "icons")); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(to, "icons"), 0o755); err != nil { //nolint:gosec // files of the repository
		return err
	}
	about := make([]*shelf.Icon, len(names))
	g, drawing := errgroup.WithContext(ctx)
	g.SetLimit(max(1, runtime.NumCPU()-2))
	for i, name := range names {
		g.Go(func() (err error) {
			about[i], err = draws(drawing, to, name, folders[name], s.Source().Licence, of)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	all := map[string]*shelf.Icon{}
	for i, name := range names {
		if about[i] != nil {
			all[name] = about[i]
		}
	}
	if err := write(filepath.Join(to, shelf.IconsFile), all); err != nil {
		return err
	}
	return facts(ctx, to, names, folders, of, pics)
}

// list keeps the files and icons of the archive in memory, by their path below Apps, and what its pictures are.
func list(ctx context.Context, src shelf.Source, archive string) (map[string][]byte, shots, error) {
	var r io.Reader
	if archive != "" {
		f, err := os.Open(archive) //nolint:gosec // named by whoever runs this
		if err != nil {
			return nil, nil, err
		}
		defer f.Close()
		r = f
	} else {
		res, err := ask(ctx, strings.Replace(src.Page, "https://github.com/", "https://codeload.github.com/", 1)+"/tar.gz/"+src.Commit)
		if err != nil {
			return nil, nil, err
		}
		defer res.Close()
		r = res
	}
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil, err
	}
	of, pics := map[string][]byte{}, shots{}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return of, pics, nil
		}
		if err != nil {
			return nil, nil, err
		}
		_, at, ok := strings.Cut(h.Name, "/Apps/")
		base := path.Base(at)
		kept := base == "docker-compose.yml" || strings.HasPrefix(base, "icon.")
		if !ok || h.Typeflag != tar.TypeReg || h.Size > maxFile || strings.Count(at, "/") != 1 || !kept && path.Ext(base) == ".psd" {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(t, maxFile))
		if err != nil {
			return nil, nil, err
		}
		if kept {
			of[at] = b
		} else {
			pics.keep(at, b)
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

// draws answers nothing for an app without an icon.
func draws(ctx context.Context, to, name, folder, licence string, of map[string][]byte) (*shelf.Icon, error) {
	var from source
	var b []byte
	for _, base := range []string{"icon.png", "icon.svg"} {
		if at := path.Join(folder, base); b == nil && of[at] != nil {
			from, b = source{at, licence}, of[at]
		}
	}
	if x, ok := beside[name]; ok {
		body, err := ask(ctx, x.address)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		if b, err = io.ReadAll(io.LimitReader(body, maxFile)); err != nil {
			return nil, err
		}
		from = x
	}
	if b == nil {
		return nil, nil
	}
	i, err := small(ctx, b, filepath.Join(to, shelf.IconAt(name)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", from.address, err)
	}
	i.From, i.Licence = from.address, from.licence
	return i, nil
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

func small(ctx context.Context, b []byte, to string) (*shelf.Icon, error) {
	in, err := read(ctx, b)
	if err != nil {
		return nil, err
	}
	size := in.Bounds().Size()
	scale := min(iconSide/float64(size.X), iconSide/float64(size.Y))
	whole := image.Rect(0, 0, iconSide, iconSide)
	fit := image.Rect(0, 0, max(1, int(float64(size.X)*scale+.5)), max(1, int(float64(size.Y)*scale+.5)))
	fit = fit.Add(image.Pt((iconSide-fit.Dx())/2, (iconSide-fit.Dy())/2))
	drawn := image.NewNRGBA(whole)
	xdraw.CatmullRom.Scale(drawn, fit, in, in.Bounds(), draw.Src, nil)
	dir, err := os.MkdirTemp("", "shelf")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	raw := bytes.Buffer{}
	if err := png.Encode(&raw, drawn); err != nil {
		return nil, err
	}
	at := filepath.Join(dir, "in.png")
	if err := os.WriteFile(at, raw.Bytes(), 0o600); err != nil {
		return nil, err
	}
	if said, err := exec.CommandContext(ctx, "cwebp", "-quiet", "-m", "6", "-q", "80", "-metadata", "none", at, "-o", to).CombinedOutput(); err != nil { //nolint:gosec // paths of this program
		return nil, fmt.Errorf("cwebp: %w: %s", err, said)
	}
	made, err := os.ReadFile(to) //nolint:gosec // written above
	if err != nil {
		return nil, err
	}
	return &shelf.Icon{Width: whole.Dx(), Height: whole.Dy(), Sum: shelf.Sum(string(made))}, nil
}
