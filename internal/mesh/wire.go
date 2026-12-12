package mesh

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/textproto"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/contracts/id"

	"github.com/popcan-app/popcan/internal/api/appdataapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	ALPN         = "popcan/mesh/1"
	devicesPath  = "/api/v1/devices"
	appsDataPath = "/api/v1/apps-data"

	maxServers  = 32
	maxDevices  = 64
	maxList     = 1 << 20
	maxFeatures = 64
	maxFeature  = 64
	maxImage    = 256
	maxFileName = 255
	maxHeader   = 16 << 10
	serverIDLen = 62

	scopeRead         = "devices.read"
	scopeWrite        = "devices.write"
	scopeFilesRead    = "files.read"
	scopeFilesWrite   = "files.write"
	scopeTrafficRead  = "traffic.read"
	scopeTrafficWrite = "traffic.write"
)

var (
	ErrWire   = errors.New("mesh: unexpected answer")
	ErrClosed = errors.New("mesh: closed")
)

type answer int

const (
	answerRaw answer = iota
	answerDevice
)

type route struct {
	base    string
	method  string
	path    string
	scope   string
	op      string
	upgrade bool
	slow    bool
	session bool
	answer  answer
	owner   []string
}

func dev(method, path, scope, op string) route {
	return route{base: devicesPath, method: method, path: path, scope: scope, op: op}
}

func (r route) upgrades() route  { r.upgrade = true; return r }
func (r route) slowly() route    { r.slow = true; return r }
func (r route) device() route    { r.answer = answerDevice; return r }
func (r route) ownerOnly() route { r.session = true; return r }

func (r route) ownerFields(f ...string) route { r.owner = f; return r }

func data(method, path, scope, op string) route {
	return route{base: appsDataPath, method: method, path: "/{package}" + path, scope: scope, op: op}
}

const (
	get, post, put, patch, del = http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete
	app                        = "/apps/{package}"
)

