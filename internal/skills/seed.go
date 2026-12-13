package skills

import (
	"context"
	"embed"
	"io/fs"
	"path"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
)

//go:embed seed
var seedFS embed.FS

func SeedFiles() (map[string]scripthost.Files, error) {
	out := map[string]scripthost.Files{}
	err := fs.WalkDir(seedFS, "seed", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, "seed/")
		slug, name, ok := strings.Cut(rel, "/")
		if !ok || path.Ext(name) != ".txt" {
			return nil
		}
		b, err := seedFS.ReadFile(p)
		if err != nil {
			return err
		}
		if out[slug] == nil {
			out[slug] = scripthost.Files{}
		}
		out[slug][strings.TrimSuffix(name, ".txt")] = string(b)
		return nil
	})
	return out, err
}

func (s *Service) Seed(ctx context.Context) error {
	slugs, err := s.repo.Slugs()
	if err != nil || len(slugs) > 0 {
		return err
	}
	seeds, err := SeedFiles()
	if err != nil {
		return ErrStorage
	}
	for _, slug := range []string{"com-greenleaf-example", "weather"} {
		if files, ok := seeds[slug]; ok {
			if _, err := s.Save(ctx, slug, files, "Add the example skill "+slug, "Popcan"); err != nil {
				return err
			}
		}
	}
	return nil
}
