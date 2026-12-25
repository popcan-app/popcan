package agent

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
)

// SourceAssist chats are goals the owner said aloud in Accessibility mode (DECISIONS 188).
const SourceAssist = "assist"

const assistPrompt = `

You are in assist mode: the owner said a goal aloud and may not see the screen. Work on the phone with the device tools until the goal is done, in as few steps as you can. Before every step write one short sentence of what you do now, like "Opening WhatsApp" or "Typing the reply": it is read aloud to the owner. Ask the owner (ask_owner) when the goal is unclear instead of guessing. Sending, paying, deleting, installing and changing security settings always wait for the owner's yes in the Inbox; never try to get around that. When the goal is done, say so in one sentence.`

// AssistTarget names what a device step touches: the text of the element under a tap, or the one a selector finds,
// with its app. Empty when nothing there has a name, and false when the screen could not be read.
type AssistTarget func(ctx context.Context, tool string, args json.RawMessage) (name, pkg string, ok bool)

var (
	riskyWords    = regexp.MustCompile(`(?i)\b(send|sent|post|publish|share|reply|submit|pay|payment|buy|purchase|order|checkout|check out|transfer|donate|subscribe|delete|remove|erase|discard|uninstall|install|confirm|allow|grant|sign out|log out|reset)\b`)
	securityWords = regexp.MustCompile(`(?i)\b(security|password|passcode|pin|lock|screen lock|fingerprint|face|biometric|unknown apps|install apps|developer|usb debugging|accessibility|device admin|permission|encryption|backup|account|vpn|certificate)\b`)
	settingsApps  = []string{"com.android.settings", "com.android.permissioncontroller", "com.google.android.permissioncontroller"}
	assistTools   = []string{"device_tap", "device_act", "device_key", "device_swipe"}
	assistAlways  = []string{"store_install", "device_freeze_app", "device_fill_secret", "terminal_run", "skills_call", "runs_resume"}
)

// AssistRisky says whether a step of an assist chat waits for the owner, and what it would do. A tap or an act is
// risky when what it touches says it sends, pays, deletes or installs something, or when it is in the phone's settings
// and touches security; Enter in a field may send, so it asks too.
func AssistRisky(tool string, args json.RawMessage, name, pkg string) (string, bool) {
	if slices.Contains(assistAlways, tool) || tool == "store_updates" && argSet(args, "install") {
		return "", true
	}
	if !slices.Contains(assistTools, tool) {
		return "", false
	}
	if tool == "device_key" {
		var in struct {
			Key string `json:"key"`
		}
		return "", json.Unmarshal(args, &in) == nil && in.Key == "enter"
	}
	text := name
	if tool == "device_act" {
		var in struct {
			Selector struct {
				Text     string `json:"text"`
				Desc     string `json:"desc"`
				Name     string `json:"name"`
				Resource string `json:"resource"`
			} `json:"selector"`
			Action struct {
				Kind string `json:"kind"`
			} `json:"action"`
		}
		if json.Unmarshal(args, &in) != nil {
			return "", true
		}
		if in.Action.Kind != "click" && in.Action.Kind != "longClick" {
			return "", false
		}
		resource := in.Selector.Resource[strings.LastIndexByte(in.Selector.Resource, '/')+1:]
		text = strings.Join([]string{name, in.Selector.Text, in.Selector.Desc, in.Selector.Name, strings.ReplaceAll(resource, "_", " ")}, " ")
	}
	text = textcap.Line(text, 500)
	if riskyWords.MatchString(text) || slices.Contains(settingsApps, pkg) && securityWords.MatchString(text) {
		return textcap.Line(name, 120), true
	}
	return "", false
}

// assistStep is the approval an assist step asks for, or false when it needs none.
func (s *Service) assistStep(ctx context.Context, t toolbox.Tool, args json.RawMessage) (string, bool) {
	name, pkg := "", ""
	if s.d.Target != nil && slices.Contains(assistTools, t.Name) {
		var ok bool
		if name, pkg, ok = s.d.Target(ctx, t.Name, args); !ok && (t.Name == "device_tap" || t.Name == "device_swipe") {
			return "Assist wants to touch the screen where Popcan cannot read what is there", true
		}
	}
	what, risky := AssistRisky(t.Name, args, name, pkg)
	if !risky {
		return "", false
	}
	if what != "" {
		return "Assist wants to activate “" + what + "”", true
	}
	does, _ := s.words(ctx, t, args)
	return "Assist wants to " + does, true
}
