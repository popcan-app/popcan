package agenttools_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
)

func TestUnwired(t *testing.T) {
	d := agenttools.DevicesOr(nil)
	if _, err := d.Status(t.Context()); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
	if err := d.Tap(t.Context(), 0, 1, 1); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := agenttools.WebContentOr(nil).Page(t.Context(), 0, agenttools.PageOptions{}); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestUnwiredSaysWhatIsMissing(t *testing.T) {
	_, sandbox := agenttools.SandboxOr(nil).Exec(t.Context(), agenttools.ExecRequest{})
	_, logs := agenttools.LogsOr(nil).Read(t.Context(), agenttools.LogQuery{})
	_, data := agenttools.AppDataOr(nil).Summary(t.Context(), "b", 0)
	_, web := agenttools.WebContentOr(nil).Pages(t.Context(), nil)
	_, devices := agenttools.DevicesOr(nil).Status(t.Context())
	for want, err := range map[string]error{"sandbox": sandbox, "logs": logs, "app data": data, "web content": web, "devices": devices} {
		if !errors.Is(err, agenttools.ErrUnavailable) || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", want, err)
		}
		if want != "devices" && strings.Contains(err.Error(), "devices") {
			t.Fatalf("%s says devices: %v", want, err)
		}
	}
}

func TestValidPackage(t *testing.T) {
	for in, want := range map[string]bool{
		"com.example.app": true, "a.b_1": true, "a": false, "a..b": false, "1a.b": false,
		"a.b;rm": false, "a.b c": false, "": false, "com.example.-x": false,
	} {
		if agenttools.ValidPackage(in) != want {
			t.Errorf("%q", in)
		}
	}
	if !agenttools.ValidProfile(0) || !agenttools.ValidProfile(999) || agenttools.ValidProfile(-1) || agenttools.ValidProfile(1000) {
		t.Fatal("ValidProfile bounds wrong")
	}
}

func FuzzValidPackage(f *testing.F) {
	f.Add("com.example.app")
	f.Fuzz(func(t *testing.T, s string) {
		if agenttools.ValidPackage(s) && len(s) > 255 {
			t.Fatal("long package accepted")
		}
	})
}

func TestUnwiredWebAndLogs(t *testing.T) {
	w := agenttools.WebContentOr(nil)
	if _, err := w.Pages(t.Context(), nil); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := w.Navigate(t.Context(), 0, "", "https://a.example.com/"); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := agenttools.LogsOr(nil).Read(t.Context(), agenttools.LogQuery{}); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestValidNavigateURL(t *testing.T) {
	for in, want := range map[string]bool{
		"https://shop.example.com/a?b=c#d": true, "http://example.org": true, "HTTPS://example.net/": true, "about:blank": true,
		"javascript:alert(1)": false, "JavaScript:alert(1)": false, "file:///etc/passwd": false, "data:text/html,<b>x</b>": false,
		"intent://scan#Intent;scheme=zxing;end": false, "chrome://settings": false, "content://media/external": false,
		"about:config": false, "ftp://example.com/": false, "https:example.com": false, "https:///path": false, "//example.com/": false,
		"https://user:pw@example.com/": false, "https://example.com/\r\nx": false, "https://example.com/ a": false,
		"https://exa\u202emple.com/": false, "https://example.com\\@evil.example/": false, " https://example.com/": false,
		"https://example.com/" + strings.Repeat("a", 2048): false, "": false, "blob:https://example.com/x": false, "view-source:https://example.com/": false,
	} {
		if agenttools.ValidNavigateURL(in) != want {
			t.Errorf("%q", in)
		}
	}
}

func FuzzValidNavigateURL(f *testing.F) {
	f.Add("https://example.com/")
	f.Add("javascript:alert(1)")
	f.Fuzz(func(t *testing.T, s string) {
		if !agenttools.ValidNavigateURL(s) {
			return
		}
		l := strings.ToLower(s)
		if s != "about:blank" && !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
			t.Fatalf("accepted %q", s)
		}
	})
}
