package deviceapi_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestAppColorsKeepsOnlyHexColours(t *testing.T) {
	c, srv := settingsClient(t)
	ctx := t.Context()
	srv.Update(func(st *deviceapitest.State) {
		st.AppColors = map[string]deviceapi.AppColors{"com.example.notes": {Primary: "#0B6E4F", Background: "#ffffff"}}
	})
	got, err := c.AppColors(ctx, "com.example.notes")
	if err != nil || got != (deviceapi.AppColors{Primary: "#0b6e4f", Background: "#ffffff"}) {
		t.Fatal(got, err)
	}
	if _, err := c.AppColors(ctx, "com.example.missing"); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	srv.Handle("apps.colors", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"primary": "red;x", "accent": "#12345", "background": "#1234567", "extra": 1}, nil
	})
	if got, err := c.AppColors(ctx, "com.example.notes"); err != nil || got != (deviceapi.AppColors{}) {
		t.Fatal(got, err)
	}
}
