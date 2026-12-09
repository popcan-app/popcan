package mesh

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/textproto"
	"strings"

	"github.com/popcan-app/contracts/id"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	ALPN        = "popcan/mesh/1"
	devicesPath = "/api/v1/devices"

	maxServers  = 32
	maxDevices  = 64
	maxList     = 1 << 20
	maxFeatures = 64
	maxFeature  = 64
	maxHeader   = 16 << 10
	serverIDLen = 62

	scopeRead  = "devices.read"
	scopeWrite = "devices.write"
)

var (
	ErrWire   = errors.New("mesh: unexpected answer")
	ErrClosed = errors.New("mesh: closed")
)

type route struct {
	method  string
	path    string
	scope   string
	op      string
	upgrade bool
}

var routes = []route{
	{http.MethodGet, "", scopeRead, "devices-get", false},
	{http.MethodGet, "/health", scopeRead, "devices-health", false},
	{http.MethodGet, "/state", scopeRead, "devices-state", false},
	{http.MethodGet, "/storage", scopeRead, "devices-storage", false},
	{http.MethodPatch, "/settings", scopeWrite, "devices-settings", false},
	{http.MethodPost, "/start", scopeWrite, "devices-start", false},
	{http.MethodPost, "/stop", scopeWrite, "devices-stop", false},
	{http.MethodPost, "/restart", scopeWrite, "devices-restart", false},
	{http.MethodGet, "/prefs", scopeRead, "devices-prefs-get", false},
	{http.MethodPatch, "/prefs", scopeWrite, "devices-prefs-update", false},
	{http.MethodGet, "/slots", scopeRead, "slots-get", false},
	{http.MethodPost, "/slots/{display}/{action}", scopeWrite, "slots-action", false},
	{http.MethodPost, "/presence", scopeWrite, "slots-presence", false},
	{http.MethodGet, "/displays", scopeRead, "devices-displays-list", false},
	{http.MethodPost, "/displays", scopeWrite, "devices-displays-create", false},
	{http.MethodDelete, "/displays/{display}", scopeWrite, "devices-displays-remove", false},
	{http.MethodGet, "/displays/{display}/screenshot", scopeRead, "devices-screenshot", false},
	{http.MethodPost, "/displays/{display}/tap", scopeWrite, "devices-input-tap", false},
	{http.MethodPost, "/displays/{display}/swipe", scopeWrite, "devices-input-swipe", false},
	{http.MethodPost, "/displays/{display}/key", scopeWrite, "devices-input-key", false},
	{http.MethodPost, "/text", scopeWrite, "devices-input-text", false},
	{http.MethodGet, "/displays/{display}/stream", scopeWrite, "devices-stream", true},
	{http.MethodGet, "/displays/{display}/video", scopeWrite, "devices-video", true},
	{http.MethodGet, "/audio", scopeWrite, "devices-audio", true},
	{http.MethodGet, "/apps", scopeRead, "devices-apps-list", false},
	{http.MethodGet, "/apps/{package}/icon", scopeRead, "devices-apps-icon", false},
	{http.MethodPost, "/apps/{package}/launch", scopeWrite, "devices-apps-launch", false},
	{http.MethodPost, "/apps/{package}/stop", scopeWrite, "devices-apps-stop", false},
	{http.MethodGet, "/notifications", scopeRead, "devices-notifications-list", false},
	{http.MethodPost, "/notifications/{key}/open", scopeWrite, "devices-notifications-open", false},
	{http.MethodDelete, "/notifications/{key}", scopeWrite, "devices-notifications-dismiss", false},
}

func FormatID(device, server string) string { return device + "." + server }

func ParseID(v string) (device, server string, ok bool) {
	device, server, ok = strings.Cut(v, ".")
	if !ok || !devices.ValidID(device) || len(server) != serverIDLen {
		return "", "", false
	}
	key, err := id.DecodeID(server)
	if err != nil {
		return "", "", false
	}
	if canon, err := id.EncodeID(key); err != nil || canon != server {
		return "", "", false
	}
	return device, server, true
}

