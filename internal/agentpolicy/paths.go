package agentpolicy

import (
	"maps"
	"slices"
	"strings"
)

// scopes is the act behind every scope a token, a tool or a need of a skill can have. One that is missing is refused.
var scopes = map[string]Act{
	"":                Work,
	"agent.chat":      Work,
	"agent.read":      Work,
	"backups.read":    Work,
	"backups.write":   Work,
	"calendar.read":   Work,
	"calendar.write":  Work,
	"codes.read":      ReadSome,
	"contacts.read":   ReadPeople,
	"contacts.write":  ReadPeople,
	"data.read":       Work,
	"data.write":      Work,
	"devices.a11y":    Drive,
	"devices.control": Drive,
	"devices.read":    Work,
	"devices.write":   Drive,
	"files.read":      Work,
	"files.write":     Drive,
	"inbox.read":      Work,
	"inbox.write":     Work,
	"link.read":       Work,
	"link.write":      Work,
	"mail.read":       ReadSome,
	"mail.send":       Send,
	"mail.write":      Work,
	"mcp.external":    Work,
	"mcp.use":         Work,
	"models.use":      Work,
	"net.fetch":       Work,
	"network.read":    Work,
	"network.write":   Work,
	"numbers.read":    ReadSome,
	"numbers.write":   Work,
	"packs.read":      Work,
	"packs.write":     Work,
	"server.draft":    Work,
	"server.read":     Work,
	"server.run":      Step,
	"servers.read":    Work,
	"settings.read":   Work,
	"settings.write":  Work,
	"shell.read":      Work,
	"skills.draft":    Work,
	"skills.read":     Work,
	"skills.run":      Work,
	"skills.write":    Work,
	"stash.read":      SignIn,
	"stash.write":     SignIn,
	"tasks.read":      Work,
	"tasks.run":       Work,
	"tasks.write":     Work,
	"traffic.read":    Work,
	"traffic.write":   Work,
	"usage.read":      Work,
	"voice.use":       Work,
	"wallet.read":     Work,
	"wallet.write":    Work,
	"widgets.read":    Work,
	"widgets.write":   Work,
}

// OfScope is the act behind a scope.
func OfScope(scope string) (Act, bool) {
	a, ok := scopes[scope]
	return a, ok
}

// Grants says whether a token with this scope may do anything: a scope there is, all of one kind ("mail.*") or all ("*").
func Grants(scope string) bool {
	if scope == "*" {
		return true
	}
	if kind, all := strings.CutSuffix(scope, "*"); all && strings.HasSuffix(kind, ".") {
		for s := range scopes {
			if strings.HasPrefix(s, kind) {
				return true
			}
		}
	}
	_, ok := scopes[scope]
	return ok && scope != ""
}

// steps are the operations of the API and the tools that need an answer of their own beside their scope's. Everything that
// deletes or opens a sign-in stands here; OwnerOnly marks what no token can do, and Work marks what only ends, resets or removes something agents make themselves.
var steps = map[string]Act{
	"calendar-delete":             Delete,
	"calls-delete":                OwnerOnly,
	"conversations-delete":        OwnerOnly,
	"calls-trunks-delete":         OwnerOnly,
	"contacts-delete":             Delete,
	"contacts-merge":              Delete,
	"backups-delete":              OwnerOnly,
	"backups-key-change":          OwnerOnly,
	"backups-key-reveal":          OwnerOnly,
	"backups-move-drop":           OwnerOnly,
	"backups-own-delete":          OwnerOnly,
	"backups-own-restore-cancel":  OwnerOnly,
	"backups-parts-drop":          OwnerOnly,
	"backups-places-dismiss":      OwnerOnly,
	"backups-places-remove":       OwnerOnly,
	"backups-places-sign-in-drop": OwnerOnly,
	"backups-start-over":          OwnerOnly,
	"devices-apps-clear-data":     Delete,
	"devices-packages-uninstall":  Delete,
	"devices-profiles-remove":     Delete,
	"files-delete":                Delete,
	"link-id-delete":              OwnerOnly,
	"link-id-merge":               OwnerOnly,
	"mail-accounts-agents":        OwnerOnly,
	"mail-accounts-delete":        OwnerOnly,
	"net-exit-remove":             Delete,
	"numbers-accounts-delete":     OwnerOnly,
	"numbers-threads-delete":      OwnerOnly,
	"packs-remove":                OwnerOnly,
	"packs-sources-delete":        OwnerOnly,
	"server-apps-apply":           Step,
	"server-apps-copy":            Step,
	"server-apps-restart":         Step,
	"server-apps-start":           Step,
	"server-apps-stop":            Step,
	"skills-delete":               OwnerOnly,
	"stash-clear":                 OwnerOnly,
	"stash-delete":                Delete,
	"stash-earlier-forget":        OwnerOnly,
	"stash-passkey-remove":        OwnerOnly,
	"stash-purge":                 OwnerOnly,
	"wallet-delete":               Delete,

	"stash-earlier-reveal": OwnerOnly,
	"stash-otp":            OwnerOnly,
	"stash-reveal":         OwnerOnly,
	"wallet-secret-reveal": OwnerOnly,
	"widgets-reveal":       OwnerOnly,

	"a11y-fix-delete":               Work,
	"a11y-fixes-delete":             Work,
	"a11y-guesses-forget":           Work,
	"agent-chat-delete":             Work,
	"agent-chat-next-take":          Work,
	"agent-connection-delete":       Work,
	"agent-file-delete":             Work,
	"agent-sign-in-cancel":          Work,
	"agentdata-reset":               Work,
	"apps-closed-forget":            Work,
	"apps-files-delete":             Work,
	"apps-jobs-cancel":              Work,
	"apps-update-sources-delete":    Work,
	"calls-notice-phrase-delete":    Work,
	"calls-waits-close":             Work,
	"devices-apps-clear-cache":      Work,
	"devices-browser-close":         Work,
	"devices-displays-remove":       Work,
	"devices-notifications-clear":   Work,
	"devices-notifications-dismiss": Work,
	"help-revoke":                   Work,
	"home-layout-reset":             Work,
	"inbox-grant-revoke":            Work,
	"inbox-unmute":                  Work,
	"link-id-forget":                Work,
	"mcp-server-delete":             Work,
	"model-role-clear":              Work,
	"settings-reset":                Work,
	"skills-artifact-delete":        Work,
	"skills-editing-end":            Work,
	"skills-remote-delete":          Work,
	"skills-revoke":                 Work,
	"skills-remote-reset-host-key":  Work,
	"tasks-delete":                  Work,
	"traces-delete":                 Work,
	"traffic-flows-clear":           Work,
	"traffic-pin-forget":            Work,
	"traffic-window-close":          Work,
	"voice-phrase-delete":           Work,
	"voice-phrases-forget":          Work,
	"webhooks-delete":               Work,
	"widgets-delete":                Work,

	"server_app_apply": Step,

	"calendar_delete": Delete,
	"contacts_delete": Delete,
	"files_delete":    Delete,
	"wallet_remove":   Delete,

	"memory_delete": Work,
	"tasks_remove":  Work,
	"widget_remove": Work,
}

// OfStep is the act of an operation or a tool that needs an answer of its own, and whether it is listed.
func OfStep(name string) (Act, bool) {
	a, ok := steps[name]
	return a, ok
}

// Steps are the names OfStep knows.
func Steps() []string { return slices.Sorted(maps.Keys(steps)) }
