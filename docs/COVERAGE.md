# Coverage

Features of the panel by screen, not a full list of what a screen does: the route that shows it, the API operations behind it (`operationId`, comma-separated; `client` for what needs no server call) and a status: `done` (works against the real backend), `partial` (works, with limits noted in PLAN.md), `planned` (not built yet), `todo-external` (needs an external integration) or `dropped` (decided against, see DECISIONS.md). `panel:` is a feature of the panel. `design:` is what the first drawings asked for and is still open; what was built or dropped of them is no longer listed (DECISIONS 361). `web/src/coverage.test.ts` fails when a status is unknown or a `done` or `partial` row names a route or an operation that does not exist.

## Achievements

| Item | Route | API | Status |
|---|---|---|---|
| design: Default | /achievements | link-achievements, link-status, link-refresh, link-asset | partial |
| design: Skills | /achievements | link-achievements | partial |
| design: Secret | /achievements | link-achievements, link-asset | partial |
| panel: No progress while statistics are off, said in one sentence (DECISIONS 463) | /achievements | stats-get, link-achievements | done |

## Agent

| Item | Route | API | Status |
|---|---|---|---|
| panel: Approvals, questions and skill change cards of a chat under its thread (not in the design) | /agent/:id | agent-chat-get, inbox-decide, inbox-answer | done |
| panel: Sign-ins agents ask for, answered under the chat (not in the design, DECISIONS 138) | /agent/:id | agent-chat-get, signin-get, signin-answer | done |
| panel: Questions with a form, confirmations and payments, answered under the chat (not in the design, DECISIONS 139) | /agent/:id | agent-chat-get, inbox-get, inbox-answer, inbox-decide | done |
| panel: Approvals: automatic, payments and their limits, block (not in the design, DECISIONS 139) | /settings/:tab | settings-list, settings-put | done |
| panel: SMS and mail limits per day, week and month with what is used, linked from the mail and SMS settings (not in the design, DECISIONS 148) | /settings/:tab | settings-list, settings-put, send-limits | done |
| panel: Live, read-only screen of the phone beside the chat; a click opens the phone (not in the design) | /agent/:id | agent-chat-get, device-get | done |
| panel: The weekly hint about a cheaper model (DECISIONS 463) | /agent/:id | usage-hint, usage-hint-seen, settings-put | done |
| panel: Cards of tools under their call, a widget draft with Save and a switch between web, iPhone and Android sizes (not in the design, DECISIONS 137, 140) | /agent/:id | agent-chat-get, agent-chat-card | done |
| panel: Cards of a run with its steps, last picture and Stop, of Wallet items and of a skill's changes (not in the design, DECISIONS 144) | /agent/:id | agent-chat-get, agent-chat-card, agent-chat-card-read | done |
| panel: Live widget and page cards in a chat, read again while open and pressed with the owner's session; tables, questions and captures link to Pages (not in the design, DECISIONS 212) | /agent/:id | agent-chat-get, widgets-render, widgets-tap, pages-get, pages-tap | done |
| panel: Chats API clients open with agent_chat: who opened it, read-only, Stop (not in the design, DECISIONS 145) | /agent/:id | agent-chats, agent-chat-get, agent-chat-cancel | done |
| panel: Mode and scopes of a new MCP client (not in the design, DECISIONS 145) | /settings/:tab/:part | tokens-create, tokens-list | done |
| panel: Tool output under each tool call of the history (not in the design) | /agent/:id | agent-chat-get | done |
| panel: Suggested replies that fill the box, a message that waits while the agent works, a text that answers the open question, and renaming a chat (not in the design) | /agent/:id | agent-chat-get, agent-chat-update, agent-chat-send, agent-chat-next-take, agent-chat-next-send, inbox-answer | done |
| panel: A chat that a restart cut off says so and goes on by itself, or with Continue (not in the design, DECISIONS 578) | /agent/:id | agent-chat-get, agent-chat-send | done |
| panel: Answers of the built-in agent while they are written (not in the design, DECISIONS 284) | /agent/:id | agent-chat-get | done |
| panel: Agent tools keep device work for the whole turn, display-pixel screenshots and crops, scroll by swipe, ordered UI tree (not in the design, DECISIONS 103) | /agent/:id | agent-chat-get | done |
| panel: External agents: set up, sign in, version, hosts and notes, model, remove (not in the design, DECISIONS 152) | /settings/:tab/:part | agent-externals, agent-external-add, agent-sign-in, agent-sign-in-finish, agent-sign-in-cancel, agent-connection-update, agent-connection-reinstall, agent-connection-delete | done |
| panel: The agent's switches, budget and what keeps it from running, with links to each part (DECISIONS 327) | /settings/:tab | agent-status, settings-list, settings-put | done |
| panel: The map of Settings with a search over every setting, and pages inside pages (DECISIONS 339) | /settings/:tab/:part | settings-list | done |
| panel: Browsers that get push notifications: turn on, test, words on the locked screen, remove (DECISIONS 518) | /settings/:tab | push-devices, push-key, push-device-add, push-device-renew, push-device-words, push-device-test, push-device-delete | done |
| panel: The server's log, only for the owner's session (DECISIONS 337) | /settings/:tab/:part | system-log, system-log-file | done |
| panel: Services of the owner: the list, a new one from Popcan's own tools or by an agent, and the first review (DECISIONS 339, 344) | /settings/:tab/:part/:item | mcp-services, mcp-service-drafts, mcp-service-ready, mcp-service-create, agent-chat-create, skills-applies, skills-apply-take, skills-apply-discard, skills-review, skills-approve, skills-delete | done |
| panel: One service: its keys, tools, limits, daily check, a waiting version, switch and delete (DECISIONS 344) | /settings/:tab/:part/:item | mcp-service-update, mcp-service-delete, mcp-service-key-create, mcp-service-key-delete, skills-reject | done |
| panel: System: what runs and since when, checks of the server, a restart of Popcan that is followed until it is back, and what stopped halfway (DECISIONS 345) | /settings/:tab | system-about, system-doctor, system-restart, system-restart-state, upkeep-status, storage-usage, backups-own-status | done |
| panel: System: updates of Alpine and its kernel for each server, a restart now, when nobody uses it or not at all, and a newer or refused version of Popcan (DECISIONS 493, 494) | /settings/:tab | system-updates, system-updates-check, system-updates-install, system-machine-restart, release-get, release-look | done |
| panel: Disks of each server: how they are, what lies on them, a new one, erasing, taking out (DECISIONS 570) | /settings/:tab/:part | disks-list, disks-orders, disks-look, disks-guest, disks-guest-close, disks-erase, disks-set, disks-check, disks-use, disks-close, disks-forget | done |
| panel: Security check: known vulnerabilities in Popcan, skills, services, widgets and pages, one of them with what fixes it, an agent for it, and hiding it (DECISIONS 495) | /settings/:tab/:part | holes-get, holes-look, holes-give, holes-put-away, settings-put | done |
| panel: Agents are stopped with one switch, said above every page (DECISIONS 345) | /settings/:tab | settings-put | done |
| panel: Models by role: connection, model, where the data goes, consent for skills (not in the design) | /settings/:tab/:part | model-roles, model-role-set, model-role-clear, settings-put | done |
| panel: MCP servers of the owner for chats: add with a token in Stash, switch, who may use it, check now, remove, and per tool use, ask before each call, changes things and allow a new or changed tool (not in the design, DECISIONS 195) | /settings/:tab/:part | mcp-servers, mcp-server-add, mcp-server-update, mcp-server-delete, mcp-server-check, mcp-server-tool | done |
| panel: OAuth sign-in to an MCP server: sign in at the provider and come back, sign in again when it was refused or a tool wants more rights, a client ID of the owner (not in the design, DECISIONS 233) | /settings/:tab/:part | mcp-server-sign-in, mcp-server-sign-in-finish, mcp-server-client | done |

## Apps