var routes = []route{
	dev(get, "", scopeRead, "devices-get").device(),
	dev(patch, "", scopeWrite, "devices-update").device(),
	dev(del, "", scopeWrite, "devices-delete").slowly(),
	dev(get, "/health", scopeRead, "devices-health"),
	dev(get, "/state", scopeRead, "devices-state"),
	dev(get, "/storage", scopeRead, "devices-storage"),
	dev(patch, "/settings", scopeWrite, "devices-settings"),
	dev(post, "/start", scopeWrite, "devices-start").slowly(),
	dev(post, "/stop", scopeWrite, "devices-stop").slowly(),
	dev(post, "/restart", scopeWrite, "devices-restart").slowly(),
	dev(post, "/image/update", scopeWrite, "devices-image-update").slowly(),
	dev(get, "/prefs", scopeRead, "devices-prefs-get"),
	dev(patch, "/prefs", scopeWrite, "devices-prefs-update").ownerFields("grantPermissions"),
	dev(get, "/slots", scopeRead, "slots-get"),
	dev(post, "/slots/{display}/{action}", scopeWrite, "slots-action"),
	dev(post, "/presence", scopeWrite, "slots-presence"),
	dev(get, "/displays", scopeRead, "devices-displays-list"),
	dev(post, "/displays", scopeWrite, "devices-displays-create"),
	dev(del, "/displays/{display}", scopeWrite, "devices-displays-remove"),
	dev(get, "/displays/{display}/screenshot", scopeRead, "devices-screenshot"),
	dev(post, "/displays/{display}/tap", scopeWrite, "devices-input-tap"),
	dev(post, "/displays/{display}/swipe", scopeWrite, "devices-input-swipe"),
	dev(post, "/displays/{display}/key", scopeWrite, "devices-input-key"),
	dev(post, "/text", scopeWrite, "devices-input-text"),
	dev(get, "/displays/{display}/stream", scopeWrite, "devices-stream").upgrades(),
	dev(get, "/displays/{display}/video", scopeWrite, "devices-video").upgrades(),
	dev(get, "/audio", scopeWrite, "devices-audio").upgrades(),
	dev(get, "/camera", scopeRead, "devices-camera-get"),
	dev(post, "/camera", scopeWrite, "devices-camera-set"),
	dev(get, "/camera/feed", scopeWrite, "devices-camera-feed").upgrades(),
	dev(get, "/ui", scopeRead, "devices-ui-tree"),
	dev(post, "/ui/act", scopeWrite, "devices-ui-act"),
	dev(post, "/ui/find", scopeRead, "devices-ui-find"),
	dev(get, "/logs", scopeRead, "devices-logs"),
	dev(post, "/displays/{display}/browser", scopeWrite, "devices-browser-open"),
	dev(del, "/displays/{display}/browser", scopeWrite, "devices-browser-close"),
	dev(get, "/extras", scopeRead, "devices-extras"),
	dev(post, "/extras/{name}", scopeWrite, "devices-extras-run").ownerOnly(),
	dev(del, "/extras/{name}", scopeWrite, "devices-extras-remove").ownerOnly(),
	dev(get, "/apps", scopeRead, "devices-apps-list"),
	dev(get, "/apps/running", scopeRead, "devices-apps-running"),
	dev(get, app+"/icon", scopeRead, "devices-apps-icon"),
	dev(post, app+"/launch", scopeWrite, "devices-apps-launch"),
	dev(post, app+"/stop", scopeWrite, "devices-apps-stop"),
	dev(get, app+"/access", scopeRead, "devices-apps-access"),
	dev(patch, app+"/access", scopeWrite, "devices-apps-access-set"),
	dev(post, app+"/clear-cache", scopeWrite, "devices-apps-clear-cache"),
	dev(post, app+"/clear-data", scopeWrite, "devices-apps-clear-data"),
	dev(get, app+"/contacts", scopeRead, "devices-apps-contacts"),
	dev(put, app+"/contacts", scopeWrite, "devices-apps-contacts-set"),
	dev(put, app+"/enabled", scopeWrite, "devices-apps-enabled-set"),
	dev(get, app+"/permissions", scopeRead, "devices-apps-permissions"),
	dev(put, app+"/permissions/{group}", scopeWrite, "devices-apps-permissions-set"),
	dev(get, app+"/policy", scopeRead, "devices-apps-policy"),
	dev(patch, app+"/policy", scopeWrite, "devices-apps-policy-set"),
	dev(get, app+"/size", scopeRead, "devices-apps-size"),
	dev(post, app+"/update", scopeWrite, "devices-apps-update").slowly(),
	dev(get, "/packages", scopeRead, "devices-packages-list"),
	dev(post, "/packages", scopeWrite, "devices-packages-install").slowly(),
	dev(put, "/packages/uploads/{upload}", scopeWrite, "devices-packages-upload").slowly(),
	dev(del, "/packages/{package}", scopeWrite, "devices-packages-uninstall"),
	dev(get, "/notifications", scopeRead, "devices-notifications-list"),
	dev(del, "/notifications", scopeWrite, "devices-notifications-clear"),
	dev(post, "/notifications/{key}/open", scopeWrite, "devices-notifications-open"),
	dev(post, "/notifications/{key}/action", scopeWrite, "devices-notifications-action"),
	dev(del, "/notifications/{key}", scopeWrite, "devices-notifications-dismiss"),
	dev(get, "/snapshots", scopeRead, "devices-snapshots-list"),
	dev(post, "/snapshots", scopeWrite, "devices-snapshots-create").slowly(),
	dev(del, "/snapshots/{snapshot}", scopeWrite, "devices-snapshots-delete").slowly(),
	dev(post, "/snapshots/{snapshot}/restore", scopeWrite, "devices-snapshots-restore").slowly(),
	dev(get, "/files", scopeFilesRead, "files-list"),
	dev(del, "/files", scopeFilesWrite, "files-delete").slowly(),
	dev(get, "/files/stat", scopeFilesRead, "files-stat"),
	dev(get, "/files/usage", scopeFilesRead, "files-usage").slowly(),
	dev(get, "/files/thumbnail", scopeFilesRead, "files-thumbnail"),
	dev(get, "/files/archive", scopeFilesRead, "files-archive").slowly(),
	dev(get, "/files/content", scopeFilesRead, "files-download").slowly(),
	dev(put, "/files/content", scopeFilesWrite, "files-upload").slowly(),
	dev(post, "/files/folders", scopeFilesWrite, "files-mkdir"),
	dev(post, "/files/install", scopeFilesWrite, "files-install").slowly(),
	dev(post, "/files/move", scopeFilesWrite, "files-move").slowly(),
	dev(post, "/files/rename", scopeFilesWrite, "files-rename"),
	dev(get, "/traffic/ca", scopeTrafficRead, "traffic-ca"),
	dev(get, "/traffic/capture", scopeTrafficRead, "traffic-capture-device"),
	dev(get, "/traffic/capture/{package}", scopeTrafficRead, "traffic-capture"),
	dev(post, "/traffic/ca", scopeTrafficWrite, "traffic-ca-rotate"),
	dev(get, "/traffic/flows", scopeTrafficRead, "traffic-flows"),
	dev(del, "/traffic/flows", scopeTrafficWrite, "traffic-flows-clear"),
	dev(get, "/traffic/flows/{flow}", scopeTrafficRead, "traffic-flow"),
	dev(get, "/traffic/pins", scopeTrafficRead, "traffic-pins"),
	dev(del, "/traffic/pins", scopeTrafficWrite, "traffic-pin-forget"),
	dev(get, "/traffic/policies", scopeTrafficRead, "traffic-policies"),
	dev(put, "/traffic/policies/{package}", scopeTrafficWrite, "traffic-policy-put"),
	dev(get, "/traffic/windows", scopeTrafficRead, "traffic-windows"),
	dev(post, "/traffic/windows", scopeTrafficWrite, "traffic-window-open"),
	dev(del, "/traffic/windows/{window}", scopeTrafficWrite, "traffic-window-close"),
	data(post, "/copy", scopeWrite, "appsdata-copy").slowly(),
	data(get, "/tables", scopeRead, "appsdata-tables"),
	data(get, "/rows", scopeRead, "appsdata-rows"),
	data(post, "/query", scopeRead, "appsdata-query").slowly(),
	data(get, "/download", scopeRead, "appsdata-download").slowly(),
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
	for _, base := range []string{devicesPath, appsDataPath} {
		rest, ok := strings.CutPrefix(path, base+"/")
		if !ok {
			continue
		}
		seg, _, _ := strings.Cut(rest, "/")
		return strings.Contains(seg, ".") && seg != "." && seg != ".."
	}
	return false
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
		if len(out) == maxDevices {
			break
		}
		d, local, ok := decodeDevice(item, server)
		if !ok || seen[local] {
			continue
		}
		seen[local] = true
		out = append(out, d)
	}
	return out, nil
}

