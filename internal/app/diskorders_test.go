package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/osupdates"
)

func TestTheOwnerErasesADrive(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile("../../host/testdata/disks/report.txt")
	if err != nil {
		t.Fatal(err)
	}
	var report atomic.Value
	report.Store(string(example))
	e := newSignInEnv(t, func(a *App) {
		a.diskFiles = func(path string) ([]byte, error) {
			if path != disks.File {
				return nil, os.ErrNotExist
			}
			return []byte(report.Load().(string)), nil
		}
	})
	do(t, e.a, addApp+"('notes', 'Notes', 'h', 1, 'stopped', 1, 1), ('idea', 'Idea', '', 0, 'draft', 1, 1)")
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"settings.read"})
	if err != nil {
		t.Fatal(err)
	}

	var list disks.DiskList
	code, body := e.ask(e.owner, http.MethodGet, "/api/v1/disks", "")
	if err := json.Unmarshal([]byte(body), &list); err != nil || code != http.StatusOK || len(list.Servers) != 1 || len(list.Servers[0].Disks) != 3 {
		t.Fatal(code, err, body)
	}
	main, lie := list.Servers[0].Disks[0], []string{}
	for _, x := range main.Things {
		lie = append(lie, x.Kind+" "+x.Title+" "+x.Backup)
	}
	slices.Sort(lie)
	if got := strings.Join(lie, ", "); !main.Main || main.Unclear || main.Size == 0 || got != "app Notes none, phone Phone none, popcan Popcan none" {
		t.Errorf("%q %+v", got, main)
	}
	if code, body := e.ask(token, http.MethodGet, "/api/v1/disks", ""); code != http.StatusOK || strings.Contains(body, "ZTT01234") || strings.Contains(body, "FAMILY") || strings.Contains(body, "summer") {
		t.Errorf("a token reads %d %s", code, body)
	}

	wishAt := filepath.Join(wishesDir(e.a.Config), "disks")
	busy := func() bool {
		return slices.Contains(e.a.machineBusy(t.Context(), osupdates.Machine{}), osupdates.BusyDisks)
	}
	full, empty := strings.Repeat("c", 64), strings.Repeat("d", 64)
	for name, body := range map[string]string{
		"with nothing typed":     `{"name":"New","print":"` + full + `","expect":"files"}`,
		"shown as empty":         `{"name":"New","print":"` + full + `","expect":"empty"}`,
		"of the system":          `{"name":"New","print":"` + strings.Repeat("a", 64) + `","expect":"files","typed":"0001"}`,
		"of a disk in use":       `{"name":"New","print":"` + strings.Repeat("b", 64) + `","expect":"files","typed":"1234"}`,
		"of a drive not in here": `{"name":"New","print":"` + strings.Repeat("9", 64) + `","expect":"empty"}`,
	} {
		if code, said := e.ask(e.owner, http.MethodPost, "/api/v1/disks/erase", body); code < 400 || code >= 500 {
			t.Errorf("an erase %s: %d %s", name, code, said)
		}
	}
	if _, err := os.Stat(wishAt); !errors.Is(err, os.ErrNotExist) || busy() {
		t.Fatalf("root was told something: %v", err)
	}
	if code, body = e.ask(e.owner, http.MethodPost, "/api/v1/disks/erase", `{"name":"New","print":"`+empty+`","expect":"empty"}`); code >= 300 {
		t.Fatal(code, body)
	}
	wish, err := os.ReadFile(wishAt)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`^erase (\d+) ` + empty + ` empty\n$`).FindStringSubmatch(string(wish))
	if m == nil {
		t.Fatalf("%q", wish)
	}
	if !busy() {
		t.Error("the server may restart while a disk is erased")
	}
	log := e.get(e.owner, "/api/v1/audit")
	if !strings.Contains(log, `"disks.erase"`) || !strings.Contains(log, `"New"`) || strings.Contains(log, "ZTT01234") {
		t.Errorf("the audit log: %s", log)
	}

	ended := regexp.MustCompile(`(?m)^wish .*\nended .*$`).ReplaceAllString(string(example), "wish erase "+m[1]+"\nended changed 1798790405 -")
	report.Store(ended)
	if busy() {
		t.Error("the erase ended")
	}
	if body := e.get(e.owner, "/api/v1/disks/orders"); !strings.Contains(body, `"code":"changed"`) {
		t.Errorf("%s", body)
	}
}

func TestAnAgentSeesTheDisks(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile("../../host/testdata/disks/report.txt")
	if err != nil {
		t.Fatal(err)
	}
	e := newSignInEnv(t, func(a *App) {
		a.diskFiles = func(path string) ([]byte, error) {
			if path != disks.File {
				return nil, os.ErrNotExist
			}
			return example, nil
		}
	})
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"mcp.use", "server.read"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.mcp(token).CallTool(t.Context(), &sdk.CallToolParams{Name: "disks"})
	if err != nil || len(res.Content) == 0 {
		t.Fatal(err)
	}
	text := res.Content[0].(*sdk.TextContent).Text
	if !strings.Contains(text, "Main disk") || !strings.Contains(text, `"free":3100000000000`) || strings.Contains(text, "ZTT01234") || strings.Contains(text, "summer") {
		t.Error(text)
	}
}
