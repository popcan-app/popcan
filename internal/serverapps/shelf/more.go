package shelf

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"

	"golang.org/x/image/webp"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// ListedFile has the files of the offered apps of the public list, IconsFile what is known of the icons.
const (
	ListedFile     = "listed.zip"
	IconsFile      = "icons.json"
	categoriesFile = "categories.json"
	frontFile      = "shop.json"

	IconSide    = 128
	MaxPictures = 3
	// PictureSide and PictureBytes are the most a picture of ours may have.
	PictureSide  = 1600
	PictureBytes = 256 << 10

	maxStart = 6
	maxWords = 12
	maxWord  = 40
)

// Category is a part of the shop: the purposes and kinds in it, and words that find it. The panel has its name.
type Category struct {
	ID    string   `json:"id"`
	Of    []string `json:"of"`
	Words []string `json:"words"`
}

// Front is what the shop begins with. Featured is chosen by us with each release, Start is for a server without apps.
type Front struct {
	Featured string   `json:"featured"`
	Start    []string `json:"start"`
}

// Icon is one file of ours in WebP. From is where it came from, below the list or as an address.
type Icon struct {
	From    string `json:"from"`
	Licence string `json:"licence"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Sum     string `json:"sum"`
}

// Picture is one we took of a checked app.
type Picture struct{ Width, Height int }

var (
	categoryForm = regexp.MustCompile(`^[a-z]{2,20}$`)
	wordForm     = regexp.MustCompile(`^[\pL\pN][\pL\pN .+/&'-]*$`)
)

func wordsOK(words []string) bool {
	return len(words) <= maxWords && !slices.ContainsFunc(words, func(w string) bool { return len(w) > maxWord || !wordForm.MatchString(w) })
}

func (s *Shelf) loadShop(from fs.FS) error {
	if err := errors.Join(decode(from, categoriesFile, &s.categories), decode(from, IconsFile, &s.icons), decode(from, frontFile, &s.front)); err != nil {
		return err
	}
	for _, c := range s.categories {
		if !categoryForm.MatchString(c.ID) || len(c.Of) == 0 || !wordsOK(c.Words) {
			return bad(categoriesFile)
		}
	}
	for _, a := range s.apps {
		if s.Category(string(a.Purpose)) == "" {
			return bad(categoriesFile)
		}
	}
	for _, o := range s.more.Apps {
		if o.Why == "" && s.Category(o.Kind) == "" {
			return bad(categoriesFile)
		}
	}
	for name := range s.icons {
		if !spec.ValidApp(name) {
			return bad(IconsFile)
		}
	}
	if len(s.front.Start) > maxStart || slices.ContainsFunc(append(slices.Clone(s.front.Start), s.front.Featured), func(name string) bool { return !s.checks(name) }) {
		return bad(frontFile)
	}
	return s.loadPictures(from)
}

// loadPictures takes what lies in own/<app>. An app may have none.
func (s *Shelf) loadPictures(from fs.FS) error {
	s.pictures = map[string][]Picture{}
	for _, a := range s.apps {
		for n := 1; n <= MaxPictures; n++ {
			at := pictureAt(a.Name, n)
			b, err := fs.ReadFile(from, at)
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return bad(at)
			}
			c, err := webp.DecodeConfig(bytes.NewReader(b))
			if err != nil || len(b) > PictureBytes || max(c.Width, c.Height) > PictureSide {
				return bad(at)
			}
			s.pictures[a.Name] = append(s.pictures[a.Name], Picture{c.Width, c.Height})
		}
	}
	return nil
}

func (s *Shelf) checks(name string) bool {
	_, ok := s.App(name)
	return ok
}

func (s *Shelf) Front() Front { return s.front }

func (s *Shelf) Categories() []Category { return slices.Clone(s.categories) }

// Category is the one a purpose or a kind belongs to.
func (s *Shelf) Category(of string) string {
	for _, c := range s.categories {
		if slices.Contains(c.Of, of) {
			return c.ID
		}
	}
	return ""
}

// Offered are the apps of the public list somebody may install, without those Popcan checked itself.
func (s *Shelf) Offered() []Other {
	return slices.DeleteFunc(s.Others(), func(o Other) bool {
		_, checked := s.App(o.Name)
		return checked || o.Why != ""
	})
}

func (s *Shelf) OfferedApp(name string) (Other, bool) {
	all := s.Offered()
	i := slices.IndexFunc(all, func(o Other) bool { return o.Name == name })
	if i < 0 {
		return Other{}, false
	}
	return all[i], true
}

// Listed is the file of an offered app of the list, byte for byte as it is there, and our mend for it.
func (s *Shelf) Listed(name string) (compose, override string, err error) {
	i := slices.IndexFunc(s.more.Apps, func(o Other) bool { return o.Name == name && o.Why == "" })
	if i < 0 {
		return "", "", bad(name)
	}
	b, err := fs.ReadFile(s.from, ListedFile)
	if err != nil {
		return "", "", bad(ListedFile)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", "", bad(ListedFile)
	}
	f, err := z.Open(name)
	if err != nil {
		return "", "", bad(ListedFile)
	}
	defer f.Close()
	file, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || len(file) > maxFile || Sum(string(file)) != s.more.Apps[i].Sum {
		return "", "", bad(path.Join(ListedFile, name))
	}
	return string(file), s.mends[name], nil
}

func IconAt(app string) string { return "icons/" + app + ".webp" }

func pictureAt(app string, n int) string { return "own/" + app + "/" + strconv.Itoa(n) + ".webp" }

// Pictures are those we took of an app, in the order the shop shows them.
func (s *Shelf) Pictures(app string) []Picture { return slices.Clone(s.pictures[app]) }

// Picture is the file of one of them, counted from 1.
func (s *Shelf) Picture(app string, n int) ([]byte, bool) {
	if n < 1 || n > len(s.pictures[app]) {
		return nil, false
	}
	b, err := fs.ReadFile(s.from, pictureAt(app, n))
	return b, err == nil
}

func (s *Shelf) HasIcon(app string) bool {
	_, ok := s.icons[app]
	return ok
}

func (s *Shelf) Icon(app string) ([]byte, bool) {
	if !s.HasIcon(app) {
		return nil, false
	}
	b, err := fs.ReadFile(s.from, IconAt(app))
	return b, err == nil
}