| Item | Route | API | Status |
|---|---|---|---|
| design: PhoneTextView | /phone/:part | settings-put, devices-notifications-list, devices-notifications-action | partial |
| design: PhoneTextViewDialog | /phone/:part | settings-put, devices-notifications-list | partial |
| design: PhoneVideoAndText | /phone/:part | settings-put | partial |
| design: PhoneNumbers |  |  | planned |
| design: AppTaskCard.onStart |  |  | planned |
| design: DeviceA.onAct |  |  | planned |
| design: DeviceA.onFixLabel |  |  | planned |
| design: DeviceA.onFocus |  |  | planned |
| design: DeviceA.onNeedMore |  |  | planned |
| design: NumberOverlay.onPick |  |  | planned |
| design: VoiceControl.onEnd |  |  | planned |
| design: VoiceControl.onStart |  |  | planned |
| design: VoiceControl.onStop |  |  | planned |
| panel: Notifications of the phone as a feed with actions and replies in the text view (not in the design, DECISIONS 186) | /phone/:part | devices-notifications-list, devices-notifications-open, devices-notifications-action, devices-notifications-dismiss | done |
| panel: Remappable phone shortcuts Back, Home, Notifications, Recent apps and Video or text (not in the design, DECISIONS 186) | /phone/:part | settings-put | done |
| panel: Special access: battery, background data, over other apps, unknown apps, alarms, hibernation, full screen, all files, links (not in the design) | /apps/:app/:tab | devices-apps-access, devices-apps-access-set | done |
| panel: "Do not read this app" (not in the design, DECISIONS 298) | /apps/:app/:tab | settings-list, settings-put | done |
| panel: Who granted each permission (Popcan, you, the device) and a note when Android refused it (not in the design, DECISIONS 112) | /apps/:app/:tab | devices-apps-permissions | done |
| panel: Read what the app sends: the default, Always or Never, why it is not read, the sites that refuse and where it went lately (not in the design) | /apps/:app/:tab | traffic-capture, traffic-policy-put, traffic-pins, traffic-pin-forget, traffic-flows | done |
| panel: Copies of the app in Android profiles, pause and close (not in the design) | /apps/:app/:tab | devices-profiles-list, devices-profiles-install, devices-profiles-restart, devices-apps-freeze, devices-apps-stop | done |
| panel: Links to the app's data and internet rules (not in the design) | /apps/:app/:tab | client | done |
| panel: Logs: newest entries of Android's log with level and package filters (not in the design) | /phone/:part | devices-logs | done |
| panel: Browser: open an address in the display's Chromium window, reopened when it goes, and close it (not in the design) | /phone/:part | devices-browser-open, devices-browser-close | done |
| panel: The phone: turn on, turn off, restart and what is wrong (not in the design) | /phone | device-get, device-start, device-stop, device-restart, device-fault | done |
| panel: The phone's screens: the owner's own and one for each task, the chosen one live with every way to use it, its question answered in place, "Open task" (DECISIONS 323) | /phone | apps-overview, devices-displays-list, slots-get, slots-action, inbox-get, inbox-decide, inbox-answer | done |
| panel: An app that closed itself right after its start: what Android recorded, try again, the maker's website when the store knows it, close; beside the phone's screen and on the page of the app, and a line in its history (not in the design, DECISIONS 651) | /apps/:app/:tab | apps-overview, apps-closed-forget, devices-apps-launch, apps-get, apps-store-sources, apps-store-app, apps-history | done |
| panel: Setup of the phone: a row for each part with what holds now and a warning (DECISIONS 323) | /phone | net-rules-get, net-exits, backups-own-status, backups-status, settings-list | done |
| panel: The phone's server is away: why, what was known last, what goes on and what waits, only with several servers (DECISIONS 392) | /phone | device-get, machines-list, machines-uses | done |
| panel: The phone moves to another server: where it fits, what is copied, how long it is off and what happens meanwhile, its steps, stopping it, why it did not work, what happens to each app on another processor, phones that lie on other servers, and the way back, also after its server is lost (not in the design) | /phone/:part | phone-move, phone-move-start, phone-move-stop, phone-move-back, phone-move-off, phone-move-apps, phone-move-discard | partial |
| panel: Popcan moves to another server: where it can go, what changes with its address, its steps, the way back and its end (DECISIONS 424) | /settings/:tab/:part | main-move, main-move-start, main-move-stop, main-move-back, main-move-clear, main-aside | partial |
| panel: Take over my servers: a server made from a backup takes the ones of the lost server, and what lies there that the backup does not know (DECISIONS 424) | /settings/:tab/:part | main-taking, main-taking-start, main-taking-leave, main-taking-answer, main-taking-app, main-taking-bring | partial |
| panel: Where the phone runs, chosen before it is made, its deletion, and the logins sent to it, stopped and allowed again, only with several servers (DECISIONS 392) | /phone/:part | phone-place, phone-place-put, phone-delete, phone-logins, phone-logins-put | done |
| panel: Android: software update with a saved copy, the live picture's frames a second, details; Camera and place (not in the design) | /phone/:part | devices-image-update, settings-put, devices-camera-set, devices-settings | done |
| panel: What new apps may do: permissions without asking, the exceptions and special access, owner only (was Settings, not in the design) | /phone/:part | settings-list, settings-put, devices-prefs-update | done |
| panel: Line on Home while the phone is off or keeps stopping (not in the design) | / | device-get, device-start, device-restart | done |
| panel: Copies of the phone: the last one, why the weekly one was not made, room, how often and where to, the way back of a system update, bring back, keep for good, delete, and an empty phone instead of the one that is still to come from another server (DECISIONS 346, 387, 408) | /phone/:part | backups-arriving-empty, backups-phone-plan-get, backups-phone-plan-put, backups-places-list, backups-status, backups-list, backups-create, backups-restore, backups-pin, backups-delete | done |
| panel: Android home screen: take over and give back, screens, new and closed screen, sound, keyboard, uninstall (not in the design) | /phone/:part | slots-get, slots-action, slots-presence, devices-displays-list, devices-displays-create, devices-displays-remove, devices-packages-uninstall | done |
| panel: Notifications on the phone: open, dismiss, whether they go to Inbox (not in the design) | /phone/:part | devices-notifications-list, devices-notifications-open, devices-notifications-dismiss, devices-prefs-update | done |
| panel: Google and Popcan Store: switches, what the phone says, accepted version and date, the agreement to read again (not in the design) | /phone/:part | agreements-get, agreements-decide | done |
| panel: Google accounts on the phone: list, live sign-in that only the owner sees, remove with a warning (not in the design) | /phone/:part | google-accounts-list, google-accounts-sign-in, google-accounts-sign-in-end, google-accounts-remove | done |
| panel: A changed agreement before the panel, one service at a time, with turning off the phone and signing out (not in the design, DECISIONS 347) | / | agreements-get, agreements-decide, device-get, device-start, device-stop, sign-out | done |
| panel: The first setup in ten steps from its link: the server check, the account, accessibility, services, the phone, backups and their key, agents, rights, Stash and what is left (DECISIONS 335, 347) | / | setup-check, setup, setup-progress, setup-step, settings-list, settings-put, agreements-get, agreements-decide, device-get, device-start, agent-connections, agent-connection-create, link-status, backups-own-status, backups-plan-get, backups-plan-put, backups-key-get, backups-key-reveal, backups-key-saved, mail-accounts-list, numbers-overview | done |
| panel: The line about statistics in the setup, and the 12 words on its last page (DECISIONS 463) | / | stats-get, link-status, link-id-words, link-id-kept | done |
| panel: Continue setup and a phone that cannot start, in what needs the owner (DECISIONS 347) | / | setup-progress | done |
| panel: Sign-in with a passkey, the password or a recovery code, a new password, dead links and the wait after too many tries (DECISIONS 347) | / | session-state, sign-in, passkey-sign-in-begin, passkey-sign-in-finish, recover-code, recover, recovery-codes, setup-check | done |
| panel: The end of a sign-in, with more time or a new sign-in that keeps open text, and the page of a restart (DECISIONS 347) | / | session-extend, session-state, sign-out, system-restart, system-restart-state | done |
| panel: Space: what is free on the server, what takes its disk with a way to each part, how full the phone is, which apps take the most, and packages without an icon (DECISIONS 346) | /phone/:part | storage-usage, storage-breakdown, backups-own-status, backups-status, devices-storage, devices-apps-size, devices-packages-list | done |
| panel: Sources of updates: add, remove, why one does not answer; apps that came from files (not in the design) | /apps/updates | apps-update-sources, apps-update-sources-add, apps-update-sources-delete, apps-updates-list | done |
| panel: Installing: added repositories, pasted links, recently looked at, why a store cannot answer (not in the design) | /apps | apps-store-sources, apps-store-search | done |
| panel: Gesture buttons beside the phone's screen and the Full resolution switch (not in the design, DECISIONS 185) | /phone/:part | client, settings-put | done |
| panel: One search over the store and the phone's apps, the views All, Installed and Updates, and which store (not in the design, DECISIONS 324) | /apps | apps-overview, apps-updates-list, apps-store-sources, apps-store-search | done |
| panel: Rows of the phone's apps with Update, Cancel and a menu: open on the phone, pages of the app, remove (not in the design, DECISIONS 324) | /apps/installed | apps-update, apps-jobs-cancel, slots-presence, devices-apps-launch, devices-packages-uninstall | done |
| panel: Install, progress, Open and why not in the list of a store (not in the design, DECISIONS 324) | /apps | apps-store-app, apps-store-install, apps-jobs, apps-jobs-cancel, apps-update | done |
| panel: Add: an app file, a link, a place for apps (not in the design, DECISIONS 324) | /apps | apps-files-install, apps-store-search, apps-update-sources-add | done |
| panel: Skills of the app that have nothing to run yet, and writing one (not in the design, DECISIONS 324) | /apps/:app | skills-list | done |
| panel: Packs: a search over what is here, what can be added and what does not fit, and the ways to their places and to making one (not in the design) | /apps/packs | packs-list, packs-icon | partial |
| panel: A pack: its card with what it can do, a needed setting, one yes, its steps with try again, leave out and an agent; an update with own changes, conflicts and what is new; taken back, going back, keeping as own, taking away (not in the design) | /apps/packs/:source/:pack | packs-get, packs-add, packs-update, packs-choose, packs-join, packs-file, packs-step, packs-back, packs-keep, packs-remove, packs-anyway, packs-notice, packs-notice-agree | partial |
| panel: Where packs come from: a public address or a private one with its key, look again, off, trust another host key, remove (not in the design) | /apps/packs/sources | packs-sources, packs-sources-add, packs-sources-look, packs-sources-off, packs-sources-host, packs-sources-delete | partial |
| panel: Sharing: what others will read, what may be personal, what becomes public, the own copy of the source, the agreement, send or download (not in the design) | /apps/packs/share/:share | packs-share, packs-share-get, packs-share-set, packs-share-send, packs-share-zip, packs-fork-set, packs-fork-host | partial |
| panel: Help for a person who makes a pack, with an agent or by hand (not in the design) | /apps/packs/write | client | partial |
| panel: The installed apps on the server, only with their switch on: a search, what waits and what was kept, open and update in the row, and every app without its data brought back at once (not in the design) | /apps/server/mine | server-apps-list, server-apps-bring, server-apps-versions, server-apps-update, settings-list | partial |
| panel: The shop: a search, kinds of apps, one app shown large with its picture, the checked apps, more apps nobody at Popcan checked, what this server lacks for the others, packs for the phone and of own places, and an installation from the list when nothing is to be asked, after a notice the owner agrees to once (not in the design) | /apps/server | packs-notice, packs-notice-agree, packs-list, server-shelf-list, server-shelf-more, server-shelf-icon, server-shelf-picture, server-shelf-get, server-apps-check, server-apps-draft-put, server-apps-apply | partial |
| panel: A checked app before it is installed: pictures, what of it to include with the memory together, what it does, may reach and needs, first steps, what it goes well with, similar apps and whether one is here already, who makes it, what the installation allows, its questions, the disk when a server has several, one button and the rest under Details (not in the design) | /apps/server/shop/:offer | packs-notice, server-shelf-get, server-shelf-picture, address-apps, server-apps-check, server-apps-draft-put, server-apps-apply | partial |
| panel: An app of the public list before it is installed: that nobody at Popcan tried it, its pictures and who makes it, and step by step with a tick for all it wants (not in the design) | /apps/server/more/:offer | packs-notice, server-shelf-more-get, server-shelf-picture, server-apps-check, server-apps-draft-put, server-apps-apply | partial |
| panel: The first opening of an app Popcan cannot sign in to says how to get in: the name and password Popcan made, that the first person owns it, or the words of its file (not in the design) | /apps/server/app/:server/:part | server-apps-get, server-apps-secret-show, server-apps-card-seen | partial |
| panel: Messages and mail of an app: whether they reach Popcan, where they go, who gets them, a test, setting up and what to enter by hand (not in the design, DECISIONS 610 to 614) | /apps/server/app/:server | server-apps-messages, server-apps-messages-set, server-apps-messages-setup, server-apps-messages-try, server-jobs-get | done |
| panel: Home shows the apps on the server, one press away, or a few to begin with (not in the design) | / | server-apps-list, server-shelf-list, settings-list | partial |
| panel: Add an app from its compose file: written in the editor with completion, explanations and a guide, faults on their lines a moment after typing, a name, open values, what it wishes with one tick, memory, disk and address before the start, and the server and the disk it goes to when there are several (not in the design) | /apps/server/file | server-apps-check, server-apps-draft-put, server-apps-apply | partial |
| panel: An app on the server: state, steps of a job and cancel, why it is not well, one thing to do about it, open, the list of its pages when it has several, what is included with a switch each, first steps, what it goes well with, its address as a QR code, its pictures and facts from the shop, where its data is and the last copy, a new version, whether Popcan signs in without asking, the keys of devices, start, stop, restart, passwords, remove: put away with a last copy, leave its data here or delete it for good (DECISIONS 492), bring back (not in the design) | /apps/server/app/:server | server-apps-get, server-apps-start, server-apps-start-empty, server-apps-stop, server-apps-restart, server-apps-remove, server-apps-put-away, server-apps-put-away-look, server-apps-secret-show, server-apps-copies, server-shelf-get, server-apps-versions, server-apps-update, server-apps-signin, server-apps-signin-put, device-keys-list, device-keys-create, device-keys-end, server-jobs-stop | partial |
| panel: An app that was put away: its last copy, whether it was tried out, where it lies, how long it stays, bring back from one of its copies and to a server, delete for good (DECISIONS 492) | /apps/server/away/:away | server-apps-away-get, server-apps-away-list, server-apps-away-keep, server-apps-away-bring, server-apps-away-delete, backups-places-list | done |
| panel: An app on the server set up with an agent: the button with a wish, installing without one, how far it is, what Popcan checked, the last report and what would fit next (not in the design) | /apps/server/app/:server | server-apps-setup, server-apps-setup-get | partial |
| panel: The chat that sets an app up: the app over it, its steps in words, the owner's yes to a plan with nothing to type or tick, and the list at the end with links to the app, its backups and its settings (not in the design) | /agent/:id | agent-chat-get, server-apps-setup-get, server-apps-setup, server-apps-get, server-apps-check, server-apps-apply | partial |
| panel: Copies of an app on the server: the last one, why none can be made, how often and where to, bring back with a copy of now, delete (not in the design) | /apps/server/app/:server/:part | server-apps-copies, server-apps-copy, server-apps-copy-plan, server-apps-copy-delete, server-apps-restore, backups-places-list | partial |
| panel: New versions of an app on the server: what is new in each part, what changes and what happens, looking again, the update (not in the design) | /apps/server/app/:server/:part | server-apps-versions, server-apps-versions-look, server-apps-versions-alone, server-apps-update | partial |
| panel: An app on the server moves to another one: where it fits, how long it takes and how long it is closed, and the way back of a move or an update (not in the design) | /apps/server/app/:server/:part | server-apps-targets, server-apps-move, server-apps-back, server-jobs-stop, machines-list | partial |
| panel: Log, memory and address of an app on the server, and a change that waits (not in the design) | /apps/server/app/:server/:part | server-apps-logs, server-apps-check, server-apps-draft-put, server-apps-apply | partial |
| panel: The files of an app on the server in one editor: compose file, own changes and files beside it, new, chosen, dropped, renamed and removed, one used in the compose file, work kept until it is applied, one thing at a time on a phone (not in the design) | /apps/server/app/:server/:part | server-apps-files-list, server-apps-files-read, server-apps-files-upload, server-apps-files-check, server-apps-files-change, server-apps-check | partial |
| panel: The history of the files of an app on the server: versions, what each changed, back to one of them (not in the design) | /apps/server/app/:server/:part | server-apps-history, server-apps-history-diff, server-apps-history-back | partial |
| panel: The own folder of an app on the server: what is in it, and files of any size sent in parts (not in the design) | /apps/server/app/:server/:part | server-apps-data, server-apps-data-upload, server-apps-data-upload-part, server-apps-data-upload-finish | partial |
| panel: The shared folders of each server: how much they hold and what is free before their copies are turned on, how often and where to, a copy now, bring back beside or over what is there, delete (not in the design) | /apps/server/shared | server-shared-list, server-shared-plan, server-shared-copy, server-shared-restore, server-shared-delete, backups-places-list | partial |
| panel: The address of apps on the server and what always holds (not in the design) | /apps/server/settings | settings-list, settings-put, settings-reset | partial |
| panel: The switch of apps on the server with one plain warning (not in the design) | /settings/:tab | settings-put | partial |