func Remote(path string) bool {
	rest, ok := strings.CutPrefix(path, devicesPath+"/")
	if !ok {
		return false
	}
	seg, _, _ := strings.Cut(rest, "/")
	return strings.Contains(seg, ".") && seg != "." && seg != ".."
}

func knownState(s devices.State) bool {
	switch s {
	case devices.Stopped, devices.Starting, devices.Running, devices.Failed, devices.Missing:
		return true
	}
	return false
}

func DecodeDevices(b []byte, server string) ([]fleet.Device, error) {
	if len(b) > maxList {
		return nil, ErrWire
	}
	var raw []json.RawMessage
	if json.Unmarshal(b, &raw) != nil || raw == nil {
		return nil, ErrWire
	}
	out := []fleet.Device{}
	seen := map[string]bool{}
	for _, item := range raw {
		var d fleet.Device
		if len(out) == maxDevices {
			break
		}
		if json.Unmarshal(item, &d) != nil || !devices.ValidID(d.ID) || seen[d.ID] || !devices.ValidKind(d.Kind) || !knownState(d.State) {
			continue
		}
		seen[d.ID] = true
		c := fleet.Device{
			ID: FormatID(d.ID, server), Name: textcap.Line(d.Name, devices.MaxName), Kind: d.Kind, State: d.State, Desired: "stopped",
			Identity: map[string]string{}, Created: d.Created.UTC(), Features: []string{},
		}
		if y := c.Created.Year(); y < 1970 || y > 9999 {
			c.Created = c.Created.AddDate(1970-y, 0, 0)
		}
		if !devices.ValidName(c.Name) {
			c.Name = d.ID
		}
		if d.Desired == "running" {
			c.Desired = d.Desired
		}
		if d.Resources.Valid() {
			c.Resources = d.Resources
		}
		c.Connected = d.Connected && d.State == devices.Running
		c.Ready = c.Connected && d.Ready
		for _, f := range d.Features {
			if len(c.Features) < maxFeatures && validFeature(f) {
				c.Features = append(c.Features, f)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func validFeature(f string) bool {
	if f == "" || len(f) > maxFeature {
		return false
	}
	for i := range len(f) {
		c := f[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

var (
	requestHeaders = []string{"Accept", "Content-Type"}
	upgradeRequest = []string{"Sec-Websocket-Key", "Sec-Websocket-Version", "Sec-Websocket-Protocol", "Sec-Websocket-Extensions"}
	upgradeAnswer  = []string{"Sec-Websocket-Accept", "Sec-Websocket-Protocol", "Sec-Websocket-Extensions"}
	contentTypes   = map[string]bool{"application/json": true, "application/problem+json": true, "image/png": true, "image/jpeg": true, "text/plain": true}
)

func pick(from http.Header, keys ...string) http.Header {
	out := http.Header{}
	for _, k := range keys {
		if v := from.Get(k); v != "" {
			out[textproto.CanonicalMIMEHeaderKey(k)] = []string{v}
		}
	}
	return out
}

func wantsUpgrade(h http.Header) bool {
	return strings.EqualFold(h.Get("Upgrade"), "websocket") && strings.Contains(strings.ToLower(h.Get("Connection")), "upgrade")
}

func inbound(from http.Header, upgrade bool) http.Header {
	if !upgrade {
		return pick(from, requestHeaders...)
	}
	h := pick(from, upgradeRequest...)
	h.Set("Connection", "Upgrade")
	h.Set("Upgrade", "websocket")
	return h
}

func safeType(v string) string {
	t, _, _ := strings.Cut(v, ";")
	t = strings.ToLower(strings.TrimSpace(t))
	if !contentTypes[t] {
		return "application/octet-stream"
	}
	if t == "text/plain" {
		return "text/plain; charset=utf-8"
	}
	return t
}
