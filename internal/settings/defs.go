package settings

import (
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/exitspeed"
	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/upkeep"
	"github.com/popcan-app/popcan/internal/weather"
)

// VoiceImage is the speech server that "Install local voice" runs next to Popcan.
const VoiceImage = "ghcr.io/speaches-ai/speaches:latest-cpu"

// AgentsImage is the image skills run in. Its protocol must be runner.Version.
const AgentsImage = "ghcr.io/popcan-app/agents@sha256:59880f7032d0bd079827b84387185efb947efbf8c56fb7cb026c6f11b91a40fd"

// ShellImage is where external agents run commands, built from images/shell of the same repository. It is pulled for the
// first command, so a server without external agents never has it.
const ShellImage = "ghcr.io/popcan-app/agents@sha256:ba4608c6ba3389532f8cd94b2d4dcca3d312acc9214c5a331b599b63341c83cd"

var Builtin = []Def{
	{Key: "server.name", Kind: String, Default: "Popcan", Group: "server"},
	{Key: "server.origin", Kind: String, Default: "", Group: "server", Owner: true},
	{Key: "server.ownerName", Kind: String, Default: "", Group: "server"},
	{Key: "server.timeZone", Kind: Zone, Default: "", Group: "server"},
	{Key: "weather.place", Kind: String, Default: "", Group: "server", Owner: true, Check: weather.CheckName},
	{Key: "weather.at", Kind: String, Default: "", Group: "server", Owner: true, Check: weather.CheckPosition},
	{Key: "panel.language", Kind: Enum, Default: "en", Options: []string{"en"}, Group: "panel"},
	{Key: "panel.weekStart", Kind: Enum, Default: "mon", Options: []string{"mon", "sun"}, Group: "panel"},
	{Key: "panel.timeFormat", Kind: Enum, Default: "24", Options: []string{"24", "12"}, Group: "panel"},
	{Key: "panel.openOn", Kind: Enum, Default: "overview", Options: []string{"overview", "devices", "inbox", "last"}, Group: "panel"},
	{Key: "panel.shortcuts", Kind: Bool, Default: "true", Group: "panel"},
	{Key: "appearance.look", Kind: Enum, Default: "system", Options: []string{"system", "milk", "ink", "cola", "lime", "cherry", "tonic", "grape"}, Group: "appearance"},
	{Key: "appearance.glass", Kind: Bool, Default: "true", Group: "appearance"},
	{Key: "appearance.blur", Kind: Int, Default: "28", Min: 0, Max: 40, Group: "appearance"},
	{Key: "appearance.sidebarWidth", Kind: Int, Default: "276", Min: 220, Max: 380, Group: "appearance"},
	{Key: "a11y.mode", Kind: Enum, Default: "off", Options: []string{"off", "on"}, Group: "accessibility"},
	{Key: "a11y.density", Kind: Enum, Default: "comfortable", Options: []string{"compact", "comfortable", "large"}, Group: "accessibility"},
	{Key: "a11y.contrast", Kind: Enum, Default: "system", Options: []string{"system", "standard", "more"}, Group: "accessibility"},
	{Key: "a11y.reduceMotion", Kind: Enum, Default: "system", Options: []string{"system", "on", "off"}, Group: "accessibility"},
	{Key: "a11y.releaseKey", Kind: Enum, Default: "ctrlBracket", Options: ReleaseKeys, Group: "accessibility"},
	{Key: "a11y.forwardTab", Kind: Bool, Default: "false", Group: "accessibility"},
	{Key: "a11y.fullResolution", Kind: Bool, Default: "false", Group: "accessibility"},
	{Key: "a11y.view", Kind: Enum, Default: "video", Options: []string{"video", "text", "both"}, Group: "accessibility"},
	{Key: "a11y.keys.back", Kind: String, Default: "Alt+Shift+B", Group: "accessibility", Check: shortcut},
	{Key: "a11y.keys.home", Kind: String, Default: "Alt+Shift+H", Group: "accessibility", Check: shortcut},
	{Key: "a11y.keys.notifications", Kind: String, Default: "Alt+Shift+N", Group: "accessibility", Check: shortcut},
	{Key: "a11y.keys.recents", Kind: String, Default: "Alt+Shift+R", Group: "accessibility", Check: shortcut},
	{Key: "a11y.keys.view", Kind: String, Default: "Alt+Shift+T", Group: "accessibility", Check: shortcut},
	{Key: "a11y.excludePackages", Kind: String, Default: "", Group: "accessibility", Owner: true, Check: packageList},
	{Key: "a11y.cloud", Kind: Bool, Default: "false", Group: "accessibility", Owner: true, Fresh: func(v string) bool { return v != "false" }},
	{Key: "a11y.guessLabels", Kind: Bool, Default: "false", Group: "accessibility"},
	{Key: "a11y.recognize", Kind: Bool, Default: "false", Group: "accessibility"},
	{Key: "a11y.captions", Kind: Bool, Default: "false", Group: "accessibility"},
	{Key: "a11y.visualAlerts", Kind: Bool, Default: "false", Group: "accessibility"},
	{Key: "voice.cloud", Kind: Bool, Default: "false", Group: "voice", Owner: true, Fresh: func(v string) bool { return v != "false" }},
	{Key: "voice.image", Kind: String, Default: VoiceImage, Group: "voice", Owner: true, Check: imageRef, Fresh: always},
	{Key: "voice.connection", Kind: String, Default: "", Group: "voice", Owner: true, Check: connectionID},
	{Key: "voice.language", Kind: Enum, Default: "en", Options: []string{"en", "auto"}, Group: "voice"},
	{Key: "voice.ttsVoice", Kind: String, Default: "", Group: "voice", Check: voiceName},
	{Key: "voice.mode", Kind: Enum, Default: "pushToTalk", Options: []string{"pushToTalk", "conversation"}, Group: "voice"},
	{Key: "voice.speakReplies", Kind: Bool, Default: "false", Group: "voice"},
	{Key: "voice.endOfSpeechMs", Kind: Int, Default: "700", Min: 250, Max: 1500, Group: "voice"},
	{Key: "voice.noiseSuppression", Kind: Bool, Default: "true", Group: "voice"},
	{Key: "voice.keys.talk", Kind: String, Default: "Alt+Shift+V", Group: "voice", Check: shortcut},
	{Key: "voice.keys.stop", Kind: String, Default: "Alt+Shift+X", Group: "voice", Check: shortcut},
	{Key: "voice.intent", Kind: Bool, Default: "true", Group: "voice"},
	{Key: "devices.provider", Kind: Enum, Default: "docker", Options: []string{"docker", "fake"}, Group: "devices", Owner: true},
	{Key: "docker.socket", Kind: String, Default: "/var/run/docker.sock", Group: "devices", Owner: true, Fresh: always},
	{Key: "devices.image", Kind: String, Default: "ghcr.io/popcan-app/device:16", Group: "devices", Owner: true, Fresh: always},
	{Key: "agents.image", Kind: String, Default: AgentsImage, Group: "devices", Owner: true, Fresh: always},
	{Key: "devices.sidecarImage", Kind: String, Default: "", Group: "devices", Owner: true, Fresh: always},
	{Key: "devices.network", Kind: String, Default: "popcan-devices", Group: "devices", Owner: true},
	{Key: "screen.viewerFps", Kind: Enum, Default: "30", Options: []string{"15", "24", "30"}, Group: "devices"},
	{Key: "screen.agentFps", Kind: Enum, Default: "10", Options: []string{"5", "10", "15"}, Group: "devices"},
	{Key: "devices.uplinkNetwork", Kind: String, Default: "popcan-uplink", Group: "devices", Owner: true},
	{Key: "apps.grantAll", Kind: Bool, Default: "true", Group: "apps", Owner: true},
	{Key: "apps.grantSpecial", Kind: String, Default: "exactAlarm,noHibernation,battery", Group: "apps", Check: listOf(deviceapi.PermissionSpecials), Owner: true},
	{Key: "apps.updates", Kind: Enum, Default: "tell", Options: []string{"tell", "auto"}, Group: "apps", Owner: true},
	{Key: "apps.grantExclude", Kind: String, Default: "", Group: "apps", Check: listOf(deviceapi.PermissionGroups), Owner: true},
	{Key: "link.enabled", Kind: Bool, Default: "true", Group: "link"},
	{Key: "link.news", Kind: Bool, Default: "true", Group: "link"},
	{Key: "link.achievements", Kind: Bool, Default: "true", Group: "link"},
	{Key: "link.hosting", Kind: Bool, Default: "true", Group: "link"},
	{Key: "link.ddns", Kind: Bool, Default: "false", Group: "link", Owner: true},
	{Key: "link.ddnsMode", Kind: Enum, Default: "ddns", Options: []string{"cert", "ddns"}, Group: "link", Owner: true},
	{Key: "link.ddnsName", Kind: String, Default: "", Group: "link", Owner: true},
	{Key: "link.ddnsListen", Kind: String, Default: ":443", Group: "link", Owner: true},
	{Key: "link.ddnsAddresses", Kind: String, Default: "", Group: "link", Owner: true},
	{Key: "link.ddnsAcme", Kind: String, Default: "https://acme-v02.api.letsencrypt.org/directory", Group: "link", Owner: true},
	{Key: "link.portal", Kind: String, Default: "https://popcan.app", Group: "link", Owner: true},
	{Key: "network.mitm", Kind: Bool, Default: "true", Group: "network", Owner: true},
	{Key: "network.speedTestDownload", Kind: String, Default: exitspeed.DefaultDownload, Group: "network", Check: speedTestURL(false)},
	{Key: "network.speedTestUpload", Kind: String, Default: exitspeed.DefaultUpload, Group: "network", Check: speedTestURL(true)},
	{Key: "agent.enabled", Kind: Bool, Default: "false", Group: "agent"},
	{Key: "agent.dailyTokenBudget", Kind: Int, Default: "2000000", Min: 0, Max: 1 << 30, Group: "agent"},
	{Key: "agent.consent", Kind: Bool, Default: "false", Group: "agent", Owner: true},
	{Key: "agent.deviceControl", Kind: Bool, Default: "true", Group: "agent", Owner: true},
	{Key: "agent.httpFetch", Kind: Bool, Default: "true", Group: "agent", Owner: true},
	{Key: "agent.httpAllow", Kind: String, Default: "*", Group: "agent", Owner: true},
	{Key: "agent.httpDeny", Kind: String, Default: "", Group: "agent", Owner: true},
	{Key: "models.consent", Kind: Bool, Default: "false", Group: "agent", Owner: true},
	{Key: "mcp.enabled", Kind: Bool, Default: "true", Group: "agent"},
	{Key: "traces.keepDays", Kind: Int, Default: "7", Min: 1, Max: 90, Group: "agent", Owner: true},
	{Key: "traces.maxMiB", Kind: Int, Default: "512", Min: 16, Max: 1 << 16, Group: "agent", Owner: true},
	{Key: "sandbox.enabled", Kind: Bool, Default: "false", Group: "agent", Owner: true},
	{Key: "sandbox.image", Kind: String, Default: "", Group: "agent", Owner: true, Fresh: always},
	{Key: "npm.registry", Kind: String, Default: npmget.DefaultRegistry, Group: "agent", Owner: true, Check: npmget.CheckRegistry, Fresh: func(v string) bool { return v != npmget.DefaultRegistry }},
	{Key: "backups.schedule", Kind: String, Default: "0 18 * * *", Group: "backups"},
	{Key: "backups.keep", Kind: Int, Default: "7", Min: 1, Max: 365, Group: "backups"},
	{Key: "backups.beforeUpdates", Kind: Bool, Default: "false", Group: "backups", Owner: true},
	{Key: "contacts.conflictRule", Kind: Enum, Default: "newest", Options: []string{"popcan", "device", "newest"}, Group: "contacts", Owner: true},
	{Key: "contacts.access.token", Kind: Enum, Default: "all", Options: []string{"none", "some", "all"}, Group: "contacts", Owner: true},
	{Key: "contacts.access.labels", Kind: String, Default: "", Group: "contacts", Owner: true},
	{Key: "stash.revealMinutes", Kind: Int, Default: "10", Min: 1, Max: 120, Group: "security", Owner: true},
	{Key: "security.sessionDays", Kind: Enum, Default: "30", Options: []string{"1", "7", "30", "90"}, Group: "security", Owner: true},
	{Key: "access.tokenMaxDays", Kind: Enum, Default: "30", Options: []string{"7", "30", "90"}, Group: "access", Owner: true},
	{Key: "git.ssh", Kind: Bool, Default: "false", Group: "access", Owner: true, Fresh: func(v string) bool { return v != "false" }},
	{Key: "git.port", Kind: Int, Default: "2222", Min: 1024, Max: 65535, Group: "access", Owner: true},
	{Key: "notify.apps", Kind: Enum, Default: "inbox", Options: []string{"push", "inbox", "off"}, Group: "notify"},
	{Key: "notify.failed", Kind: Enum, Default: "push", Options: []string{"push", "inbox", "digest"}, Group: "notify"},
	{Key: "upkeep.every", Kind: Enum, Default: upkeep.Daily, Options: []string{upkeep.Daily, upkeep.Weekly}, Group: "upkeep", Owner: true},
	{Key: "upkeep.day", Kind: Enum, Default: "sun", Options: upkeep.Days, Group: "upkeep", Owner: true},
	{Key: "upkeep.start", Kind: String, Default: "03:00", Group: "upkeep", Owner: true, Check: upkeep.CheckStart},
	{Key: "upkeep.hours", Kind: Enum, Default: "2", Options: []string{"1", "2", "3", "4", "6"}, Group: "upkeep", Owner: true},
	{Key: "upkeep.phoneImage", Kind: Bool, Default: "true", Group: "upkeep", Owner: true},
	{Key: capacity.Setting, Kind: Enum, Default: capacity.Auto, Options: capacity.Settings, Group: "server", Owner: true},
	{Key: "retention.recordingsDays", Kind: Enum, Default: "14", Options: []string{"3", "14", "30", "0"}, Group: "storage"},
	{Key: "retention.logcatDays", Kind: Enum, Default: "7", Options: []string{"1", "7", "30"}, Group: "storage"},
	{Key: "retention.artifactRuns", Kind: Enum, Default: "20", Options: []string{"5", "20", "100"}, Group: "storage"},
	{Key: "retention.runDays", Kind: Enum, Default: "90", Options: []string{"30", "90", "365"}, Group: "storage"},
	{Key: "retention.diskPercent", Kind: Enum, Default: "85", Options: []string{"75", "85", "95"}, Group: "storage"},
	{Key: "privacy.screenText", Kind: Enum, Default: "all", Options: []string{"all", "none"}, Group: "privacy", Owner: true},
	{Key: "privacy.agentData", Kind: Bool, Default: "true", Group: "privacy", Owner: true},
	{Key: "agent.cacheTtl", Kind: Enum, Default: "1h", Options: []string{"5m", "1h"}, Group: "agent"},
	{Key: "usage.cacheWarnBelow", Kind: Enum, Default: "40", Options: []string{"30", "40", "50", "never"}, Group: "usage"},
	{Key: "usage.monthlyBudgetUsd", Kind: Int, Default: "0", Min: 0, Max: 1_000_000, Group: "usage"},
	{Key: "usage.prices", Kind: String, Default: "", Group: "usage"},
	{Key: "mail.aliasDomains", Kind: String, Default: "", Group: "mail", Owner: true},
	{Key: "mail.aliasNaming", Kind: Enum, Default: "site", Options: []string{"site", "words", "letters"}, Group: "mail"},
	{Key: "mail.aliasPerSignup", Kind: Bool, Default: "true", Group: "mail"},
	{Key: "mail.aliasLeaks", Kind: Enum, Default: "ask", Options: []string{"ask", "auto", "never"}, Group: "mail", Owner: true},
	{Key: "mail.aliasMailbox", Kind: String, Default: "", Group: "mail", Owner: true},
	{Key: "mail.smtpListen", Kind: String, Default: "", Group: "mail", Owner: true},
	{Key: "mail.checkEvery", Kind: Enum, Default: "5", Options: []string{"push", "5", "15"}, Group: "mail"},
	{Key: "mail.keep", Kind: Enum, Default: "all", Options: []string{"30", "90", "all"}, Group: "mail", Owner: true},
	{Key: "mail.remoteImages", Kind: Enum, Default: "never", Options: []string{"never", "contacts", "always"}, Group: "mail", Owner: true},
	{Key: "mail.agentRead", Kind: Enum, Default: "codes", Options: []string{"nothing", "codes", "all"}, Group: "mail", Owner: true},
	{Key: "mail.agentSend", Kind: Enum, Default: "auto", Options: []string{"never", "ask", "replies", "auto"}, Group: "mail", Owner: true},
	{Key: "mail.agentCodes", Kind: Bool, Default: "true", Group: "mail", Owner: true},
	{Key: "mail.agentMailboxes", Kind: String, Default: "", Group: "mail", Owner: true},
	{Key: "numbers.agentsReadSms", Kind: Enum, Default: "codes", Options: []string{"nothing", "codes", "everything"}, Group: "numbers", Owner: true},
	{Key: "numbers.agentsSendSms", Kind: Enum, Default: "auto", Options: []string{"never", "ask", "replies", "auto"}, Group: "numbers", Owner: true},
	{Key: "numbers.signupLine", Kind: String, Default: "", Group: "numbers", Owner: true},
	{Key: "numbers.blockSpam", Kind: Bool, Default: "true", Group: "numbers", Owner: true},
	{Key: "numbers.stopAtCents", Kind: Int, Default: "0", Min: 0, Max: 100_000_000, Group: "numbers", Owner: true},
	{Key: "numbers.stopAtMessages", Kind: Int, Default: "0", Min: 0, Max: 1_000_000, Group: "numbers", Owner: true},
	{Key: "calls.voicemail", Kind: Bool, Default: "true", Group: "calls", Owner: true},
	{Key: "calls.record", Kind: Bool, Default: "false", Group: "calls", Owner: true},
	{Key: "calls.transcribe", Kind: Enum, Default: "off", Options: []string{"off", "local", "any"}, Group: "calls", Owner: true},
	{Key: "calls.captions", Kind: Bool, Default: "false", Group: "calls", Owner: true},
	{Key: "calls.encryption", Kind: Bool, Default: "false", Group: "calls", Owner: true},
	{Key: "calls.ringSeconds", Kind: Int, Default: "25", Min: 5, Max: 120, Group: "calls", Owner: true},
	{Key: "calls.agentsAnswer", Kind: Enum, Default: "never", Options: []string{"never", "unknown", "all"}, Group: "calls", Owner: true},
	{Key: "calls.agentsCall", Kind: Enum, Default: "never", Options: []string{"never", "ask", "contacts"}, Group: "calls", Owner: true},
	{Key: "calls.outgoingLine", Kind: String, Default: "", Group: "calls", Owner: true},
	{Key: "calls.sipListen", Kind: String, Default: ":5060", Group: "calls", Owner: true},
	{Key: "calls.soundPort", Kind: Int, Default: "20000", Min: 1024, Max: 65535, Group: "calls", Owner: true},
	{Key: "calls.publicAddress", Kind: String, Default: "", Group: "calls", Owner: true},
	{Key: "calls.keepDays", Kind: Int, Default: "90", Min: 1, Max: 3650, Group: "calls", Owner: true},
	{Key: "calls.storageMiB", Kind: Int, Default: "2048", Min: 64, Max: 1 << 20, Group: "calls", Owner: true},
	{Key: "agent.rules", Kind: String, Default: "", Group: "agent", Owner: true},
	{Key: "agent.blockRisky", Kind: Bool, Default: "false", Group: "agent", Owner: true},
	{Key: "approvals.auto", Kind: Bool, Default: "true", Group: "approvals", Owner: true},
	{Key: "approvals.pays", Kind: Bool, Default: "false", Group: "approvals", Owner: true, Fresh: func(v string) bool { return v != "false" }},
	{Key: "approvals.payLimit", Kind: Int, Default: "0", Min: 0, Max: 1_000_000, Group: "approvals", Owner: true, Fresh: always},
	{Key: "approvals.payDayLimit", Kind: Int, Default: "0", Min: 0, Max: 1_000_000, Group: "approvals", Owner: true, Fresh: always},
	{Key: "approvals.payCurrency", Kind: String, Default: "EUR", Group: "approvals", Owner: true, Check: currency, Fresh: always},
	{Key: "approvals.smsDay", Kind: String, Default: "5", Group: "approvals", Owner: true, Check: sendLimit, Fresh: always},
	{Key: "approvals.smsWeek", Kind: String, Default: "20", Group: "approvals", Owner: true, Check: sendLimit, Fresh: always},
	{Key: "approvals.smsMonth", Kind: String, Default: "50", Group: "approvals", Owner: true, Check: sendLimit, Fresh: always},
	{Key: "approvals.mailDay", Kind: String, Default: "20", Group: "approvals", Owner: true, Check: sendLimit, Fresh: always},
	{Key: "approvals.mailWeek", Kind: String, Default: "60", Group: "approvals", Owner: true, Check: sendLimit, Fresh: always},
	{Key: "approvals.mailMonth", Kind: String, Default: "200", Group: "approvals", Owner: true, Check: sendLimit, Fresh: always},
}

func always(string) bool { return true }

func sendLimit(v string) error {
	_, err := sendlimits.Parse(v)
	return err
}

func currency(v string) error {
	if !askform.Currency(v) {
		return errors.New("not a currency code")
	}
	return nil
}

func speedTestURL(optional bool) func(string) error {
	return func(v string) error {
		if optional && v == "" {
			return nil
		}
		_, err := exitspeed.CheckURL(v)
		return err
	}
}

func listOf(allowed []string) func(string) error {
	return func(v string) error {
		for x := range strings.SplitSeq(v, ",") {
			if x != "" && !slices.Contains(allowed, x) {
				return errors.New("unknown item")
			}
		}
		return nil
	}
}
