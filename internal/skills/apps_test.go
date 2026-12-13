package skills_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

const signInSkill = `import { fn, devices, withApp, atomic } from "popcan"
export const meta = { name: "Greenleaf", app: "com.greenleaf.example", apps: ["com.authenticator.example"], needs: ["devices", "devices.control"] }
const totp = () => withApp("com.authenticator.example", () => checkpoint("totp-row", { ui: { id: "com.authenticator.example:id/code" }, timeoutMs: 100 }).node.text)
export const signIn = fn({ why: "Sign in with the authenticator's code", needs: ["devices", "devices.control"], mutates: true }, () => {
  switchTo("com.greenleaf.example")
  const code = totp()
  atomic(() => {
    devices.act("pixel-1", 0, { resource: "com.greenleaf.example:id/otp" }, { kind: "setText", text: code })
    devices.act("pixel-1", 0, { text: "Confirm" }, { kind: "click" })
  })
  return code
})
export const viaClipboard = fn({ why: "Paste the code", needs: ["devices", "devices.control"], mutates: true }, () => {
  switchTo("com.greenleaf.example")
  devices.paste("pixel-1", 0, totp())
  return 1
})
export const stray = fn({ why: "Elsewhere", needs: ["devices", "devices.control"], mutates: true }, (p: { pkg: string }) => { devices.switchTo(p.pkg); return 1 })
export const look = fn({ why: "Look only", needs: ["devices", "devices.control"] }, () => totp())
`

func authenticatorEnv(t *testing.T) (*skills.Service, *fake.Devices) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	d := fake.New()
	d.AddApp("pixel-1", "com.authenticator.example", "Authenticator")
	d.SetAppTree("pixel-1", "com.authenticator.example", agenttools.UINode{Package: "com.authenticator.example", Children: []agenttools.UINode{
		{Text: "Greenleaf", Package: "com.authenticator.example"},
		{Text: "482913", Resource: "com.authenticator.example:id/code", Package: "com.authenticator.example"},
	}})
	d.SetAppTree("pixel-1", "com.greenleaf.example", agenttools.UINode{Package: "com.greenleaf.example", Children: []agenttools.UINode{
		{Class: "android.widget.EditText", Resource: "com.greenleaf.example:id/otp", Package: "com.greenleaf.example"},
		{Text: "Confirm", Clickable: true, Package: "com.greenleaf.example"},
	}})
	svc := skills.New(skills.MemoryRepo(clock), st.Q, scripthost.New(nil, nil), skills.Deps{Devices: d}, clock)
	if _, err := svc.Save(t.Context(), "com-greenleaf-example", scripthost.Files{"index.ts": signInSkill}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	return svc, d
}

func TestCodeFromTheAuthenticatorIntoTheApp(t *testing.T) {
	for _, tc := range []struct {
		fn   string
		out  string
		want []string
	}{
		{"signIn", `"482913"`, []string{
			"open pixel-1/0 com.greenleaf.example ",
			"open pixel-1/0 com.authenticator.example ",
			"open pixel-1/0 com.greenleaf.example ",
			"atomic pixel-1 true",
			"act pixel-1/0 setText",
			"act pixel-1/0 click",
			"atomic pixel-1 false",
		}},
		{"viaClipboard", "1", []string{
			"open pixel-1/0 com.greenleaf.example ",
			"open pixel-1/0 com.authenticator.example ",
			"open pixel-1/0 com.greenleaf.example ",
			"paste pixel-1/0 6",
		}},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			svc, d := authenticatorEnv(t)
			out, err := svc.Call(t.Context(), owner, "com-greenleaf-example#"+tc.fn, nil, skills.Hooks{Device: "pixel-1"})
			if err != nil || string(out) != tc.out {
				t.Fatalf("%s %v", out, err)
			}
			if got := d.Log(); !slices.Equal(got, tc.want) {
				t.Fatalf("device calls\n got %q\nwant %q", got, tc.want)
			}
			if d.Clipboard("pixel-1") != "" {
				t.Fatal("the clipboard keeps the code")
			}
		})
	}
	svc, _ := authenticatorEnv(t)
	apps, res, err := svc.Lease(t.Context(), "com-greenleaf-example#signIn")
	if err != nil || !slices.Equal(apps, []string{"com.authenticator.example", "com.greenleaf.example"}) || !slices.Equal(res, []string{"clipboard"}) {
		t.Fatalf("lease %v %v %v", apps, res, err)
	}
}

func TestAppsOutsideMetaApps(t *testing.T) {
	svc, d := authenticatorEnv(t)
	ctx := t.Context()
	for _, tc := range []struct {
		name   string
		fn     string
		params string
		hooks  skills.Hooks
		err    error
		msg    string
	}{
		{"an app the skill does not declare", "stray", `{"pkg":"com.bank.example"}`, skills.Hooks{Device: "pixel-1"}, scripthost.ErrCapability, "com.bank.example is not in meta.apps"},
		{"the main app is always allowed", "stray", `{"pkg":"com.greenleaf.example"}`, skills.Hooks{Device: "pixel-1"}, nil, ""},
		{"no run device", "stray", `{"pkg":"com.greenleaf.example"}`, skills.Hooks{}, scripthost.ErrScript, "needs a run on a device"},
		{"a function that changes nothing", "look", "", skills.Hooks{Device: "pixel-1"}, scripthost.ErrMutates, ""},
	} {
		_, err := svc.Call(ctx, owner, "com-greenleaf-example#"+tc.fn, []byte(tc.params), tc.hooks)
		if !errors.Is(err, tc.err) || tc.err != nil && !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if slices.ContainsFunc(d.Log(), func(l string) bool { return strings.Contains(l, "com.bank.example") }) {
		t.Fatal("an undeclared app was opened")
	}

	bad := strings.Replace(signInSkill, `switchTo("com.greenleaf.example")
  devices.paste`, `switchTo("com.bank.example")
  devices.paste`, 1)
	_, err := svc.Save(ctx, "com-greenleaf-example", scripthost.Files{"index.ts": bad}, "Bank", "Owner")
	if !errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("a literal app outside meta.apps was saved: %v", err)
	}
	ps := svc.Problems(ctx, scripthost.Files{"index.ts": bad}, err)
	if len(ps) != 1 || ps[0].File != "index.ts" || ps[0].Line != 14 || ps[0].Severity != "error" || ps[0].Message != `switchTo: "com.bank.example" is not in meta.apps` {
		t.Fatalf("%+v", ps)
	}
	fixed := strings.Replace(bad, `apps: ["com.authenticator.example"]`, `apps: ["com.authenticator.example", "com.bank.example"]`, 1)
	if _, err := svc.Save(ctx, "com-greenleaf-example", scripthost.Files{"index.ts": fixed}, "Bank", "Owner"); err != nil {
		t.Fatal(err)
	}
}

func TestNewAppsNeedTheOwner(t *testing.T) {
	e, _ := shop(t)
	edit(t, e, agent, `needs: ["net", "devices"] }`, `needs: ["net", "devices"], apps: ["com.bank.example"] }`)
	res, err := e.svc.ApplyDraft(t.Context(), agent, "MCP client", "shop", "")
	if err != nil || res.Applied || len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Message, "set meta.app") {
		t.Fatal(res, err)
	}
}
