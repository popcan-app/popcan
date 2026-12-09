package deviceapi

import (
	"context"
	"encoding/json"
)

const (
	EventUIChanged = "ui.changed"
	maxUIEvent     = 4096
)

type UIChanged struct {
	Display int    `json:"display"`
	Package string `json:"package,omitempty"`
	Kind    string `json:"kind"`
}

func DecodeUIChanged(data []byte) (UIChanged, error) {
	var u UIChanged
	if len(data) > maxUIEvent || json.Unmarshal(data, &u) != nil {
		return UIChanged{}, ErrProtocol
	}
	if u.Display < 0 || u.Display > MaxDisplayID || (u.Kind != "window" && u.Kind != "content") || len(u.Package) > 255 {
		return UIChanged{}, ErrProtocol
	}
	return u, nil
}

// UIWatch turns ui.changed events on for every display. The device keeps one switch for
// all connections, so it is only ever turned on.
func (c *Client) UIWatch(ctx context.Context) error {
	return c.Call(ctx, "ui.watch", map[string]any{"on": true}, nil)
}
