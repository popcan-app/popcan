package devicesapi

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fixes"
	"github.com/popcan-app/popcan/internal/mirror"
)

const (
	maxGuessed     = 16
	recognizeWait  = 4 * time.Minute
	longPressMs    = 700
	gestureSwipeMs = 300
)

// A11yRepair fixes apps' screens in the mirror (internal/fixes): the owner's fixes, guessed labels, recognised screens.
type A11yRepair interface {
	Of(ctx context.Context, pkg string) ([]fixes.Fix, error)
	Guesses(ctx context.Context, pkg string, version int64) map[string]string
	Guess(ctx context.Context, r fixes.GuessRequest)
	Recognize(ctx context.Context, pic []byte, width, height int) ([]mirror.Node, error)
	// Guessing and Recognizing say whether the owner turned these on (a11y.guessLabels, a11y.recognize).
	Guessing(ctx context.Context) bool
	Recognizing(ctx context.Context) bool
}

// synthetic is what a model recognised on the screen of one app.
type synthetic struct {
	pkg   string
	nodes []mirror.Node
}

var (
	errSecure  = a11yError("secure")
	errUnset   = a11yError("unset")
	errCloud   = a11yError("cloud")
	errNothing = a11yError("nothing")
	errBusy    = a11yError("busy")
)

func repairCode(err error) error {
	switch {
	case errors.Is(err, fixes.ErrUnset):
		return errUnset
	case errors.Is(err, fixes.ErrCloud):
		return errCloud
	case errors.Is(err, fixes.ErrNothing):
		return errNothing
	}
	return err
}

// version is the versionCode of an installed app, read again at most once a minute; 0 when unknown.
func (s *a11ySession) version(ctx context.Context, pkg string) int64 {
	s.mu.Lock()
	v, ok := s.versions[pkg]
	stale := !ok && time.Since(s.versioned) > a11yLabelsEvery
	if stale {
		s.versioned = time.Now()
	}
	s.mu.Unlock()
	if !stale {
		return v
	}
	cctx, cancel := context.WithTimeout(ctx, callWait)
	ps, err := s.c.Packages(cctx, false)
	cancel()
	if err != nil {
		return 0
	}
	versions := make(map[string]int64, len(ps))
	for _, p := range ps {
		versions[p.Package] = p.VersionCode
	}
	s.mu.Lock()
	s.versions = versions
	s.mu.Unlock()
	return versions[pkg]
}

// repair puts the recognised elements, the guessed labels and the owner's fixes into a screen.
func (s *a11ySession) repair(ctx context.Context, out *mirror.Screen) []fixes.VoiceCommand {
	r := s.h.repair
	if r == nil || out.Paused != "" || out.Package == "" {
		return nil
	}
	s.mu.Lock()
	synth := s.synth
	if synth != nil && synth.pkg != out.Package {
		s.synth, synth = nil, nil
	}
	s.mu.Unlock()
	if synth != nil {
		for i := range out.Windows {
			if out.Windows[i].Kind == "app" && out.Windows[i].Package == synth.pkg {
				out.Windows[i].Nodes = append(out.Windows[i].Nodes, synth.nodes...)
				break
			}
		}
	}
	var guesses map[string]string
	if r.Guessing(ctx) {
		guesses = r.Guesses(ctx, out.Package, s.version(ctx, out.Package))
	}
	fs, err := r.Of(ctx, out.Package)
	if err != nil {
		fs = nil
	}
	return fixes.Apply(out, out.Package, fs, guesses)
}

// guess asks for labels of the unnamed controls of the screen just sent; only the owner's own session spends on it.
func (s *a11ySession) guess(ctx context.Context, screen mirror.Screen) {
	r := s.h.repair
	if r == nil || !s.owner || screen.Package == "" || screen.Paused != "" || s.h.secrets.Active() || !r.Guessing(ctx) {
		return
	}
	cands := fixes.Unnamed(screen, screen.Package, maxGuessed)
	if len(cands) == 0 {
		return
	}
	r.Guess(ctx, fixes.GuessRequest{
		Package: screen.Package, Version: s.version(ctx, screen.Package), Candidates: cands,
		Crop: func(ctx context.Context, id string) ([]byte, error) {
			if strings.HasPrefix(id, "s:") || strings.HasPrefix(id, "g:") {
				return nil, errUnsupported
			}
			cap, err := s.c.Capture(ctx, s.bridge, id, fixes.CropSide)
			return cap.PNG, err
		},
		Done: s.poke,
	})
}

