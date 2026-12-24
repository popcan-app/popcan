package settings

import (
	"slices"
	"testing"
)

// tokenKeys are all settings an API token with settings.write may change. A new setting starts as the owner's; it comes
// here only when it reaches neither the host, nor what agents may do, nor who sees what.
var tokenKeys = []string{
	"a11y.captions", "a11y.contrast", "a11y.density", "a11y.forwardTab", "a11y.fullResolution", "a11y.guessLabels",
	"a11y.keys.back", "a11y.keys.home", "a11y.keys.notifications", "a11y.keys.recents", "a11y.keys.view", "a11y.mode",
	"a11y.recognize", "a11y.reduceMotion", "a11y.releaseKey", "a11y.view", "a11y.visualAlerts",
	"agent.cacheTtl", "agent.dailyTokenBudget", "agent.enabled",
	"appearance.blur", "appearance.glass", "appearance.look", "appearance.sidebarWidth",
	"backups.keep", "backups.schedule",
	"link.achievements", "link.enabled", "link.hosting", "link.news",
	"mail.aliasNaming", "mail.aliasPerSignup", "mail.checkEvery", "mcp.enabled",
	"network.speedTestDownload", "network.speedTestUpload", "notify.apps", "notify.failed",
	"panel.language", "panel.openOn", "panel.shortcuts", "panel.timeFormat", "panel.weekStart",
	"retention.artifactRuns", "retention.diskPercent", "retention.logcatDays", "retention.recordingsDays", "retention.runDays",
	"screen.agentFps", "screen.viewerFps", "server.name", "server.ownerName", "server.timeZone",
	"usage.cacheWarnBelow", "usage.monthlyBudgetUsd", "usage.prices",
	"voice.endOfSpeechMs", "voice.intent", "voice.keys.stop", "voice.keys.talk", "voice.language", "voice.mode",
	"voice.noiseSuppression", "voice.speakReplies", "voice.ttsVoice",
}

func TestTokensWriteOnlyListedSettings(t *testing.T) {
	var open []string
	for _, d := range Builtin {
		if !d.Owner {
			open = append(open, d.Key)
		}
		if d.Fresh != nil && !d.Owner {
			t.Errorf("%s asks for a recent sign-in but not for the owner", d.Key)
		}
		if d.Secret && !d.Owner {
			t.Errorf("%s is a secret a token may write", d.Key)
		}
	}
	slices.Sort(open)
	for _, k := range open {
		if !slices.Contains(tokenKeys, k) {
			t.Errorf("a token may write %s, which is not on the list", k)
		}
	}
	for _, k := range tokenKeys {
		if !slices.Contains(open, k) {
			t.Errorf("%s is on the list but no token may write it", k)
		}
	}
}

func TestWhatTheHostRunsNeedsARecentSignIn(t *testing.T) {
	want := []string{"docker.socket", "devices.image", "devices.sidecarImage", "sandbox.image", "agents.image", "voice.image"}
	for _, d := range Builtin {
		if slices.Contains(want, d.Key) && (!d.Owner || d.Fresh == nil || !d.Fresh(d.Default) || !d.Fresh("example/other:1")) {
			t.Errorf("%s changes without a recent sign-in", d.Key)
		}
	}
}