func DecodeDevice(b []byte, server string) (fleet.Device, error) {
	if len(b) > maxList {
		return fleet.Device{}, ErrWire
	}
	d, _, ok := decodeDevice(b, server)
	if !ok {
		return fleet.Device{}, ErrWire
	}
	return d, nil
}

func decodeDevice(item []byte, server string) (fleet.Device, string, bool) {
	var d fleet.Device
	if json.Unmarshal(item, &d) != nil || !devices.ValidID(d.ID) || !devices.ValidKind(d.Kind) || !knownState(d.State) {
		return fleet.Device{}, "", false
	}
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
	if v := textcap.Line(d.ImageID, maxImage); validImage(v) {
		c.ImageID = v
	}
	if image := textcap.Line(d.Image, maxImage); validImage(image) {
		c.Image = image
	}
	c.Connected = d.Connected && d.State == devices.Running
	c.Ready = c.Connected && d.Ready
	for _, f := range d.Features {
		if len(c.Features) < maxFeatures && validFeature(f) {
			c.Features = append(c.Features, f)
		}
	}
	return c, d.ID, true
}

func validImage(v string) bool {
	if v == "" {
		return false
	}
	for i := range len(v) {
		c := v[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && !strings.ContainsRune("._-/:@", rune(c)) {
			return false
		}
	}
	return true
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
	contentTypes   = map[string]bool{"application/json": true, "application/problem+json": true, "image/png": true, "image/jpeg": true, "image/webp": true, "application/zip": true, "text/plain": true}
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

func safeDisposition(v string) string {
	kind, params, err := mime.ParseMediaType(v)
	if err != nil || kind != "attachment" {
		return ""
	}
	name := strings.NewReplacer("/", "_", "\\", "_").Replace(textcap.Line(params["filename"], maxFileName))
	if name == "" {
		return "attachment"
	}
	return mime.FormatMediaType("attachment", map[string]string{"filename": name})
}

const (
	maxDataApps = 200
	maxDataDBs  = 64
	maxDBPath   = 1024
	maxLabel    = 128
	maxErrCode  = 64
)

func DecodeAppsData(b []byte, server string) ([]appdataapi.DeviceData, error) {
	if len(b) > maxList {
		return nil, ErrWire
	}
	var raw []json.RawMessage
	if json.Unmarshal(b, &raw) != nil || raw == nil {
		return nil, ErrWire
	}
	out := []appdataapi.DeviceData{}
	seen := map[string]bool{}
	for _, item := range raw {
		if len(out) == maxDevices {
			break
		}
		var d appdataapi.DeviceData
		if json.Unmarshal(item, &d) != nil || !devices.ValidID(d.ID) || seen[d.ID] || !devices.ValidKind(d.Kind) || (d.Source != "live" && d.Source != "copy") {
			continue
		}
		seen[d.ID] = true
		c := appdataapi.DeviceData{ID: FormatID(d.ID, server), Name: textcap.Line(d.Name, devices.MaxName), Kind: d.Kind, Online: d.Online, Source: d.Source, Apps: []appdataapi.App{}}
		if !devices.ValidName(c.Name) {
			c.Name = d.ID
		}
		if validFeature(d.Error) && len(d.Error) <= maxErrCode {
			c.Error = d.Error
		}
		pkgs := map[string]bool{}
		for _, a := range d.Apps {
			if len(c.Apps) == maxDataApps {
				break
			}
			if !deviceapi.ValidPackage(a.Package) || pkgs[a.Package] {
				continue
			}
			pkgs[a.Package] = true
			c.Apps = append(c.Apps, decodeApp(a))
		}
		out = append(out, c)
	}
	return out, nil
}

func decodeApp(a appdataapi.App) appdataapi.App {
	out := appdataapi.App{Package: a.Package, Label: textcap.Line(a.Label, maxLabel), CopiedAt: max(a.CopiedAt, 0), Skipped: max(a.Skipped, 0), Databases: []appdataapi.Database{}}
	paths := map[string]bool{}
	for _, d := range a.Databases {
		if len(out.Databases) == maxDataDBs {
			break
		}
		if !validDBPath(d.Path) || paths[d.Path] {
			continue
		}
		paths[d.Path] = true
		out.Databases = append(out.Databases, appdataapi.Database{Path: d.Path, Size: max(d.Size, 0), WAL: d.WAL, Copied: d.Copied, UserVersion: d.UserVersion})
	}
	return out
}

func validDBPath(p string) bool {
	if p == "" || len(p) > maxDBPath || !utf8.ValidString(p) || (!strings.HasPrefix(p, "data/") && !strings.HasPrefix(p, "user_de/")) {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}
