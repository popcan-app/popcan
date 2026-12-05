package mail

import (
	"context"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/mailparse"
)

const MaxImageBytes = 2 << 20

var ErrImage = errors.New("mail: the image could not be loaded")

func (s *Service) contactKnown(ctx context.Context, addr string) bool {
	addr = strings.ToLower(addr)
	if !validAddress(addr) {
		return false
	}
	n, err := s.st.Q.MailContactKnown(ctx, `"`+addr+`"`)
	return err == nil && n > 0
}

func (s *Service) imagesAllowed(ctx context.Context, from string) bool {
	switch s.cfg.Get(ctx, KeyRemoteImages) {
	case ImagesAll:
		return true
	case ImagesKnown:
		return s.contactKnown(ctx, from)
	}
	return false
}

func (s *Service) Image(ctx context.Context, id string, n int) ([]byte, string, error) {
	if s.images == nil {
		return nil, "", ErrUnavailable
	}
	_, images, err := s.message(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if n < 0 || n >= len(images) {
		return nil, "", ErrNotFound
	}
	b, err := s.images.Image(ctx, images[n])
	if err != nil || len(b) > MaxImageBytes {
		s.log.Info("mail image refused", "message", id, "index", n)
		return nil, "", ErrImage
	}
	ct := mailparse.SniffImage(b)
	if ct == "" {
		s.log.Info("mail image refused", "message", id, "index", n, "reason", "type")
		return nil, "", ErrImage
	}
	return b, ct, nil
}
