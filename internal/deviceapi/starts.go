package deviceapi

import (
	"encoding/json"
	"slices"
)

const (
	// FeatureAppEnded says that the phone tells how the start of an app went.
	FeatureAppEnded = "appEnded"
	EventAppStarted = "apps.started"
	EventAppEnded   = "apps.ended"

	maxAppEvent   = 4096
	maxErrorClass = 200
)

// Why an app ended, as far as Android says it. Ended is a signal nobody knows the sender of.
const (
	ClosedCrash   = "crash"
	ClosedMissing = "missing"
	ClosedMemory  = "memory"
	ClosedSilent  = "silent"
	ClosedQuit    = "quit"
	ClosedEnded   = "ended"
)

var closedKinds = []string{ClosedCrash, ClosedMissing, ClosedMemory, ClosedSilent, ClosedQuit, ClosedEnded}

type AppStarted struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Display int    `json:"display"`
}

// AppEnded is an app that ended at its start. Error is the class of its exception, and Own says that the class is
// neither Android's nor a common library's.
type AppEnded struct {
	AppStarted
	Kind    string `json:"kind"`
	Error   string `json:"error,omitempty"`
	Own     bool   `json:"own,omitempty"`
	Cleared bool   `json:"cleared,omitempty"`
}

func (a AppStarted) Target() string { return FormatAppTarget(a.Package, a.User) }

func (a AppStarted) valid() bool {
	return ValidPackage(a.Package) && a.User >= 0 && a.User <= 999 && a.Display >= 0 && a.Display <= MaxDisplayID
}

func DecodeAppStarted(data []byte) (AppStarted, error) {
	var a AppStarted
	if len(data) > maxAppEvent || json.Unmarshal(data, &a) != nil || !a.valid() {
		return AppStarted{}, ErrProtocol
	}
	return a, nil
}

func DecodeAppEnded(data []byte) (AppEnded, error) {
	var a AppEnded
	if len(data) > maxAppEvent || json.Unmarshal(data, &a) != nil || !a.valid() || !slices.Contains(closedKinds, a.Kind) {
		return AppEnded{}, ErrProtocol
	}
	if !className(a.Error) {
		a.Error, a.Own = "", false
	}
	return a, nil
}

func className(s string) bool {
	if s == "" || len(s) > maxErrorClass {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '$' && c != '_' {
			return false
		}
	}
	return true
}