## Backups

| Item | Route | API | Status |
|---|---|---|---|
| panel: Where the backups stand in one sentence with its next step, and what is backed up (DECISIONS 346, 374) | /backups | backups-own-status, backups-own-list, backups-own-create, backups-status | done |
| panel: Apps on the server that the file for moving leaves behind, before it is made (not in the design) | /backups/:thing | server-apps-list, machines-list | partial |
| panel: The last copy of each app on the server among what is backed up, only with their switch on (not in the design) | /backups | server-apps-list, server-apps-copies | partial |
| panel: The backups of Popcan: when, why, what was new, where each lies, keep for good, delete (DECISIONS 374) | /backups/:thing | backups-own-list, backups-own-pin, backups-own-delete, backups-own-create | done |
| panel: A restore: what goes back, what stays and what is missing, from which place, its steps, the restart and what it did (DECISIONS 346, 374) | /backups/:thing | backups-own-restore, backups-own-restore-cancel, backups-own-status, system-restart, system-restart-state | done |
| panel: Places: Nextcloud or WebDAV, another disk, and SFTP with its key and S3 under More, another server of this Popcan where there is one, the test with the step that failed, change, remove (DECISIONS 374) | /backups | backups-places-list, backups-places-look, backups-places-add, backups-places-change, backups-places-test, backups-places-remove, machines-list | done |
| panel: A place at Google Drive, Dropbox or OneDrive: sign in at its page, sign in again (not in the design, DECISIONS 465) | /backups | backups-places-clouds, backups-places-sign-in, backups-places-sign-in-get, backups-places-sign-in-code, backups-places-sign-in-drop | done |
| panel: The same in the first setup, for a server with backups there (not in the design, DECISIONS 465) | / | setup-restore-clouds, setup-restore-sign-in, setup-restore-sign-in-get, setup-restore-sign-in-code | done |
| panel: One app of the phone, one skill or one page put back alone, with the way back (not in the design, DECISIONS 465) | /backups/:thing | backups-parts-of, backups-parts-list, backups-parts-put, backups-parts-undo, backups-parts-drop | done |
| panel: The backup key: show, copy, download, say it is saved, check, put back, change, start over (DECISIONS 374) | /backups | backups-key-get, backups-key-reveal, backups-key-saved, backups-key-compare, backups-key-put, backups-key-change, backups-start-over | done |
| panel: How often and how many: Light, Full, Off or in detail, where to, recordings of calls, and the copies of the phone before updates (DECISIONS 374) | /backups | backups-plan-get, backups-plan-put, settings-list, settings-put | done |
| panel: A backup of another server instead of the setup: a file or a place, the key, the day, what is in it, the old server off, the restart and what is left to do (DECISIONS 388) | / | setup-restore-get, setup-restore-upload, setup-restore-piece, setup-restore-file, setup-restore-look, setup-restore-place, setup-restore-disks, setup-restore-key, setup-restore-show, setup-restore-start, setup-restore-restart, setup-restore-stop, session-state | done |
| panel: Move to another server: one file of any backup, the key, the next steps (DECISIONS 388) | /backups/:thing | backups-move-get, backups-move-start, backups-move-download, backups-move-drop, backups-own-list, backups-key-reveal | done |
| panel: Places the restored server knew: go on there or forget them (DECISIONS 388) | /backups | backups-places-list, backups-places-accept, backups-places-dismiss | done |
| panel: Reading back a place, in parts or whole, and trying the newest backup (DECISIONS 374) | /backups | backups-places-check, backups-places-try, backups-places-list | done |
| panel: What skills asked to back up, with sizes or why it is missing, and restored app files that wait (not in the design, DECISIONS 150) | /backups | backups-own-list, backups-own-status | done |