func (s *a11ySession) poke() {
	select {
	case s.dirty <- struct{}{}:
	default:
	}
}

// size is the display's size in pixels.
func (s *a11ySession) size(ctx context.Context) (int, int, error) {
	ds, err := s.c.Displays(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, d := range ds {
		if d.ID == s.display {
			return d.Width, d.Height, nil
		}
	}
	return 0, 0, errGone
}

// recognize asks the role vision what is on a screen that has no tree, and shows it as synthetic elements.
func (s *a11ySession) recognize(ctx context.Context) error {
	r := s.h.repair
	switch {
	case r == nil || !r.Recognizing(ctx):
		return errUnsupported
	case !s.owner:
		return errRejected
	}
	if !s.recognizing.CompareAndSwap(false, true) {
		return errBusy
	}
	defer s.recognizing.Store(false)
	s.mu.Lock()
	pkg, paused := s.screen.Package, s.screen.Paused != ""
	s.mu.Unlock()
	if paused {
		return errReadOnly
	}
	if pkg == "" {
		return errGone
	}
	ctx, cancel := context.WithTimeout(ctx, recognizeWait)
	defer cancel()
	w, h, err := s.size(ctx)
	if err != nil {
		return err
	}
	shot, err := s.h.secrets.Shot(ctx, s.c, s.display, fixes.ShotSide)
	if err != nil {
		return err
	}
	if !s.c.Hello().Has(deviceapi.FeatureProtectedWindows) && fixes.Dark(shot.PNG) {
		return errSecure
	}
	nodes, err := r.Recognize(ctx, shot.PNG, w, h)
	if err != nil {
		return repairCode(err)
	}
	s.mu.Lock()
	s.synth = &synthetic{pkg: pkg, nodes: nodes}
	s.mu.Unlock()
	s.poke()
	return nil
}

func centre(b []int) (int, int) { return (b[0] + b[2]) / 2, (b[1] + b[3]) / 2 }

// actSynthetic acts on an element a model recognised: it has no node on the phone, so a touch at its centre stands in.
func (s *a11ySession) actSynthetic(ctx context.Context, m A11yIn, n mirror.Node) error {
	if len(n.Bounds) != 4 {
		return errUnsupported
	}
	x, y := centre(n.Bounds)
	switch m.Action {
	case "click":
		return s.c.Tap(ctx, s.display, x, y, false)
	case "longClick":
		return s.c.Swipe(ctx, deviceapi.Swipe{Display: s.display, X1: x, Y1: y, X2: x, Y2: y, MS: longPressMs})
	case "setText":
		if err := s.c.Tap(ctx, s.display, x, y, true); err != nil {
			return err
		}
		return s.c.Commit(ctx, s.display, m.Text)
	}
	return errUnsupported
}

// gesture makes the touch of one of the owner's voice commands, given in fractions of the screen.
func (s *a11ySession) gesture(ctx context.Context, g fixes.Gesture) error {
	w, h, err := s.size(ctx)
	if err != nil {
		return err
	}
	px := func(v float64, size int) int { return min(max(int(v*float64(size)), 0), max(size-1, 0)) }
	x, y := px(g.X, w), px(g.Y, h)
	switch g.Kind {
	case "tap":
		return s.c.Tap(ctx, s.display, x, y, false)
	case "longPress":
		return s.c.Swipe(ctx, deviceapi.Swipe{Display: s.display, X1: x, Y1: y, X2: x, Y2: y, MS: longPressMs})
	case "swipe":
		return s.c.Swipe(ctx, deviceapi.Swipe{Display: s.display, X1: x, Y1: y, X2: px(g.X2, w), Y2: px(g.Y2, h), MS: gestureSwipeMs})
	}
	return errInvalidA11y
}
