package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/api"
)

var imageTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}

// Image is one image a tool of the chat returned, with the type its bytes have.
func (s *Service) Image(ctx context.Context, can func(scope string) bool, chat, item string, n int) ([]byte, string, error) {
	use, result, err := s.callOf(ctx, chat, item)
	if err != nil {
		return nil, "", err
	}
	if !s.outputShown(use.Name, use.Input, can) {
		return nil, "", ErrNotFound
	}
	for _, b := range result.Content {
		if b.Type != BlockImage {
			continue
		}
		if n > 0 {
			n--
			continue
		}
		mime := http.DetectContentType(b.Data)
		if n < 0 || !slices.Contains(imageTypes, mime) {
			return nil, "", ErrNotFound
		}
		return b.Data, mime, nil
	}
	return nil, "", ErrNotFound
}

func (s *Service) image(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	p, ok := api.PrincipalFrom(r.Context())
	if err != nil || !ok {
		http.Error(w, "no such image", http.StatusNotFound)
		return
	}
	data, mime, err := s.Image(r.Context(), p.Can, r.PathValue("id"), r.PathValue("item"), n)
	switch {
	case errors.Is(err, ErrNotFound):
		http.Error(w, "no such image", http.StatusNotFound)
		return
	case err != nil:
		http.Error(w, "the agent failed", http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(data)
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	// The browser keeps the image and asks each time whether it still may show it.
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
