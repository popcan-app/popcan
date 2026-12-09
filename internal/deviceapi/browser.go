package deviceapi

import "encoding/json"

const (
	FeatureBrowserClosed = "browserClosed"
	EventBrowserClosed   = "browser.closed"
	MaxDisplayID         = 1 << 20
	maxBrowserEvent      = 4096
)

type BrowserClosed struct {
	Display int    `json:"display"`
	TaskID  int    `json:"taskId"`
	Reason  string `json:"reason"`
}

func DecodeBrowserClosed(data []byte) (BrowserClosed, error) {
	var b BrowserClosed
	if len(data) > maxBrowserEvent || json.Unmarshal(data, &b) != nil {
		return BrowserClosed{}, ErrProtocol
	}
	if b.Display < 0 || b.Display > MaxDisplayID || b.TaskID < 0 || (b.Reason != "closed" && b.Reason != "gone") {
		return BrowserClosed{}, ErrProtocol
	}
	return b, nil
}