## Calendar

| Item | Route | API | Status |
|---|---|---|---|
| panel: Editing or deleting an event of Popcan, one time of a series or all of them (not in the design, DECISIONS 359, 535) | /calendar | calendar-get, calendar-update, calendar-delete | done |
| panel: The reminders and people that came with an event (not in the design, DECISIONS 538) | /calendar | calendar-get | done |
| panel: The phone's calendars, which are left out, and why bookings offer no times (not in the design, DECISIONS 305) | /calendar | calendar-phone, calendar-phone-set | done |

## Contacts and calls

| Item | Route | API | Status |
|---|---|---|---|
| design: AgentAnswers | /contacts |  | todo-external |
| design: AccessMatrix.onLevelChange: Agents and clients | /contacts | settings-put | partial |

## Apps data

| Item | Route | API | Status |
|---|---|---|---|
| panel: Switch between Android profiles when inspecting live app databases (not in the design) | /apps-data | appsdata-list, appsdata-tables, appsdata-rows | done |

## Files

| Item | Route | API | Status |
|---|---|---|---|
| panel: Folders and a file open one at a time on a narrow screen (DECISIONS 348) | /files | files-list, files-rename, files-transfer, files-delete | done |
| panel: The app a file came from and how, and all files of one app | /files | files-list, files-saved | done |
| panel: Send a file to an app on the server: sent, the app is off, failed | /files | files-takers, files-send | done |

## Help

| Item | Route | API | Status |
|---|---|---|---|
| panel: Topics with articles of popcan.app and what Popcan's own checks found (DECISIONS 466) | /help | tickets-help, tickets-checks | done |
| panel: A letter to support that shows what goes along, each part can be left out, and a draft kept on the server (DECISIONS 466) | /help | tickets-help, tickets-checks, tickets-draft, tickets-open, link-status | done |
| panel: A ticket with both sides, its states and reasons, Use again, close and delete (DECISIONS 466) | /help | tickets-get, tickets-write, tickets-close, tickets-delete | done |
| panel: A new answer beside the account, on Home and in the Inbox, without a word of it (DECISIONS 466) | / | shell-status, tickets-help, inbox-list | done |
| panel: Letters that will not arrive are named before the ID is replaced, forgotten or deleted (DECISIONS 466) | /settings/:tab/:part | tickets-help, link-status | done |

## Overview

