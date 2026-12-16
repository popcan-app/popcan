package skills

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/scripthost"
)

// deviceIDArg says where a host call may still carry the device id that skills passed while
// a server had several devices: id is its index, and the call carries one when the argument
// at mark is a string, which no call without an id has there.
var deviceIDArg = map[string]struct{ id, mark int }{
	"devices.screenshot":   {0, 0},
	"devices.tree":         {0, 0},
	"devices.apps":         {0, 0},
	"devices.page":         {0, 0},
	"devices.tap":          {0, 0},
	"devices.swipe":        {0, 0},
	"devices.key":          {0, 0},
	"devices.text":         {0, 0},
	"devices.act":          {0, 0},
	"devices.launch":       {0, 0},
	"devices.paste":        {0, 0},
	"devices.stop":         {0, 1},
	"devices.shell":        {0, 1},
	"appdata.summary":      {0, 1},
	"appdata.query":        {0, 3},
	"artifacts.screenshot": {1, 1},
}

func withoutDeviceID(name string, args []any) []any {
	at, ok := deviceIDArg[name]
	if !ok || at.mark >= len(args) {
		return args
	}
	if _, ok := args[at.mark].(string); !ok {
		return args
	}
	return slices.Delete(slices.Clone(args), at.id, at.id+1)
}

func acceptDeviceID(module string, m scripthost.Module) scripthost.Module {
	for fn, f := range m {
		name := module + "." + fn
		if _, ok := deviceIDArg[name]; !ok || f.Call == nil {
			continue
		}
		call := f.Call
		f.Call = func(ctx context.Context, args []any) (any, error) { return call(ctx, withoutDeviceID(name, args)) }
		m[fn] = f
	}
	return m
}

func tapeWithoutDeviceIDs(t *Tape) {
	for i, c := range t.Calls {
		var args []any
		if _, ok := deviceIDArg[c.Name]; !ok || c.Kind != tapeCall || json.Unmarshal(c.Args, &args) != nil {
			continue
		}
		if rest := withoutDeviceID(c.Name, args); len(rest) != len(args) {
			if b, err := json.Marshal(rest); err == nil {
				t.Calls[i].Args = b
			}
		}
	}
}

// listedDevice is an entry of devices.list(), kept undeclared for skills that look up an id.
type listedDevice struct {
	ID       string               `json:"id"`
	Name     string               `json:"name"`
	State    string               `json:"state"`
	Displays []agenttools.Display `json:"displays"`
}

func listDevices(ctx context.Context, d agenttools.Devices) ([]listedDevice, error) {
	st, err := d.Status(ctx)
	if err != nil {
		return nil, err
	}
	return []listedDevice{{ID: fleet.PhoneID, Name: "Phone", State: st.State, Displays: st.Displays}}, nil
}
