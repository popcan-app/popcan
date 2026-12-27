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

func ValidBrowserSession(s string) bool {
	if len(s) < 1 || len(s) > 32 {
		return false
	}
	for _, c := range s {
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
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