| Item | Route | API | Status |
|---|---|---|---|
| panel: The task composer: which agent works, the way to the agent settings, voice, a task filled in by a link, and the start of a chat (not in the design, DECISIONS 325) | / | agent-status, agent-connections, agent-chat-create, voice-status | done |
| panel: Files attached to a message stand as chips above Send and then inside the message they came with, pictures as pictures (not in the design, DECISIONS 329, 330) | /agent/:id | agent-file-upload, agent-file-delete, agent-chat-create, agent-chat-send, agent-chat-get | done |
| panel: What needs the owner, answered in its row: requests of the Inbox, the phone that is off, low space and the backup key (DECISIONS 325, 343) | / | inbox-list, inbox-get, inbox-decide, inbox-answer, inbox-reply, signin-get, signin-answer, device-get, device-start, device-restart, home-server, backups-own-status, backups-key-reveal, backups-key-saved | done |
| panel: Today and this server as widgets the panel fills itself (not in the design, DECISIONS 325) | / | home-widgets, calendar-range, home-server | done |
| panel: A widget says which shortcut or action failed on its last run (not in the design) | / | home-widgets | done |
| panel: Agent and skill widgets show every block of the kit's widget schema: images, QR codes and barcodes, charts, counters, lists, rows, buttons and Wallet passes (not in the design) | / | home-widgets | done |
| panel: Widgets with a face: one picture, rows, buttons and interactive blocks drawn by the kit, in three sizes (not in the design, DECISIONS 140) | / | home-widgets | done |
| panel: Check, count with undo, choose and send text in a widget; the server keeps the values for every screen and runs the skill function the widget names (not in the design, DECISIONS 140, 141) | / | widgets-tap | done |
| panel: A widget button that pays asks in the Inbox first and links there (not in the design, DECISIONS 141) | / | widgets-tap, inbox-list | done |
| panel: A widget row or button opens a page of the panel (not in the design, DECISIONS 141) | / | widgets-tap | done |
| panel: Without the server the widgets stay, with the time of their data (not in the design, DECISIONS 141) | / | home-widgets | done |
| panel: Show a code kept behind a tap (not in the design, DECISIONS 140) | / | widgets-reveal | done |
| panel: A widget button with fields asks for them in a form that names the skill, and runs the function with them (not in the design) | / | widgets-tap | done |
| panel: A widget drawn by a view offers only its declared sizes, says why it is not up to date and opens its big table with search, filters and child rows (not in the design, DECISIONS 149) | / | home-widgets, views-table | done |
| panel: The address of a widget's picture for a phone: made, shown once, replaced and stopped in the widget's menu; Settings lists all of them (not in the design, DECISIONS 241) | / | widgets-key, widgets-key-create, widgets-key-revoke, tokens-list, tokens-revoke | done |
| panel: Credit for the weather under widgets that show it (not in the design, DECISIONS 154) | / | views-list | done |
| panel: Pages that skills draw, as a list with their state (not in the design, DECISIONS 154) | /pages | pages-list | done |
| panel: A page: text, tables with search, filters, sorting and picked rows, grids, widgets, tabs, pictures (not in the design, DECISIONS 154) | /pages/:skill/:name | pages-get, views-table | done |
| panel: Pages for visitors: the list, one page with its links, what strangers can do, stop sharing (DECISIONS 290, 344) | /shared-pages/:shared | shared-pages, shared-page-link-create, shared-page-link-delete, shared-page-updates-set, shared-page-withdraw | done |
| panel: The path that puts a page online and the review of a waiting version (DECISIONS 290, 344) | /shared-pages/:shared/:part | shared-page-preview, shared-page-publish | done |
| panel: Buttons of a page, with fields and picked rows, and what became of a press (not in the design, DECISIONS 154) | /pages/:skill/:name | pages-tap | done |
| panel: Ask the agent about picked rows of a page in a new chat (not in the design, DECISIONS 154) | /pages/:skill/:name | pages-ask | done |
| panel: A capture block of a page takes a photo, a scanned document or a code and gives it to the skill's function (not in the design, DECISIONS 204) | /pages/:skill/:name | pages-capture | done |
| panel: A widget or page link opens a page of a skill with the params it declares; a set never drawn is drawn within a minute (not in the design, DECISIONS 204) | /pages/:skill/:name | pages-get, open-resolve | done |
| panel: Three ideas that fill the box of a new task (DECISIONS 348) | / | client | done |

## Inbox

| Item | Route | API | Status |
|---|---|---|---|
| panel: Open chat and Open skill on items from a chat or about a skill (not in the design) | /inbox/:id | client | done |
| panel: Open task on a notice of a schedule an agent made, changed or removed (not in the design) | /inbox/:id | client | done |
| panel: Skill change cards with the diff, Keep/Revert and Send to review/Discard (not in the design) | /inbox/:id | inbox-get, inbox-answer | done |
| panel: Sign-ins agents ask for: a saved one, typed once with a choice to save, on the phone, and refusal (DECISIONS 138, 343) | /inbox/:id | inbox-list, signin-get, signin-answer, apps-overview | done |
| panel: A page for one sign-in, for clients that show no cards (not in the design, DECISIONS 138) | /sign-in/:signIn | signin-get, signin-answer | done |
| panel: Questions with a form, and the amount and recipient of a payment (not in the design, DECISIONS 139) | /inbox/:id | inbox-list, inbox-answer, inbox-decide | done |
| panel: One card for every question: more time, always, how it ended and where it was answered (DECISIONS 343) | /inbox/:id | inbox-get, inbox-decide, inbox-answer, inbox-extend | done |
| panel: Inbox settings: muted senders, what is allowed always, the way to the settings (DECISIONS 343) | /inbox | inbox-mutes-list, inbox-unmute, inbox-grants-list | done |
| panel: The limit that stopped an SMS or mail, with a link to where it is changed (not in the design, DECISIONS 148) | /inbox/:id | inbox-list, inbox-decide | done |
| panel: Notifications gone from the device, "Open on the device" or "Open the app", and replies and actions that start a stopped device first (not in the design) | /inbox/:id | inbox-list, inbox-open, inbox-reply, inbox-action | done |
| panel: More time for a pending approval or question (not in the design, DECISIONS 185) | /inbox/:id | inbox-extend | done |
| panel: What an app on the server wrote: one row for a day with the last three, one opened message with its link or code, all of a day, and the way to change where they come (not in the design, DECISIONS 613) | /inbox/:id | inbox-list, app-posts-list, app-posts-get, server-apps-messages | done |

## Mail

| Item | Route | API | Status |
|---|---|---|---|
| design: Button.onClick: Open |  |  | todo-external |
| design: Button.onClick: Open logs |  |  | todo-external |
| design: Button.onClick: Renew |  |  | todo-external |
| design: Button.onClick: Restart |  |  | todo-external |
| design: SettingsSelect.onValueChange: DavMail mode |  |  | todo-external |
| design: Switch.onCheckedChange: Share calendars and contacts |  |  | todo-external |
| panel: Open the link of a mail on the phone (not in the design, DECISIONS 307) | /mail | mail-messages-open-link | done |
| panel: Mailboxes agents may see, answered for every mailbox there is now and asked at a new one (DECISIONS 342) | /mail | mail-accounts-agents, mail-accounts-create | done |
| panel: Codes from texts and apps above the list (DECISIONS 342) | /mail | codes-list | done |
| panel: Mail apps on the server wrote, without the words of mail for others, "Show anyway" and "Choose whose it is" (not in the design, DECISIONS 612) | /mail | app-posts-list, app-posts-get, app-posts-read, app-posts-delete, app-posts-show, app-posts-whose, server-apps-messages | done |

## Internet

| Item | Route | API | Status |
|---|---|---|---|
| design: Vpn | /internet | net-exits, net-safety-get, net-rules-get, net-apply-status | partial |
| design: Routing | /internet | net-rules-get, net-exits, net-traffic-today, net-rules-test | partial |
| design: RoutingInvalid | /internet | net-rules-get | partial |
| design: RoutingRuleEditor.onAdd | /internet | net-rules-put | partial |
| design: RoutingRuleEditor.onEdit | /internet | net-rules-put | partial |
| design: VpnImportOptions.onImport: Add a connection | /internet | net-exit-import, net-exit-import-openvpn | partial |
| panel: Keep apps off this server's network: automatic, off or chosen subnets (not in the design) | /internet | net-lan, net-safety-put | planned |
| panel: Country and tags of an exit, which skills ask for (not in the design, DECISIONS 150) | /internet | net-exit-update | done |
| panel: The rules as rows on a narrow screen, with the place, the switch and Delete in what a row opens (DECISIONS 348) | /internet | net-rules-get, net-rules-put, net-rules-test | done |
| panel: Downloads that wait or are refused: for which apps, why and what helps (DECISIONS 396) | /internet | net-apply-status | done |
| panel: Servers of the owner as places the phone's apps use the internet from, only with several servers (DECISIONS 392) | /internet | machines-list, net-exits | done |

## News

| Item | Route | API | Status |
|---|---|---|---|
| design: Default | /news | link-news, link-status, link-asset | partial |
| design: ImageUpdate | /news | link-news, link-asset | partial |

## Settings

