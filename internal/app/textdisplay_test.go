package app

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestAnAgentsTextStaysOnItsDisplay(t *testing.T) {
	t.Parallel()
	dev, phone := startedPhone(t)
	field := func(display int) {
		phone.Update(func(st *deviceapitest.State) { st.Editor, st.TextField = "", &display })
	}
	typed := func(want string) {
		t.Helper()
		if got := phone.State().Editor; got != want {
			t.Fatalf("the phone got %q, want %q", got, want)
		}
	}
	field(5)
	err := dev.Text(t.Context(), 0, "for the main screen")
	if !errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrUnavailable) || !strings.Contains(err.Error(), "device_key") {
		t.Errorf("text for a display without a field: %v", err)
	}
	typed("")
	if err := dev.Text(t.Context(), 5, "hello"); err != nil {
		t.Fatal(err)
	}
	typed("hello")
	field(-1)
	if err := dev.Text(t.Context(), 0, "ls"); !errors.Is(err, agenttools.ErrRejected) {
		t.Fatalf("text without any field: %v", err)
	}
	typed("")
}

func TestTheOwnerTypesWhereTheKeyboardIs(t *testing.T) {
	t.Parallel()
	e := servicesEnv(t)
	_, tok, err := e.a.Auth.CreateAPIToken(t.Context(), "Everything", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	none := -1
	e.dev.Update(func(st *deviceapitest.State) { st.Editor, st.TextField = "", &none })
	if code, b := e.ask(tok, http.MethodPost, "/api/v1/device/text", `{"text":"a"}`); code != http.StatusConflict || !strings.Contains(b, "text field") {
		t.Errorf("a program: %d %s", code, b)
	}
	if code, b := e.ask(e.owner, http.MethodPost, "/api/v1/device/text", `{"text":"ls"}`); code >= 300 {
		t.Errorf("the owner: %d %s", code, b)
	}
	if got := e.dev.State().Editor; got != "ls" {
		t.Errorf("the phone got %q", got)
	}
	five := 5
	e.dev.Update(func(st *deviceapitest.State) { st.Editor, st.TextField = "", &five })
	if code, b := e.ask(tok, http.MethodPost, "/api/v1/device/text", `{"text":"b"}`); code != http.StatusConflict {
		t.Errorf("a program types on another display: %d %s", code, b)
	}
	if code, b := e.ask(tok, http.MethodPost, "/api/v1/device/text", `{"text":"c","display":5}`); code >= 300 {
		t.Errorf("a program on its display: %d %s", code, b)
	}
	if got := e.dev.State().Editor; got != "c" {
		t.Errorf("the phone got %q", got)
	}
}
