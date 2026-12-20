package pages_test

import (
	"errors"
	"image"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/views"
)

// drawnWith stores the page as drawn with the params of query, as the views do for a page of protocol 2.
func (e *env) drawnWith(t *testing.T, query string) {
	t.Helper()
	r, err := e.views.PageRow(t.Context(), "shop", "page_orders", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.Q.PutRenderedView(t.Context(), db.PutRenderedViewParams{Skill: r.Skill, Name: r.Name, Size: query, Kind: r.Kind, Tree: r.Tree, Tables: r.Tables, DataVersion: r.DataVersion, CodeVersion: r.CodeVersion, RenderedAt: r.RenderedAt, SeenAt: r.RenderedAt}); err != nil {
		t.Fatal(err)
	}
}

func TestAPressStaysWithTheParamsItWasPressedWith(t *testing.T) {
	e := newEnv(t)
	withParams(e, "orders")
	e.drawnWith(t, "id=1")
	e.drawnWith(t, "id=2")
	if a := e.press(t, pages.PagePress{Action: e.tap["Pay"], Params: "id=1"}); a.Outcome != "confirm" {
		t.Fatalf("%+v", a)
	}
	for q, want := range map[string]int{"id=1": 1, "id=2": 0, "": 0} {
		p, err := e.Get(t.Context(), "shop", "page_orders", q)
		if err != nil || len(p.Pressed) != want {
			t.Errorf("%q: %v %+v", q, err, p.Pressed)
		}
	}
	if a := e.press(t, pages.PagePress{Action: e.tap["Pay"], Params: "id=2"}); a.Outcome != "confirm" || a.Repeated || len(e.f.asked) != 2 {
		t.Fatalf("a payment for id=2 was taken for the one for id=1: %+v", a)
	}
	if a := e.press(t, pages.PagePress{Action: e.tap["Pay"], Params: "id=1"}); !a.Repeated || len(e.f.asked) != 2 {
		t.Fatalf("%+v", a)
	}
}

func TestAPageNeverDrawnWaitsForItsParams(t *testing.T) {
	e := newEnv(t)
	withParams(e, "orders")
	if err := e.st.Q.DeleteRenderedView(t.Context(), db.DeleteRenderedViewParams{Skill: "shop", Name: "page_orders"}); err != nil {
		t.Fatal(err)
	}
	p, err := e.Get(t.Context(), "shop", "orders", "mode=qr")
	if err != nil || !p.Waiting || p.Page != nil || p.Name != "page_orders" || p.Title != "orders" {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := e.Get(t.Context(), "shop", "orders", "mode=photo"); !errors.Is(err, pages.ErrParams) {
		t.Fatal(err)
	}
}

func TestAPressGoesOnWhileACapturedPictureIsRead(t *testing.T) {
	e, _ := captureEnv(t, "document")
	reading, done := make(chan struct{}), make(chan struct{})
	e.Scan = func(image.Image) ([]barcode.Found, error) {
		close(reading)
		<-done
		return nil, nil
	}
	in := pages.PageCapture{Action: e.tap["Scan"], Key: e.key()}
	answered := make(chan pages.PageAnswer)
	go func() {
		a, _ := e.Capture(t.Context(), "shop", "page_orders", in, pngBytes(t))
		answered <- a
	}()
	<-reading
	pressed := make(chan pages.PageAnswer)
	go func() {
		a, _ := e.Press(t.Context(), "shop", "page_orders", pages.PagePress{Action: e.tap["Pay"], Key: e.key()})
		pressed <- a
	}()
	select {
	case a := <-pressed:
		if a.Outcome != "confirm" {
			t.Errorf("%+v", a)
		}
	case <-time.After(5 * time.Second):
		t.Error("a press waited for a picture to be read")
	}
	close(done)
	if a := <-answered; a.Outcome != "started" {
		t.Fatalf("%+v", a)
	}
	if a, _ := e.Capture(t.Context(), "shop", "page_orders", in, pngBytes(t)); !a.Repeated {
		t.Fatalf("the same capture ran twice: %+v", a)
	}
}

func TestAPeekNeverAsksForNewParams(t *testing.T) {
	e := newEnv(t)
	withParams(e, "orders")
	e.drawnWith(t, "id=1")
	if p, err := e.Peek(t.Context(), "shop", "orders", "id=1"); err != nil || p.Page == nil || p.Params != "id=1" {
		t.Fatalf("%v %+v", err, p)
	}
	for i := range views.MaxAsks + 1 {
		if _, err := e.Peek(t.Context(), "shop", "orders", "id="+strconv.Itoa(i+2)); !errors.Is(err, pages.ErrNotDrawn) {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := e.Peek(t.Context(), "shop", "orders", "mode=photo"); !errors.Is(err, pages.ErrParams) {
		t.Fatal(err)
	}
	if p, err := e.Get(t.Context(), "shop", "orders", "id=99"); err != nil || !p.Waiting || p.Error != "" {
		t.Fatalf("peeks used up the hourly asks: %v %+v", err, p)
	}
}