| Item | Route | API | Status |
|---|---|---|---|
| design: VoicePage | /settings/:tab/:part | settings-list, settings-put, settings-reset | partial |
| design: Button.onClick: Check now |  |  | todo-external |
| design: Button.onClick: Connect |  |  | todo-external |
| design: Button.onClick: Remove |  |  | planned |
| design: Button.onClick: Rotate now |  |  | planned |
| design: Button.onClick: Show public key | /skills | skills-remote | partial |
| design: DropdownMenuItem.onSelect |  |  | planned |
| design: SettingsSelect.onValueChange: Give the keyboard back |  |  | planned |
| design: SettingsSelect.onValueChange: Passing messages stay |  |  | planned |
| design: SettingsSelect.onValueChange: Speech-to-text model | /settings/:tab | settings-put | partial |
| design: SettingsSelect.onValueChange: Text-to-speech model | /settings/:tab | settings-put | partial |
| design: SettingsSelect.onValueChange: Voice | /settings/:tab/:part | settings-put | partial |
| design: VoiceControl.onEnd |  |  | planned |
| design: VoiceControl.onStart |  |  | planned |
| design: VoiceControl.onStop |  |  | planned |
| panel: How do you use your computer, shortcut keys and the accessibility statement on the Accessibility page (not in the design, DECISIONS 186) | /settings/:tab | settings-put | done |
| panel: Agents see traffic and app data switch (not in the design) | /settings/:tab/:part | settings-put | done |
| panel: Capture app traffic switch for every app without a choice of its own (not in the design) | /settings/:tab | settings-put | done |
| panel: phone that captures apps only after a restart (Restart) or an image update, under the capture switch (not in the design) | /settings/:tab | device-get, traffic-capture-device, device-restart | done |
| panel: Keep run traces and space for traces (not in the design) | /settings/:tab/:part | settings-put | done |
| panel: Mark an MCP client that works on its own (not in the design, DECISIONS 138) | /settings/:tab/:part | tokens-list, tokens-autonomous | done |
| panel: Service time: the window, whether it updates the phone's system, the next window, Run now and what it did last time (not in the design, DECISIONS 179) | /settings/:tab/:part | settings-list, settings-put, upkeep-status, upkeep-run | done |
| panel: What a token gets, everyday or developer tools, chosen when it is made or later, and what the agent may do in its chats (not in the design, DECISIONS 145) | /settings/:tab/:part | tokens-list, tokens-create, tokens-mode, tokens-chat-rights | done |
| panel: Git over SSH to the skills: switch, port, clone command, key of the server, the owner's public keys (not in the design, DECISIONS 155) | /settings/:tab/:part | git-access, git-keys-add, git-keys-delete, settings-put | done |
| panel: Address: how Popcan opens now, the way there, the check and each thing to mend with its steps, moving and turning off (DECISIONS 273, 346) | /settings/:tab | address-get, settings-put, address-check, address-check-result, tunnel-get | done |
| panel: Your own domain and the guide for a proxy (DECISIONS 346) | /settings/:tab/:part | address-get, settings-list, settings-put | done |
| panel: Cloudflare tunnel: what Cloudflare can read, token, domain and names, state, disconnect (DECISIONS 296, 346) | /settings/:tab/:part | tunnel-get, tunnel-zones, tunnel-connect, tunnel-disconnect | done |
| panel: Your apps: how the apps on the server are reached, names through the tunnel or an own domain, what is missing, a check of each; only while they are on (DECISIONS 417) | /settings/:tab/:part | address-apps, tunnel-apps, tunnel-apps-again, address-check, address-check-result, settings-put | done |
| panel: Connect other programs: claude.ai or another, address, key and steps, the programs that have a key (DECISIONS 273, 346) | /settings/:tab/:part | address-get, tokens-list, tokens-create, tokens-revoke | done |
| panel: People: who is invited, what each may open, a warning for an app without accounts or one that shows all shared folders, who has an account by itself and who is not joined, a new link, sign out, the sign-ins kept for the apps, remove; hidden while server apps are off (not in the design) | /settings/:tab/:part/:item | people-list, people-update, people-apps-put, people-invite-again, people-sign-out, people-login-put, people-login-delete, people-remove | done |
| panel: Invite somebody: the name, the apps they may open and a link shown once (not in the design) | /settings/:tab/:part | people-invite | done |
| panel: An invited person accepts the link with a passkey (not in the design) | /invite | me-invite-check, me-invite-begin, me-invite-finish | done |
| panel: Home of an invited person: the apps opened for them, the sign-in kept for one and the keys of their devices (not in the design) | /my-apps | me-get, me-apps, me-login-show, me-keys-list, me-keys-create, me-keys-end, me-sign-in-begin, me-sign-in-finish | done |
| panel: Messages and mail apps wrote to an invited person, and whether the owner opened one (not in the design, DECISIONS 612) | /my-apps/messages | me-messages-list, me-messages-read, me-messages-delete | done |
| panel: Account of an invited person: their passkeys and browsers (not in the design) | /my-apps/account | me-passkeys-list, me-passkeys-begin, me-passkeys-finish, me-passkeys-rename, me-passkeys-delete, me-sessions-list, me-sessions-end, me-sign-out | done |
| panel: The way into an app from its own address, for the owner and for invited people (not in the design) | /open/:app | door-enter, door-open | done |
| panel: An app on the server inside the panel: the question before the first sign-in, signed in, what to do when that failed, and a new tab where it works in no frame | /apps/server/app/:server/:part | door-open, server-apps-signin, server-apps-signin-put | partial |
| panel: popcan.app ID shown (not in the design) | /settings/:tab/:part | link-status | done |
| panel: popcan.app ID create with confirm step (not in the design) | /settings/:tab/:part | link-id-create | done |
| panel: popcan.app ID restore from 12 words (not in the design) | /settings/:tab/:part | link-id-restore | done |
| panel: popcan.app ID forget (not in the design) | /settings/:tab/:part | link-id-forget | done |
| panel: popcan.app ID merge from the other ID's 12 words (not in the design) | /settings/:tab/:part | link-id-merge | done |
| panel: popcan.app ID delete with a typed word (not in the design) | /settings/:tab/:part | link-id-delete | done |
| panel: popcan.app ID export request, pending since and download (not in the design) | /settings/:tab/:part | link-id-export-request, link-id-export-download, link-status | done |
| panel: The 12 words of the ID, shown again until the owner says they are kept (DECISIONS 463) | /settings/:tab/:part | link-id-words, link-id-kept | done |
| panel: Statistics on or off, why they are off, and what that means for achievements (DECISIONS 463) | /settings/:tab/:part | stats-get, stats-switch | done |
| panel: What was sent: every batch in words and as it left, and an example before the first (DECISIONS 463) | /settings/:tab/:part | stats-sent, stats-get | done |
| panel: Deleting what was sent, after a question (DECISIONS 463) | /settings/:tab/:part | stats-erase, stats-get | done |
| panel: The mark Recommended with level, reason and age where a model is chosen (DECISIONS 463) | /settings/:tab/:part | usage-advice | done |
| panel: Place for the weather, typed or from the browser, and off (not in the design, DECISIONS 154) | /settings/:tab | settings-put, settings-reset | done |
| panel: Accessibility: accessibility mode, size, contrast, motion, how long passing messages stay, the key that gives the keyboard back, Tab to the phone, full resolution, who reads the screen and the apps that are not read (not in the design, DECISIONS 185, 298) | /settings/:tab | settings-list, settings-put | done |
| panel: Voice: what listens and speaks (the roles stt and tts), where audio goes, cloud voice, how you talk, the pause that ends a phrase, noise suppression, spoken replies and the talk and stop shortcuts (not in the design, DECISIONS 187) | /settings/:tab/:part | voice-status, settings-list, settings-put, settings-reset | done |
| panel: Components: speech recognition and voices with their version, an update and its trial, newest or fixed, their removal, and thanks to the people who made them | /settings/:tab | speech-components, speech-components-look, speech-components-update, speech-components-remove, settings-put | done |
| panel: Languages and voices: a search over all of them, the owner's with a sample of each voice, a download with its progress and Cancel | /settings/:tab/:part | speech-languages, speech-job-stop, speech-sample | done |
| panel: One language: understanding it, its voices with a sample, size, author and terms of use before the download, the one in use, removal | /settings/:tab/:part | speech-language, speech-plan, speech-add, speech-change, speech-language-remove, speech-voice-remove, speech-terms, speech-sample, speech-job-stop | done |
| panel: voice bar (VoiceControl) in the Agent chat and app work chats: push to talk drafts, conversation sends (gathers the words where a message starts a new chat), stop and sleep handled first, replies read aloud where their message was written; the sockets for listening and reading aloud are raw | /agent/:id | client, voice-status | done |
| panel: voice commands on the phone's screen: global commands, scrolling, numbers (NumberOverlay), names, grid (GridOverlay) and dictation; the listening and accessibility sockets are raw | /phone/:part | client, voice-status, devices-input-dictate | done |
| panel: Accessibility, Fixing apps: the models for voice requests and for guessed names and recognised screens, where screen contents go, guessing names, recognising screens, forgetting guesses (not in the design, DECISIONS 188, 189) | /settings/:tab/:part | a11y-status, a11y-guesses-forget, settings-put | done |
| panel: Accessibility, Your fixes: the owner's fixes by app, delete one or an app's, export and import an app's as a file (not in the design, DECISIONS 189) | /settings/:tab/:part | a11y-fixes, a11y-fix-delete, a11y-fixes-delete, a11y-fixes-export, a11y-fixes-import | done |
| panel: Voice, Your way of saying commands: understanding other requests, the owner's phrases, recording one, deleting one or all (not in the design, DECISIONS 188) | /settings/:tab/:part | voice-phrases, voice-phrase-add, voice-phrase-delete, voice-phrases-forget, settings-put | done |
| panel: voice requests the commands do not cover on the phone's screen (one action or a spoken numbered choice), assist with spoken progress and stop, confirm and deny by an approval's code, fill code, the app's own voice commands (DECISIONS 188, 189) | /phone/:part | voice-intent, devices-apps-launch, agent-chat-create, agent-chat-get, agent-chat-cancel, inbox-list, inbox-decide, devices-input-fill-code | done |
| panel: Fix label in the mirror's context menu: name, role, hide and a voice command of one element (not in the design, DECISIONS 189) | /phone/:part | a11y-fix-add | done |
| panel: the Reader tab of the text view and Recognize screen (DECISIONS 189); recognition goes through the raw accessibility socket | /phone/:part | devices-a11y-reader | done |
| panel: the panel's microphone as the phone's microphone (More menu on the phone's screen); the microphone socket is raw | /phone/:part | client, device-get | done |
| panel: captions of the phone's sound under its screen with their history, and typed text said into the phone's microphone (not in the design, DECISIONS 190); the captions socket is raw | /phone/:part | voice-status, devices-microphone-say | done |
| panel: speech written down on this device: whether it may, the files for it, and the yes of a day for the statistics (DECISIONS 472); the files and the listening socket are raw | /settings/:tab | speech-place, speech-place-used | done |
| panel: Accessibility, Hearing: captions of the phone's sound and visual alerts; visual alerts over every page from the shell's status (not in the design, DECISIONS 190) | /settings/:tab | settings-put, shell-status | done |
| panel: Ask for help from the phone's menu: mode, time, the link, its state, revoke and the last links; the helper's page at /help/<token> (six states as drawn, DECISIONS 358) sits outside the panel's routes and its screen socket is raw (not in the design, DECISIONS 191) | /phone/:part | help-create, help-list, help-revoke, help-visit, help-claim | done |
| panel: Servers of the owner: the list, one with its room, name, checks, update and way out to the internet, and adding one with a command that works once, only with several servers turned on (DECISIONS 392) | /settings/:tab/:part/:item | machines-list, machines-get, machines-uses, machines-rename, machines-exit-put, machines-check, machines-update, machines-code-create, machines-code-get, machines-code-drop | done |
| panel: A server is removed when nothing is on it, or for good when it is lost (DECISIONS 392) | /settings/:tab/:part/:item | machines-remove, machines-uses, machines-get, backups-places-list | done |

## Shell

| Item | Route | API | Status |
|---|---|---|---|
| panel: One line on top, tabs under it and an item in place of its list on a narrow screen (DECISIONS 348) | / | client | done |

## Numbers

| Item | Route | API | Status |
|---|---|---|---|
| panel: Calls into text: the switch with the address recordings go to, the text under a recording with both sides, ask again, search (not in the design, DECISIONS 147) | /calls | settings-put, model-roles, calls-transcript, calls-transcribe, calls-list | done |
| panel: Recording: which calls, the notice with its dialog and the owner's own phrase, when it starts, how long it is kept, each side alone, the button on the card of a call; dialling any number (not in the design, DECISIONS 289) | /calls/:tab | settings-put, calls-notice, calls-notice-set, calls-notice-phrase-set, calls-notice-phrase-delete, calls-list | done |
| panel: Own SIP server: encryption of one connection, why it was refused, the next extension on it (not in the design, DECISIONS 295) | /calls/:tab | calls-overview, calls-trunks-create, calls-trunks-update | done |
| panel: Numbers: lines, accounts, this month, who listens, recording, in and out, with a dialog for each thing (DECISIONS 341) | /calls/:tab | numbers-overview, numbers-usage, numbers-accounts-create, numbers-accounts-update, numbers-accounts-refresh, numbers-accounts-delete, numbers-lines-update, numbers-lines-release, calls-overview, calls-routes-set, calls-trunks-create, calls-trunks-update, calls-trunks-delete, calls-trunks-certificate, calls-notice, calls-notice-set, calls-notice-phrase-set, calls-notice-phrase-delete, model-roles, model-role-set, agent-connections, settings-list, settings-put | done |
| panel: A FRITZ!Box: the administrator password once, then a user, codes and a telephone of Popcan on it with one press, how SMS are confirmed, its state on the number, another certificate, disconnect (not in the design, DECISIONS 501, 511) | /calls/:tab | numbers-boxes-create, numbers-boxes-get, numbers-boxes-update, numbers-boxes-refresh, numbers-boxes-phone, numbers-boxes-phone-stop, numbers-boxes-confirm, numbers-accounts-delete | done |
| panel: The card of a call over every page, in every state (DECISIONS 341) | / | calls-list, calls-waits-list, calls-waits-code, calls-waits-close, calls-notice, numbers-overview, settings-list | done |
| panel: One list of messages and calls with six filters, a line and a search over names, numbers, messages and what was said; a hit opens at its place (DECISIONS 333, 340) | /calls | conversations-list, conversations-get | done |
| panel: Send again a message that failed, went out in part or may have been sent; the reason why there is no message field (DECISIONS 333, 340) | /calls/talk/:talk | numbers-send, numbers-overview | done |
| panel: Delete a conversation, with a choice between messages and everything, or one call with its recording and text (DECISIONS 333, 340) | /calls/talk/:talk | conversations-delete, calls-delete | done |
| panel: New message or call: contacts, a keypad, the line, what a call may cost, emergency numbers refused (DECISIONS 340) | /calls | contacts-list, calls-number-check, conversations-list, numbers-send | done |
| panel: Wait for a call with a code: a row on top of the list that opens large, listen, take the call, give the code to a task, wait again (DECISIONS 282, 333, 340) | /calls | calls-waits-open, calls-waits-list, calls-waits-code, calls-waits-close | done |
| panel: A contact's conversations and the line it is called and written from (DECISIONS 340) | /contacts | conversations-list, calls-overview, numbers-overview | done |

## Skills

| Item | Route | API | Status |
|---|---|---|---|
| design: Default | /skills | skills-list, skills-files, runs-list | partial |
| design: Problems | /skills | skills-check, skills-save | partial |
| design: ProblemList.onSelect: Problems | /skills | client | partial |
| panel: Review: approve although a gate fails (not in the design) | /skills | skills-approve-anyway | done |
| panel: Review: what the skill declares in plain words, and what needs a newer device image (not in the design, DECISIONS 150) | /skills | skills-review | done |
| panel: Git mirror settings | /skills | skills-remote, skills-remote-put, skills-remote-rotate-key, skills-remote-reset-host-key, skills-remote-delete | done |
| panel: Delete an integration after a confirmation that lists what goes with it (tasks, Wallet items, widgets, data) | /skills | skills-delete | done |
| panel: Views of a skill, what they draw, when and why the last try failed (not in the design, DECISIONS 149) | /skills | views-list | done |
| panel: A paused or held skill says why, with its app; Resume trusts the app's new signing key (not in the design) | /skills | skills-list, skills-resume | done |
| panel: The kind of a skill, and who edits it now; take over or finish (not in the design, DECISIONS 142) | /skills | skills-list, skills-editing-take, skills-editing-end | done |
| panel: Run trace: steps, checkpoints, flows as sketches, signals and leases (not in the design) | /skills | runs-list, traces-get | done |
| panel: Health: functions whose last run failed and the latest repair (not in the design) | /skills | runs-list, repairs-list | done |
| panel: Health: all skills by week, with runs, breaks, repairs and tokens (not in the design, DECISIONS 311) | /skills | repairs-report | done |
| panel: Sources of a widget module: schedule, last success, next run, state, why the last try failed, run now (not in the design, DECISIONS 223) | /skills | skills-sources, skills-source-run | done |
| panel: Settings of a skill, also from a page of it (not in the design, DECISIONS 154) | /skills | skills-settings, skills-settings-set | done |
| panel: The quiet Develop page: editor, runs below, phone, changes and skill beside it, one part at a time in a narrow window (DECISIONS 326) | /skills | client | done |
| panel: The phone beside the code follows the run at work; take over, give back, open the phone (DECISIONS 326) | /skills | device-get, slots-get, slots-action | done |
| panel: Browser sessions in developer mode: the shared one and separate ones, who made each, how long it is kept, size, sites, open pages; open on the phone, sign out of one site or all, remove, remove unused (not in the design, DECISIONS 450) | /browser-sessions | browser-sessions-list, browser-sessions-keep, browser-sessions-clear, browser-sessions-show, browser-sessions-remove, browser-sessions-remove-unused | done |
| panel: Who or what started a run, with its profile (DECISIONS 326) | /skills | runs-list | done |
| panel: The tree of skills and files as a piece of its own, with an address for every file (DECISIONS 326) | /skills/* | skills-list, skills-files | done |

## Storage

| Item | Route | API | Status |
|---|---|---|---|
| panel: Storages with their state, what they take and the first warning, and old files of moves (DECISIONS 487) | /storage | storages-list, buckets-list | partial |
| panel: Add a storage of a provider after a test, or one on this server, on the disk the owner takes when it has several (DECISIONS 601) | /storage/add/:kind | storages-list, storages-try, storages-try-get, storages-try-stop, storages-add | partial |
| panel: A storage: what its test said, new keys, the usual one, remove, a disk that is not connected, and the move to another disk with how far it is (DECISIONS 601) | /storage/at/:storage | storages-get, storages-change, storages-move, storages-remove | partial |
| panel: A bucket: who opens it, its backup, delete it once no app uses it | /storage/bucket/:bucket | buckets-get, buckets-change, buckets-remove | partial |
| panel: The files of a bucket: folders, upload that goes on after a cut, download, delete | /storage/bucket/:bucket/:tab | bucket-files-list, bucket-files-count, bucket-files-get, bucket-files-put, bucket-files-delete, bucket-upload-start, bucket-upload-get, bucket-upload-part, bucket-upload-finish, bucket-upload-stop | partial |
| panel: Move a bucket while its app goes on: plan, pause, stop, switch now, go back, old files | /storage/bucket/:bucket/:tab | bucket-move-look, bucket-move-start, bucket-move-get, bucket-move-pause, bucket-move-now, bucket-move-stop, bucket-move-back-look, bucket-move-back-list, bucket-move-back, bucket-move-clean | partial |

## Support Popcan

| Item | Route | API | Status |
|---|---|---|---|
| design: Default | /support | link-support | partial |
| design: OneTime | /support | link-support | partial |

## Tasks

| Item | Route | API | Status |
|---|---|---|---|
| panel: A task's own SMS and mail limits, set in the editor or when the task is made, and the request one of them waits for (not in the design, DECISIONS 148) | /tasks/:id | tasks-create, tasks-update, send-limits | done |
| panel: A task opened by its address, from the Inbox (not in the design) | /tasks/:id | tasks-list | done |
| panel: One list of agent chats and skill runs, newest first and in parts, with the queue above it (DECISIONS 327) | /tasks | tasks-recent, shell-status | done |
| panel: A run on a page of its own: steps, log, result, what started it, watch, stop and run again (DECISIONS 327) | /tasks/:id | runs-get, runs-cancel, tasks-run, tasks-list | done |
| panel: A run that waits for a sign-in, and that it went on as a new run (not in the design, DECISIONS 138) | /tasks/:id | runs-list, runs-cancel | done |
| panel: Tasks an agent scheduled name it in the list and the detail (not in the design) | /tasks/:id | tasks-list | done |
| panel: The editor of an agent's task says which changes make it yours (not in the design) | /tasks/:id | tasks-update | done |
| panel: How a task starts: a schedule, something that arrives with a filter, or by hand (not in the design, DECISIONS 151) | /tasks/:id | tasks-update | done |
| panel: A hook of a skill, read only, with the switch to turn it off (not in the design, DECISIONS 151) | /tasks/:id | tasks-list, tasks-enable | done |
| panel: The model role of a prompt and the file it is kept in (not in the design, DECISIONS 151) | /tasks/:id | tasks-update | done |
| panel: The kind of event that started a run, and why a hook did nothing or rests (not in the design, DECISIONS 151) | /tasks/:id | tasks-list, runs-list, agent-chats | done |
| panel: Failed run: repair button (not in the design) | /skills | runs-repair | done |
| panel: What a task does, when, its limits and more settings, each in a dialog of its own (DECISIONS 348) | /tasks/:id | tasks-update, tasks-recent | done |

## Usage

| Item | Route | API | Status |
|---|---|---|---|
| panel: Models, places and prices are rows that open on a narrow screen (DECISIONS 348) | /usage | usage-get | done |
| panel: Published prices with source and date, what a plan was worth, and advice with thanks to the sources (DECISIONS 463) | /usage | usage-models, usage-advice, usage-get | done |

## Stash

| Item | Route | API | Status |
|---|---|---|---|
| panel: Slots of skills, filled with a saved entry or emptied (not in the design, DECISIONS 150) | /stash | stash-slots, stash-slot-link, stash-list | done |
| panel: Who may use an entry, in one choice (not in the design, DECISIONS 302) | /stash | stash-update | done |
| panel: Recently deleted, with Restore (not in the design, DECISIONS 306) | /stash | stash-deleted, stash-restore | done |
| panel: Duplicates side by side, and delete everything (DECISIONS 342) | /stash | stash-alike, stash-join, stash-apart, stash-take-out, stash-clear | done |
| panel: The consent before Stash opens, and why it is not a safe place (DECISIONS 342) | /stash | agreements-get, agreements-decide | done |
| panel: Export of all logins to a file (DECISIONS 342) | /stash | stash-export | done |
| panel: Import of logins from a file (DECISIONS 342) | /stash | stash-import | done |
| panel: Removing a passkey (DECISIONS 342) | /stash | stash-passkey-remove | done |
| panel: Deleting one item for good (DECISIONS 342) | /stash | stash-purge | done |
| panel: Earlier values of an item, shown on request, brought back or deleted for good | /stash | stash-earlier, stash-earlier-reveal, stash-earlier-restore, stash-earlier-forget | done |
| panel: History of an item, all of it or its uses (DECISIONS 342) | /stash | stash-get | done |

## Wallet

| Item | Route | API | Status |
|---|---|---|---|
| design: Default | /wallet | wallet-summary, wallet-list, wallet-get, wallet-tx-list | partial |
| design: Button.onClick | /wallet | wallet-status, wallet-act, wallet-open, wallet-secret-reveal | partial |
| panel: Parcel card in the Mail reader | /mail | wallet-parcel | done |
| panel: An item says which actions failed on their last run (not in the design) | /wallet | wallet-get | done |
| panel: Items whose skill is paused or whose app is not installed are listed under Paused with their actions off (not in the design) | /wallet | wallet-list | done |
| panel: The page of a shop's card: the last purchases beside it, all of them with a search and receipts, what is ready, and every offer by type and category with search and sort (not in the design, DECISIONS 586 to 588) | /wallet | wallet-get, wallet-offers, wallet-act, views-table | done |
| panel: What is ready at each shop in one view, with a way to its card (not in the design) | /wallet | wallet-list, wallet-offers, wallet-act, wallet-open | done |
| panel: A shop in the chat as one card with its code behind a press, its best offers and counts, following the Wallet (not in the design, DECISIONS 590) | /agent/:id | wallet-list | done |
| panel: Card logos, and card and offer codes in every format drawn from the server's encoding | /wallet | wallet-get, wallet-list | done |
| panel: The Wallet, an open item and the Offers view reload when an agent or skill writes, and a removed item leads back to the list (not in the design, DECISIONS 590) | /wallet | wallet-changes, wallet-summary, wallet-list, wallet-get, wallet-tx-list | done |
| panel: A card's code encodes its codeValue while its number is printed, and its balance's money value shows under the balance (not in the design) | /wallet | wallet-get, wallet-list | done |
| panel: "Found by" names the agent connection that wrote the item (not in the design) | /wallet | wallet-get | done |
| panel: Cards, their rows and offers without a picture take their app's launcher icon and colour, read by the server from the item's package (not in the design) | /wallet | wallet-get, wallet-list | done |
| panel: The big table behind a Wallet item, when its rows do not say what they are (not in the design, DECISIONS 149, 587) | /wallet | views-table | done |
| panel: Credit for the weather under items that show it (not in the design, DECISIONS 154) | /wallet | views-list | done |
| panel: Edit, archive with an undo, and delete after a question, in the menu of an item (DECISIONS 348) | /wallet | wallet-get, wallet-update, wallet-status, wallet-delete | done |
