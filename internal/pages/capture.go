package pages

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	// ReasonPicture is an upload that is not a picture the server keeps: another type, too large or broken.
	ReasonPicture = "picture"
	// ReasonNoCode is a picture for a code capture with no code in it.
	ReasonNoCode = "no_code"

	captureQR = "qr"
)

// Pictures keeps what a capture brings, as assets of the skill.
type Pictures interface {
	Save(ctx context.Context, owner string, data []byte) (assets.Asset, error)
	Read(ctx context.Context, id string) (assets.Asset, []byte, error)
}

// PageCapture names the capture block a picture is for, with a key of its own, as a press does.
type PageCapture struct {
	Params string `query:"params" maxLength:"1024" doc:"The params the page was opened with, as k=v&k=v sorted by key"`
	Action string `query:"action" required:"true" minLength:"16" maxLength:"16" pattern:"^[a-z2-7]+$" doc:"The tap of the capture block"`
	Key    string `query:"key" required:"true" minLength:"16" maxLength:"64" pattern:"^[A-Za-z0-9_-]+$" doc:"Made anew for every picture and sent again with a retry"`
}

// CapturedCode is a code the server read in the picture.
type CapturedCode struct {
	Format string `json:"format"`
	Value  string `json:"value"`
}

// Capture keeps the owner's picture as an asset of the skill, reads the codes in it and runs the function of the capture
// block with {asset, code?}, once for a key. The picture is checked by its bytes, never by what the browser said it is.
// Presses on other pages go on while it is decoded; the key is checked again before the function runs.
func (s *Service) Capture(ctx context.Context, slug, name string, in PageCapture, picture []byte) (PageAnswer, error) {
	wait := ctx
	ctx = context.WithoutCancel(ctx)
	name, query, err := s.Open(ctx, slug, name, in.Params)
	if err != nil {
		return PageAnswer{}, err
	}
	if len(picture) == 0 || len(picture) > assets.MaxBytes {
		return refused(ReasonPicture), nil
	}
	pic := sha256.Sum256(picture)
	sum := sumOf(query, in.Action, "capture", hex.EncodeToString(pic[:]))
	s.writes.Lock()
	_, t, _, early, err := s.begin(ctx, slug, name, query, in.Action, in.Key, sum, false, nil)
	s.writes.Unlock()
	if err != nil || early != nil {
		return valueOf(early), err
	}
	if t.Capture == "" {
		return refused(widgets.ReasonInput), nil
	}
	if s.Pictures == nil {
		return refused(widgets.ReasonGone), nil
	}
	select {
	case s.decoding <- struct{}{}:
	case <-wait.Done():
		return PageAnswer{}, wait.Err()
	}
	a, err := s.Pictures.Save(ctx, "skill:"+slug, picture)
	var code CapturedCode
	found := false
	if err == nil {
		code, found = s.code(ctx, a.ID)
	}
	<-s.decoding
	switch {
	case errors.Is(err, assets.ErrInvalid), errors.Is(err, assets.ErrTooLarge):
		return refused(ReasonPicture), nil
	case errors.Is(err, assets.ErrTooMany):
		return refused(widgets.ReasonLimit), nil
	case err != nil:
		return PageAnswer{}, err
	}
	params := map[string]any{"asset": a.Ref}
	if found {
		params["code"] = code
	} else if t.Capture == captureQR {
		return refused(ReasonNoCode), nil
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	info, t, _, early, err := s.begin(ctx, slug, name, query, in.Action, in.Key, sum, false, nil)
	if err != nil || early != nil {
		return valueOf(early), err
	}
	if t.Capture == "" {
		return refused(widgets.ReasonInput), nil
	}
	return s.start(ctx, info, t, db.InsertPageTapParams{Skill: slug, Page: name, Key: in.Key, Sum: sum, Query: query}, params)
}

// code is the first code in a stored picture, read from what the server kept rather than what came.
func (s *Service) code(ctx context.Context, id string) (CapturedCode, bool) {
	_, stored, err := s.Pictures.Read(ctx, id)
	if err != nil {
		return CapturedCode{}, false
	}
	img, _, err := image.Decode(bytes.NewReader(stored))
	if err != nil {
		return CapturedCode{}, false
	}
	scan := s.Scan
	if scan == nil {
		scan = barcode.Scan
	}
	found, err := scan(img)
	if err != nil || len(found) == 0 {
		return CapturedCode{}, false
	}
	return CapturedCode{Format: string(found[0].Format), Value: found[0].Text}, true
}

// Resolved is where a link leads, for a client that opens it on its own: a page of a skill with its params, or a page of
// the panel.
type Resolved struct {
	Kind   string            `json:"kind" enum:"page,route"`
	Path   string            `json:"path" doc:"The panel's path, without the params"`
	Params map[string]string `json:"params,omitempty"`
}

// Resolve reads a link as the widgets that carry it do and finds the page it opens. A page the skill does not declare,
// or params it does not take, are refused; a link is never a web address.
func (s *Service) Resolve(ctx context.Context, target string) (Resolved, error) {
	l, err := widgetdef.ParseLink(target)
	if err != nil {
		return Resolved{}, fmt.Errorf("%w: %w", ErrLink, err)
	}
	if !l.IsPage() {
		return Resolved{Kind: "route", Path: l.Route}, nil
	}
	name, query, err := s.Open(ctx, l.Module, l.Page, l.Query())
	if err != nil {
		return Resolved{}, err
	}
	out := Resolved{Kind: "page", Path: widgetdef.PagePath(l.Module, name, "")}
	if query != "" {
		out.Params = l.Values()
	}
	return out, nil
}
