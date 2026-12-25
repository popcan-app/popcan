# Coverage

Every story and control of label's `Pages/*` stories, mapped to the panel route that renders it, the API operations (`operationId`, comma-separated; `client` for what needs no server call) behind it, and a status: `done` (works against the real backend), `partial` (works, with limits noted in docs/PLAN.md), `planned` (not built yet) `todo-external` (needs an external integration, PLAN §14) or `dropped` (the design still shows it, the product decided against it: DECISIONS 135, 335). `web/src/coverage.test.ts` fails when a story or control has no row, a status is unknown, or a `done`/`partial` row names a route or operation that does not exist. Run `bun scripts/coverage.ts` after vendoring label to add rows for new stories and controls. Rows whose item starts with `panel:` cover panel features the design has no story for; the script keeps them.

## Pages/Achievements

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /achievements | link-achievements, link-status, link-refresh, link-asset | partial |
| story: Skills | /achievements | link-achievements | partial |
| story: Secret | /achievements | link-achievements, link-asset | partial |
| control: CategoryTabs.onValueChange | /achievements | client | done |
| control: SegmentedControl.onValueChange: Category | /achievements | client | done |

## Pages/Agent

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /agent/:id | agent-chat-get, agent-status | done |
| story: Connections | /settings/:tab/:part | agent-connections, agent-connection-create, agent-connection-test, tokens-create, tokens-list | done |
| story: SigningIn | /settings/:tab/:part | agent-sign-in, agent-connections | done |
| story: Settings | /settings/:tab/:part | agent-status, settings-list, settings-put, settings-reset | done |
| control: Button.onClick | /settings/:tab/:part | agent-chat-cancel, tokens-create | done |
| control: Button.onClick: Disconnect | /settings/:tab/:part | agent-connection-delete | done |
| control: Button.onClick: Make default | /settings/:tab/:part | agent-connection-default | done |
| control: Button.onClick: Reset | /settings/:tab/:part | settings-reset | done |
| control: Button.onClick: Set up | /settings/:tab/:part | agent-connection-create | done |
| control: Button.onClick: Sign in | /settings/:tab/:part | agent-sign-in | done |
| control: Button.onClick: Test | /settings/:tab/:part | agent-connection-test | done |
| control: ChatComposer.onSend | /agent/:id | agent-chat-create, agent-chat-send | done |
| control: Chip.onClick | /agent/:id | agent-chat-update, agent-connections, device-get | done |
| control: DeviceCode.onCancel | /settings/:tab/:part | agent-sign-in-cancel | done |
| control: DeviceCode.onCopy | /settings/:tab/:part | client | done |
| control: IconButton.onClick: New chat | / | client | done |
| control: SegmentedControl.onValueChange: Agent view | /settings/:tab/:part | client | done |
| control: SegmentedControl.onValueChange: Ask me | /settings/:tab | settings-put | done |
| control: SourceListItem.onClick | /tasks | tasks-recent, agent-chat-get | done |
| control: Switch.onCheckedChange | /settings/:tab/:part | settings-put | done |
| control: Textarea.onChange | /settings/:tab/:part | settings-put | done |
| control: TokenList.onRevoke: MCP clients | /settings/:tab/:part | tokens-list, tokens-revoke | done |
| panel: Approvals, questions and skill change cards of a chat under its thread (not in the design) | /agent/:id | agent-chat-get, inbox-decide, inbox-answer | done |
| panel: Sign-ins agents ask for, answered under the chat (not in the design, DECISIONS 138) | /agent/:id | agent-chat-get, signin-get, signin-answer | done |
| panel: Questions with a form, confirmations and payments, answered under the chat (not in the design, DECISIONS 139) | /agent/:id | agent-chat-get, inbox-get, inbox-answer, inbox-decide | done |
| panel: Approvals: automatic, payments and their limits, block (not in the design, DECISIONS 139) | /settings/:tab | settings-list, settings-put | done |
| panel: SMS and mail limits per day, week and month with what is used, linked from the mail and SMS settings (not in the design, DECISIONS 148) | /settings/:tab | settings-list, settings-put, send-limits | done |
| panel: Live, read-only screen of the phone beside the chat; a click opens the phone (not in the design) | /agent/:id | agent-chat-get, device-get | done |
| panel: Cards of tools under their call, a widget draft with Save and a switch between web, iPhone and Android sizes (not in the design, DECISIONS 137, 140) | /agent/:id | agent-chat-get, agent-chat-card | done |
| panel: Cards of a run with its steps, last picture and Stop, of Wallet items and of a skill's changes (not in the design, DECISIONS 144) | /agent/:id | agent-chat-get, agent-chat-card, agent-chat-card-read | done |
| panel: Live widget and page cards in a chat, read again while open and pressed with the owner's session; tables, questions and captures link to Pages (not in the design, DECISIONS 212) | /agent/:id | agent-chat-get, widgets-render, widgets-tap, pages-get, pages-tap | done |
| panel: Chats API clients open with agent_chat: who opened it, read-only, Stop (not in the design, DECISIONS 145) | /agent/:id | agent-chats, agent-chat-get, agent-chat-cancel | done |
| panel: Mode and scopes of a new MCP client (not in the design, DECISIONS 145) | /settings/:tab/:part | tokens-create, tokens-list | done |
| panel: Tool output under each tool call of the history (not in the design) | /agent/:id | agent-chat-get | done |
| panel: Answers of the built-in agent while they are written (not in the design, DECISIONS 284) | /agent/:id | agent-chat-get | done |
| panel: Agent tools keep device work for the whole turn, display-pixel screenshots and crops, scroll by swipe, ordered UI tree (not in the design, DECISIONS 103) | /agent/:id | agent-chat-get | done |
| panel: External agents: set up, sign in, version, hosts and notes, model, remove (not in the design, DECISIONS 152) | /settings/:tab/:part | agent-externals, agent-external-add, agent-sign-in, agent-sign-in-finish, agent-sign-in-cancel, agent-connection-update, agent-connection-reinstall, agent-connection-delete | done |
| panel: The agent's switches, budget and what keeps it from running, with links to each part (DECISIONS 327) | /settings/:tab | agent-status, settings-list, settings-put | done |
| panel: The map of Settings with a search over every setting, and pages inside pages (DECISIONS 339) | /settings/:tab/:part | settings-list | done |
| panel: The server's log, only for the owner's session (DECISIONS 337) | /settings/:tab/:part | system-log, system-log-file | done |
| panel: Services of the owner: the list, a new one from Popcan's own tools or by an agent, and the first review (DECISIONS 339, 344) | /settings/:tab/:part/:item | mcp-services, mcp-service-drafts, mcp-service-ready, mcp-service-create, agent-chat-create, skills-applies, skills-apply-take, skills-apply-discard, skills-review, skills-approve, skills-delete | done |
| panel: One service: its keys, tools, limits, daily check, a waiting version, switch and delete (DECISIONS 344) | /settings/:tab/:part/:item | mcp-service-update, mcp-service-delete, mcp-service-key-create, mcp-service-key-delete, skills-reject | done |
| panel: System: what runs and since when, checks of the server, a restart of Popcan that is followed until it is back, and what stopped halfway (DECISIONS 345) | /settings/:tab | system-about, system-doctor, system-restart, system-restart-state, upkeep-status, storage-usage, backups-status | done |
| panel: Agents are stopped with one switch, said above every page (DECISIONS 345) | /settings/:tab | settings-put | done |
| panel: Models by role: connection, model, where the data goes, consent for skills (not in the design) | /settings/:tab/:part | model-roles, model-role-set, model-role-clear, settings-put | done |
| panel: MCP servers of the owner for chats: add with a token in Stash, switch, who may use it, check now, remove, and per tool use, ask before each call, changes things and allow a new or changed tool (not in the design, DECISIONS 195) | /settings/:tab/:part | mcp-servers, mcp-server-add, mcp-server-update, mcp-server-delete, mcp-server-check, mcp-server-tool | done |
| panel: OAuth sign-in to an MCP server: sign in at the provider and come back, sign in again when it was refused or a tool wants more rights, a client ID of the owner (not in the design, DECISIONS 233) | /settings/:tab/:part | mcp-server-sign-in, mcp-server-sign-in-finish, mcp-server-client | done |

## Pages/Agent data

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /agent-data | agentdata-owners, agentdata-tables, agentdata-rows | done |
| story: AgentMemory | /agent-data | agentdata-owners, agentdata-rows | done |
| story: Sql | /agent-data | agentdata-query, agentdata-exec | done |
| story: AddDatabase | /agent-data | agentdata-upload | done |
| story: DropOverlay | /agent-data | agentdata-upload | done |
| story: NotSqlite | /agent-data | agentdata-upload | done |
| control: Button.onClick | /agent-data | agentdata-export, agentdata-snapshot, agentdata-reset | done |
| control: SwitchRow.onCheckedChange: Other agents read | - | - | dropped |
| control: SwitchRow.onCheckedChange: Owner changes the schema | /agent-data | agentdata-policy, agentdata-policy-set | done |
| control: SwitchRow.onCheckedChange: Owner writes | /agent-data | agentdata-policy, agentdata-policy-set | done |

## Pages/Apps

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /apps | apps-overview | done |
| story: OnlyList | /apps | apps-overview | done |
| story: Loading | /apps | apps-overview | done |
| story: NoApps | /apps | apps-overview | done |
| story: PhoneDoesNotAnswer | /apps | apps-overview, device-start | done |
| story: NowAgent | /apps/:app | apps-overview, device-get, slots-action, devices-apps-launch, runs-get, agent-chat-get | done |
| story: NowNeedsYou | /apps/:app | apps-overview, inbox-get, inbox-decide, inbox-answer, signin-answer | done |
| story: NowYou | /apps/:app | apps-overview, device-get, slots-action, devices-apps-launch, slots-presence | done |
| story: NowNext | /apps/:app | apps-overview | done |
| story: NowReady | /apps/:app | apps-overview, device-get, slots-action, devices-apps-launch, skills-list | done |
| story: NowTeach | /apps/:app | skills-list, agent-chat-create | done |
| story: NowInstalling | /apps/:app | apps-overview, apps-jobs-cancel | done |
| story: NowTurnedOff | /apps/:app | devices-apps-enabled-set | done |
| story: NowConnecting | /apps/:app | device-get | done |
| story: NowLostPicture | /apps/:app | device-get | done |
| story: PermissionsTab | /apps/:app/:tab | apps-rules, devices-apps-permissions, devices-apps-access, devices-apps-contacts, devices-apps-policy, net-app-exit-get, traffic-capture | done |
| story: PermissionsLocked | /apps/:app/:tab | apps-rules | done |
| story: HistoryTab | /apps/:app/:tab | apps-history | done |
| story: HistoryLoading | /apps/:app/:tab | apps-history | done |
| story: HistoryEmpty | /apps/:app/:tab | apps-history | done |
| story: AppTab | /apps/:app/:tab | apps-get, apps-updates-list, devices-apps-size, devices-profiles-list | done |
| story: AppTabUpdateFailed | /apps/:app/:tab | apps-updates-list, apps-update | done |
| story: AppTabFromFile | /apps/:app/:tab | apps-get, apps-files-install | done |
| story: AppTabFileReplaces | /apps/:app/:tab | apps-files-install, apps-files-delete | done |
| story: AppTabFileOlder | /apps/:app/:tab | apps-files-install, apps-files-delete | done |
| story: AppTabFileOtherSigner | /apps/:app/:tab | apps-files-install, apps-files-delete | done |
| story: AppTabFileOtherApp | /apps/:app/:tab | apps-files-install, apps-files-delete | done |
| story: UpdatesPage | /apps/updates | apps-updates-list, apps-updates-check, apps-update-sources, apps-update-sources-add, apps-update-sources-delete | done |
| story: UpdatesRunning | /apps/updates | apps-updates-list, apps-update, apps-jobs-cancel | done |
| story: UpdatesNone | /apps/updates | apps-updates-list | done |
| story: InstallSearch | /apps | apps-store-sources, apps-store-search | done |
| story: InstallFDroid | /apps | apps-store-sources, apps-store-search | done |
| story: InstallSearching | /apps | apps-store-search | done |
| story: InstallNothingFound | /apps | apps-store-search | done |
| story: InstallFile | /apps/file | apps-files-install, apps-files-delete | done |
| story: InstallFileUploading | /apps/file | apps-files-install, apps-files-delete | done |
| story: InstallFileNew | /apps/file | apps-files-install, apps-files-delete, apps-rules-set | done |
| story: InstallFileUnreadable | /apps/file | apps-files-install, apps-files-delete | done |
| story: StoreGooglePlay | /apps/store/:source/:id | apps-store-app, apps-store-sources, apps-store-reviews, apps-store-install | done |
| story: StoreFDroid | /apps/store/:source/:id | apps-store-app, apps-store-sources | done |
| story: StoreInstalled | /apps/store/:source/:id | apps-store-app, apps-store-sources | done |
| story: StoreUpdate | /apps/store/:source/:id | apps-store-app, apps-store-sources, apps-store-install | done |
| story: StoreInstalling | /apps/store/:source/:id | apps-jobs, apps-jobs-cancel | done |
| story: StoreFailed | /apps/store/:source/:id | apps-jobs, apps-store-install | done |
| story: StoreUpdateFailed | /apps/store/:source/:id | apps-jobs, apps-store-install | done |
| story: StoreUpdateWaits | /apps/store/:source/:id | apps-jobs, apps-jobs-cancel | done |
| story: StoreLoading | /apps/store/:source/:id | apps-store-app | done |
| story: PhonePage | /phone | device-get, devices-prefs-get, devices-displays-list, slots-get, net-rules-get, net-exits, backups-status, settings-list | done |
| story: PhoneOff | /phone | device-get, device-start, device-fault | done |
| story: AndroidHomeScreen | /phone/:part | device-get, devices-displays-list, slots-get | done |
| story: PhoneTextView | /phone/:part | settings-put, devices-notifications-list, devices-notifications-action | partial |
| story: PhoneTextViewDialog | /phone/:part | settings-put, devices-notifications-list | partial |
| story: PhoneVideoAndText | /phone/:part | settings-put | partial |
| story: PhoneNumbers |  |  | planned |
| control: AddAppTile.onClick | - | - | dropped |
| control: AgentAccessRow.onReset | /apps/:app/:tab | apps-rules-set | done |
| control: AgentAccessRow.onValueChange | /apps/:app/:tab | apps-rules-set | done |
| control: ApkCompare.onCancel | /apps/:app/:tab | apps-files-delete | done |
| control: ApkCompare.onConfirm | /apps/:app/:tab | apps-files-install | done |
| control: ApkDrop.onCancel | /apps/:app/:tab | client | done |
| control: ApkDrop.onFile | /apps/:app/:tab | client | done |
| control: AppAccessRow.onReset | /apps/:app/:tab | devices-apps-permissions-set | done |
| control: AppAccessRow.onValueChange | /apps/:app/:tab | devices-apps-permissions-set, devices-apps-contacts-set, devices-apps-policy-set, traffic-policy-put | done |
| control: AppAccessRow.onValueChange: Agents | /apps/store/:source/:id | apps-rules, apps-rules-set | done |
| control: AppAccessRow.onValueChange: Place | /apps/store/:source/:id | apps-store-install, settings-list | done |
| control: AppCard.onClick | /apps | client | done |
| control: AppListItem.onClick | - | - | dropped |
| control: AppListLink.onClick | /apps | client | done |
| control: AppListLink.onClick: See all at once | - | - | dropped |
| control: AppListLink.onClick: The phone | /apps | client | done |
| control: AppSkillCard.onRun | /apps/:app | runs-start | done |
| control: AppSkillCard.onTeach | /apps/:app | agent-chat-create | done |
| control: AppTabs.onValueChange | /apps/:app/:tab | client | done |
| control: AppTaskCard.onStart |  |  | planned |
| control: AppTaskCard.onStop | /apps/:app | runs-cancel, agent-chat-cancel, slots-action | done |
| control: AppTile.onClick | - | - | dropped |
| control: AppUpdateCard.onCancel | /apps/:app/:tab | apps-jobs-cancel | done |
| control: AppUpdateCard.onUpdate | /apps/:app/:tab | apps-update | done |
| control: AppUpdateLink.onClick | /apps | client | done |
| control: AppUpdatePolicy.onValueChange | /apps/updates | settings-put | done |
| control: AppUpdateRow.onCancel | /apps/updates | apps-jobs-cancel | done |
| control: AppUpdateRow.onUpdate | /apps/updates | apps-update | done |
| control: ApprovalCard.onAllow: Confirm this payment? | /apps/:app | inbox-decide | done |
| control: ApprovalCard.onDeny: Confirm this payment? | /apps/:app | inbox-decide | done |
| control: Button.onClick | /apps | client | done |
| control: Button.onClick: Restart the app | /apps/:app/:tab | devices-apps-stop, devices-apps-launch | done |
| control: Button.onClick: Try again | /apps | apps-overview | done |
| control: Button.onClick: Turn off | /apps/:app/:tab | devices-apps-enabled-set | done |
| control: Button.onClick: Update all | /apps/updates | apps-update-all | done |
| control: CameraInputCard.onChooseFile | /phone/:part | client | done |
| control: CameraInputCard.onModeChange | /phone/:part | devices-prefs-update | done |
| control: CameraInputCard.onStart | /phone/:part | devices-camera-set | done |
| control: CameraInputCard.onStop | /phone/:part | devices-camera-set | done |
| control: ChipGroup.onValueChange: Show | /apps/installed | apps-overview | done |
| control: DeviceA.onAct |  |  | planned |
| control: DeviceA.onFixLabel |  |  | planned |
| control: DeviceA.onFocus |  |  | planned |
| control: DeviceA.onNeedMore |  |  | planned |
| control: ExitPicker.onValueChange: Internet | /apps/:app/:tab | net-app-exit-get, net-app-exit-put, net-exits | done |
| control: InlineConfirm.onConfirm: Remove | /apps/:app/:tab | devices-packages-uninstall | done |
| control: Input.onChange: Find an app | /apps | apps-overview | done |
| control: LauncherGrid.onOpen: Apps on the phone | /phone/:part | devices-apps-launch | done |
| control: LauncherGrid.onStop: Apps on the phone | /phone/:part | devices-apps-stop | done |
| control: LinkRow.onClick | /apps/:app/:tab | client | done |
| control: LinkRow.onClick: Android 16 | /phone/:part | devices-image-update | done |
| control: LinkRow.onClick: Android home screen | /phone | client | done |
| control: LinkRow.onClick: Pays only with your yes. Knows your city, not your address | /apps/:app | apps-rules | done |
| control: LinkRow.onClick: Place | /phone/:part | devices-state, devices-settings | done |
| control: LinkRow.onClick: Profiles | /phone/:part | devices-profiles-list, devices-profiles-create, devices-profiles-restart, devices-profiles-remove, devices-profiles-install | done |
| control: LinkRow.onClick: Restart the phone | /phone | device-restart | done |
| control: LinkRow.onClick: Rules for every app | /apps/:app/:tab | client | done |
| control: LinkRow.onClick: Save a copy | /phone/:part | backups-status, backups-list, backups-create, backups-restore, backups-delete, backups-pin | done |
| control: LinkRow.onClick: Second copy | /apps/:app/:tab | devices-profiles-create, devices-profiles-install | done |
| control: LinkRow.onClick: Sign-in | /apps/:app/:tab | stash-list | done |
| control: LinkRow.onClick: Space | /apps/:app/:tab | devices-apps-size, devices-apps-clear-cache, devices-apps-clear-data | done |
| control: LinkRow.onClick: Traffic | /apps/:app/:tab | traffic-flows, traffic-pins | done |
| control: LiveScreen.onAction | /apps/:app | slots-action, devices-apps-launch, devices-apps-enabled-set | done |
| control: NumberOverlay.onPick |  |  | planned |
| control: PhoneLayout.onBack | /apps | client | done |
| control: SegmentedControl.onValueChange: View | /phone/:part | settings-put | done |
| control: StageControls.onBack | /apps/:app | client | done |
| control: StageControls.onHome | /phone/:part | client | done |
| control: StageControls.onKeyboardModeChange | /apps/:app | devices-prefs-update | done |
| control: StageControls.onPower | /phone/:part | client | done |
| control: StageControls.onRecents | /phone/:part | client | done |
| control: StageControls.onRotate | /apps/:app | devices-state, devices-settings | done |
| control: StageControls.onScreenshot | /apps/:app | devices-screenshot | done |
| control: StageControls.onSoundChange | /phone/:part | client | done |
| control: StageOverlay.onRetry | /apps/:app | device-start | done |
| control: StoreHeader.onCancel | /apps/store/:source/:id | apps-jobs-cancel | done |
| control: StoreHeader.onInstall | /apps/store/:source/:id | apps-store-install | done |
| control: StoreHeader.onOpen | /apps/store/:source/:id | client | done |
| control: StoreHeader.onUpdate | /apps/store/:source/:id | apps-store-install | done |
| control: StoreResult.onClick | /apps | client | done |
| control: StoreSearch.onQueryChange | /apps | apps-store-search | done |
| control: StoreSearch.onSourceChange | /apps | apps-store-sources | done |
| control: StoreSearch.onSubmit | /apps | apps-store-search | done |
| control: StoreVersionList.onInstall | /apps/store/:source/:id | apps-store-install | done |
| control: TellAgent.onSend | /apps/:app | agent-chat-create, agent-chat-send, agent-status | done |
| control: TellAgent.onValueChange | /apps/:app | client | done |
| control: VoiceControl.onEnd |  |  | planned |
| control: VoiceControl.onStart |  |  | planned |
| control: VoiceControl.onStop |  |  | planned |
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
| panel: Setup of the phone: a row for each part with what holds now and a warning (DECISIONS 323) | /phone | net-rules-get, net-exits, backups-status, settings-list | done |
| panel: Android: software update with a saved copy, the live picture's frames a second, details; Camera and place (not in the design) | /phone/:part | devices-image-update, settings-put, devices-camera-set, devices-settings | done |
| panel: What new apps may do: permissions without asking, the exceptions and special access, owner only (was Settings, not in the design) | /phone/:part | settings-list, settings-put, devices-prefs-update | done |
| panel: Line on Home while the phone is off or keeps stopping (not in the design) | / | device-get, device-start, device-restart | done |
| panel: Copies of the phone: the last one, why the weekly one was not made, room, bring back, keep for good, delete (DECISIONS 346) | /phone/:part | backups-status, backups-list, backups-create, backups-restore, backups-pin, backups-delete | done |
| panel: Android home screen: take over and give back, screens, new and closed screen, sound, keyboard, uninstall (not in the design) | /phone/:part | slots-get, slots-action, slots-presence, devices-displays-list, devices-displays-create, devices-displays-remove, devices-packages-uninstall | done |
| panel: Notifications on the phone: open, dismiss, whether they go to Inbox (not in the design) | /phone/:part | devices-notifications-list, devices-notifications-open, devices-notifications-dismiss, devices-prefs-update | done |
| panel: Google and Popcan Store: switches, what the phone says, accepted version and date, the agreement to read again (not in the design) | /phone/:part | agreements-get, agreements-decide | done |
| panel: Google accounts on the phone: list, live sign-in that only the owner sees, remove with a warning (not in the design) | /phone/:part | google-accounts-list, google-accounts-sign-in, google-accounts-sign-in-end, google-accounts-remove | done |
| panel: A changed agreement before the panel, one service at a time, with turning off the phone and signing out (not in the design, DECISIONS 347) | / | agreements-get, agreements-decide, device-get, device-start, device-stop, sign-out | done |
| panel: The first setup in nine steps from its link: the server check, the account, accessibility, services, the phone, agents, rights, Stash and what is left (DECISIONS 335, 347) | / | setup-check, setup, setup-progress, setup-step, settings-list, settings-put, agreements-get, agreements-decide, device-get, device-start, agent-connections, agent-connection-create, link-status, backups-status, mail-accounts-list, numbers-overview | done |
| panel: Continue setup and a phone that cannot start, in what needs the owner (DECISIONS 347) | / | setup-progress | done |
| panel: Sign-in with a passkey, the password or a recovery code, a new password, dead links and the wait after too many tries (DECISIONS 347) | / | session-state, sign-in, passkey-sign-in-begin, passkey-sign-in-finish, recover-code, recover, recovery-codes, setup-check | done |
| panel: The end of a sign-in, with more time or a new sign-in that keeps open text, and the page of a restart (DECISIONS 347) | / | session-extend, session-state, sign-out, system-restart, system-restart-state | done |
| panel: Space: what is free on the server, what takes its disk with a way to each part, how full the phone is, which apps take the most, and packages without an icon (DECISIONS 346) | /phone/:part | storage-usage, storage-breakdown, backups-status, devices-storage, devices-apps-size, devices-packages-list | done |
| panel: Sources of updates: add, remove, why one does not answer; apps that came from files (not in the design) | /apps/updates | apps-update-sources, apps-update-sources-add, apps-update-sources-delete, apps-updates-list | done |
| panel: Installing: added repositories, pasted links, recently looked at, why a store cannot answer (not in the design) | /apps | apps-store-sources, apps-store-search | done |
| panel: Gesture buttons beside the phone's screen and the Full resolution switch (not in the design, DECISIONS 185) | /phone/:part | client, settings-put | done |
| panel: One search over the store and the phone's apps, the views All, Installed and Updates, and which store (not in the design, DECISIONS 324) | /apps | apps-overview, apps-updates-list, apps-store-sources, apps-store-search | done |
| panel: Rows of the phone's apps with Update, Cancel and a menu: open on the phone, pages of the app, remove (not in the design, DECISIONS 324) | /apps/installed | apps-update, apps-jobs-cancel, slots-presence, devices-apps-launch, devices-packages-uninstall | done |
| panel: Install, progress, Open and why not in the list of a store (not in the design, DECISIONS 324) | /apps | apps-store-app, apps-store-install, apps-jobs, apps-jobs-cancel, apps-update | done |
| panel: Add: an app file, a link, a place for apps (not in the design, DECISIONS 324) | /apps | apps-files-install, apps-store-search, apps-update-sources-add | done |
| panel: Skills of the app that have nothing to run yet, and writing one (not in the design, DECISIONS 324) | /apps/:app | skills-list | done |

## Pages/Backups

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /backups | backups-status, backups-list | done |
| story: Restoring | /backups | backups-restore, backups-restore-cancel, backups-status | done |
| story: NoBackups | /backups | backups-status, backups-list | done |
| story: Loading | /backups | backups-status, backups-list | done |
| control: BackupDeviceRow.onSelect | /backups | backups-list | dropped |
| control: BackupTable.onDelete | /backups | backups-delete | done |
| control: BackupTable.onDownload | /backups | backups-download | done |
| control: BackupTable.onPin | /backups | backups-pin | done |
| control: BackupTable.onRestore | /backups | backups-restore, backups-status | done |
| control: Button.onClick | /backups | backups-create | done |
| control: Switch.onCheckedChange: Automatic backups | /backups | settings-put | done |
| control: Switch.onCheckedChange: Back up before updates | /backups | settings-put, devices-image-update, apps-update | done |
| control: Switch.onCheckedChange: Encrypt copies | - | - | dropped |
| panel: Where the backups stand in one sentence with its next step (DECISIONS 346) | /backups | backups-status, backups-list, backups-create, settings-put | done |
| panel: A restore: what goes back, what stays and what is missing, its steps, the restart and what it did (DECISIONS 346) | /backups | backups-restore, backups-restore-cancel, backups-status, system-restart, system-restart-state | done |
| panel: The backup key: show, copy, download, say it is saved, check, remove from the server, new key (DECISIONS 272, 346) | /backups | backups-key-show, backups-key-check, backups-key-hide, backups-key-create, backups-status, settings-put | done |
| panel: When and how many, what a backup holds, moving to another server (DECISIONS 346) | /backups | settings-list, settings-put, backups-list | done |
| panel: What skills asked to back up, with sizes or why it is missing, and restored app files that wait (not in the design, DECISIONS 150) | /backups | backups-list, backups-status | done |

## Pages/Calendar

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /calendar | calendar-range, calendar-sources | done |
| story: Month | /calendar | calendar-range, calendar-sources | done |
| story: Year | /calendar | calendar-range, calendar-sources | done |
| story: NoEvents | /calendar | calendar-range, calendar-sources | done |
| control: Button.onClick: Today | /calendar | calendar-range | done |
| control: CalendarList.onSelect | /calendar | calendar-range, calendar-sources | done |
| control: CalendarSourceToggles.onToggle | /calendar | calendar-sources | done |
| control: EventDetailDialog.onClose | /calendar | client | done |
| control: EventDetailDialog.onOpenOnDevice | /calendar | calendar-open, calendar-sync | done |
| control: IconButton.onClick: Next | /calendar | calendar-range, calendar-sources | done |
| control: IconButton.onClick: Previous | /calendar | calendar-range, calendar-sources | done |
| control: MonthGrid.onDaySelect | /calendar | calendar-range, calendar-sources | done |
| control: MonthGrid.onEventSelect | /calendar | calendar-range, calendar-sources | done |
| control: NowAndNext.onSelect | /calendar | calendar-range, calendar-sources | done |
| control: NowAndNext.onToggle | /calendar | client | done |
| control: PastDeck.onSelect | /calendar | calendar-range, calendar-sources | done |
| control: SegmentedControl.onValueChange: Calendar view | /calendar | calendar-range, calendar-sources | done |
| control: WeekGrid.onDaySelect: Week | /calendar | calendar-create | done |
| control: WeekGrid.onEventSelect: Week | /calendar | calendar-range, calendar-sources | done |
| control: YearGrid.onMonthSelect | /calendar | calendar-range, calendar-sources | done |
| panel: Editing an event of Popcan, a series as a whole (not in the design, DECISIONS 359) | /calendar | calendar-get, calendar-update | done |
| panel: The phone's calendars, which are left out, and why bookings offer no times (not in the design, DECISIONS 305) | /calendar | calendar-phone, calendar-phone-set | done |

## Pages/Contacts and calls

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /contacts | contacts-list, contacts-get | done |
| story: Duplicate | /contacts | contacts-duplicates, contacts-merge | done |
| story: AgentAnswers | /contacts |  | todo-external |
| story: Calls | /calls | conversations-list, conversations-get, calls-overview | done |
| story: Access | /contacts | contacts-sync-get, contacts-sync-set, contacts-sync, contacts-apps, contacts-visibility-set, contacts-import, contacts-export, contacts-audit, settings-put | done |
| control: AccessMatrix.onLevelChange: Agents and clients | /contacts | settings-put | partial |
| control: AccessMatrix.onLevelChange: Apps on devices | /contacts | contacts-apps, contacts-visibility-set, contacts-labels | done |
| control: Button.onClick: Merge | /contacts | contacts-merge | done |
| control: Button.onClick: Open audit log | /contacts | contacts-audit | done |
| control: CallList.onSelect: Calls | /calls/talk/:talk | conversations-get, contacts-list, contacts-create | done |
| control: ContactCard.onAddToDevice | /contacts | contacts-push | done |
| control: ContactCard.onCall | /contacts | calls-overview, numbers-overview, settings-list | done |
| control: ContactCard.onCopyValue | /contacts | client | done |
| control: ContactCard.onEdit | /contacts | contacts-update | done |
| control: ContactCard.onEmail | /contacts | client | done |
| control: ContactCard.onMessage | /contacts | conversations-list, numbers-send | done |
| control: ContactList.onSelect: Contacts | /contacts | contacts-get | done |
| control: IconButton.onClick: New contact | /contacts | contacts-create | done |
| control: Input.onChange: Search contacts | /contacts | contacts-list | done |
| control: SegmentedControl.onValueChange: Contacts view | /contacts | client | done |
| control: SegmentedControl.onValueChange: Device | /contacts | contacts-apps | done |
| control: SegmentedControl.onValueChange: Filter calls | /calls | conversations-list | done |
| control: SettingsSelect.onValueChange: Agents may place calls | - | - | dropped |
| control: SettingsSelect.onValueChange: Conflict rule | /contacts | settings-put | done |
| control: Switch.onCheckedChange | /contacts | contacts-sync-set | done |
| control: Switch.onCheckedChange: Block likely spam | /calls/:tab | settings-put | done |
| control: Switch.onCheckedChange: Let agents answer unknown numbers | - | - | dropped |

## Pages/Apps data

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /apps-data | appsdata-list, appsdata-tables, appsdata-rows | done |
| story: Schema | /apps-data | appsdata-tables | done |
| story: Sql | /apps-data | appsdata-query | done |
| story: Loading | /apps-data | appsdata-tables, appsdata-rows | done |
| story: JsonCell | /apps-data | appsdata-rows | done |
| control: Button.onClick | /apps-data | appsdata-download | done |
| panel: Switch between Android profiles when inspecting live app databases (not in the design) | /apps-data | appsdata-list, appsdata-tables, appsdata-rows | done |

## Pages/Files

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /files | device-get, files-list, files-usage, files-download | done |
| story: GridOfPhotos | /files | files-list, files-thumbnail | done |
| story: DeviceDownloads | /files | files-list, files-download, files-install, apps-files-install, apps-jobs | done |
| story: AsleepDevice | /files | device-get, files-list | done |
| story: EmptyFolder | /files | files-list | done |
| story: Loading | /files | files-list | done |
| story: MoveDialog | /files | files-transfer, files-list | done |
| story: CopyWithConflicts | /files | files-transfer, files-list | done |
| story: UploadFiles | /files | files-upload | done |
| story: NewFolder | /files | files-mkdir | done |
| story: RenameItem | /files | files-rename | done |
| story: DeleteItems | /files | files-delete | done |
| control: Breadcrumbs.onNavigate | /files | files-list | done |
| control: BulkBar.onClear | /files | client | done |
| control: BulkBar.onCopy | /files | files-transfer | done |
| control: BulkBar.onDelete | /files | files-delete | done |
| control: BulkBar.onDownload | /files | files-download, files-archive | done |
| control: BulkBar.onMove | /files | files-transfer | done |
| control: CopyMoveDialog.onConfirm | /files | files-transfer | done |
| control: CopyMoveDialog.onConflictPolicyChange | /files | files-transfer | done |
| control: CopyMoveDialog.onDestinationChange | /files | files-list | done |
| control: CopyMoveDialog.onOpenChange | /files | client | done |
| control: DeleteFilesDialog.onConfirm | /files | files-delete | done |
| control: DeleteFilesDialog.onOpenChange | /files | client | done |
| control: FileActionsMenu.onAction | /files | files-rename, files-transfer, files-delete | done |
| control: FileBrowser.onAction: Files | /files | files-download, files-rename, files-transfer, files-delete | done |
| control: FileBrowser.onCheckedIdsChange: Files | /files | client | done |
| control: FileBrowser.onOpen: Files | /files | files-list | done |
| control: FileBrowser.onSelect: Files | /files | files-download | done |
| control: FilePreview.onCopyTo | /files | files-transfer | done |
| control: FilePreview.onDownload | /files | files-download | done |
| control: FilePreview.onOpen | /files | files-list | done |
| control: FilesInspector.onAction | /files | files-rename, files-transfer, files-delete | done |
| control: FilesInspector.onOpenFolder | /files | files-list | done |
| control: FilesInspector.onSaveText | /files | files-upload | done |
| control: FilesInspector.onTransfer | /files | files-transfer | done |
| control: FilesTransfer.onClose | /files | client | done |
| control: FilesTransfer.onDone | /files | files-transfer | done |
| control: Input.onChange: Find in folder | /files | client | done |
| control: NewFolderDialog.onCreate | /files | files-mkdir | done |
| control: NewFolderDialog.onOpenChange | /files | client | done |
| control: RenameDialog.onOpenChange | /files | client | done |
| control: RenameDialog.onRename | /files | files-rename | done |
| control: SegmentedControl.onValueChange: View | /files | client | done |
| control: StorageTree.onSelect: Storage | /files | device-get, files-list | done |
| control: UploadDialog.onCancel | /files | client | done |
| control: UploadDialog.onDone | /files | client | done |
| control: UploadDialog.onRemove | /files | client | done |
| control: UploadDialog.onUpload | /files | files-upload | done |
| panel: Folders and a file open one at a time on a narrow screen (DECISIONS 348) | /files | files-list, files-rename, files-transfer, files-delete | done |

## Pages/Overview

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | / | home-widgets, home-server, shell-status, inbox-list, calendar-range | done |
| story: Arranging | / | home-widgets, home-layout-put, home-layout-reset | done |
| story: NoWidgets | / | home-widgets | done |
| control: AddWidgetTile.onClick | / | client | done |
| control: Button.onClick | / | home-layout-put | done |
| control: Button.onClick: Calendar | / | client | done |
| control: Camera.onAction | / | runs-start | done |
| control: EventCard.onSelect | - | - | dropped |
| control: HomeWidget.onLook | / | home-layout-put | done |
| control: HomeWidget.onRemove | / | home-layout-put | done |
| control: IconButton.onClick | / | home-layout-put | done |
| control: NeedsYouItem.onClick | / | client | done |
| control: ServerCard.onCleanUp | / | client | done |
| control: TextButton.onClick: Open Inbox | / | client | done |
| control: WidgetGallery.onOpen | / | runs-get | done |
| control: WidgetLookMenu.onAsk | / | client | done |
| control: WidgetLookMenu.onOpenSkill | / | client | done |
| control: WidgetLookMenu.onRemove | / | home-layout-put | done |
| control: WidgetLookMenu.onSizeChange | / | home-layout-put | done |
| control: WidgetLookMenu.onToneChange | - | - | dropped |
| control: WidgetShortcuts.onRun | / | runs-start | done |
| control: WidgetSummary.onClick | - | - | dropped |
| panel: The task composer: which agent works, the way to the agent settings, voice, a task filled in by a link, and the start of a chat (not in the design, DECISIONS 325) | / | agent-status, agent-connections, agent-chat-create, voice-status | done |
| panel: Files attached to a message stand as chips above Send and then inside the message they came with, pictures as pictures (not in the design, DECISIONS 329, 330) | /agent/:id | agent-file-upload, agent-file-delete, agent-chat-create, agent-chat-send, agent-chat-get | done |
| panel: What needs the owner, answered in its row: requests of the Inbox, the phone that is off, low space and the backup key (DECISIONS 325, 343) | / | inbox-list, inbox-get, inbox-decide, inbox-answer, inbox-reply, signin-get, signin-answer, device-get, device-start, device-restart, home-server, backups-status, backups-key-show, settings-put | done |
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

## Pages/Hosting

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /hosting | link-hosting, link-status, link-asset | done |
| story: IntegrationOff | /hosting | link-hosting | done |
| control: IntegrationOffNotice.onOpenSettings: Offers need the popcan.app link | /hosting | client | done |
| control: SegmentedControl.onValueChange: Sort providers | /hosting | link-hosting | done |

## Pages/Inbox

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /inbox | inbox-list | done |
| story: Reply | /inbox/:id | inbox-list, inbox-read, inbox-reply | done |
| story: AgentQuestion | /inbox/:id | inbox-answer | done |
| story: AllCaughtUp | /inbox | inbox-list | done |
| control: ApprovalCard.onAllow | /inbox/:id | inbox-decide | done |
| control: ApprovalCard.onDeny | /inbox/:id | inbox-decide | done |
| control: Button.onClick | /inbox/:id | inbox-action | done |
| control: Detail.onAnswer | /inbox/:id | inbox-answer, inbox-decide, inbox-reply | done |
| control: Detail.onDone | /inbox/:id | inbox-done | done |
| control: DetailHeader.onDone | /inbox/:id | inbox-done | done |
| control: IconButton.onClick: Mark all as read | /inbox | inbox-read-all | done |
| control: IconButton.onClick: Notification settings | /settings/:tab | settings-list, settings-put, inbox-mutes-list, inbox-unmute, inbox-grants-list, inbox-grant-revoke | done |
| control: KeyRound.onSubmit | /inbox/:id | inbox-answer | done |
| control: NotificationDetailHeader.onDone | /inbox/:id | inbox-done | done |
| control: NotificationDetailHeader.onMute | /inbox/:id | inbox-mute | done |
| control: NotificationRow.onSelect | /inbox/:id | inbox-read | done |
| control: ReplyComposer.onSend: Reply | /inbox/:id | inbox-reply | done |
| control: SegmentedControl.onValueChange: Filter | /inbox | inbox-list | done |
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

## Pages/Mail

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /mail | mail-accounts-list, mail-messages-list, mail-messages-get | done |
| story: Aliases | /mail | aliases-get, aliases-connect, aliases-domains, aliases-domain, aliases-disconnect | done |
| story: Accounts | /mail | mail-accounts-list, mail-accounts-create, mail-accounts-update, mail-accounts-delete, mail-accounts-sync, mail-accounts-agents | done |
| story: EmptyMailbox | /mail | mail-messages-list | done |
| control: AccountCard.onReconnect | /mail | mail-accounts-update | done |
| control: AccountCard.onRemove | /mail | mail-accounts-delete | done |
| control: AliasCard.onCopy | - | - | dropped |
| control: AliasCard.onEnabledChange | - | - | dropped |
| control: AliasCard.onRemove | - | - | dropped |
| control: Button.onClick | /mail | mail-accounts-create | done |
| control: Button.onClick: Make a new one | - | - | dropped |
| control: Button.onClick: Manage | /mail | aliases-connect, aliases-disconnect | done |
| control: Button.onClick: Open |  |  | todo-external |
| control: Button.onClick: Open logs |  |  | todo-external |
| control: Button.onClick: Renew |  |  | todo-external |
| control: Button.onClick: Restart |  |  | todo-external |
| control: Button.onClick: Turn off alias | - | - | dropped |
| control: Chip.onClick |  |  | dropped |
| control: CodeCard.onCopy | /mail | codes-list, client | done |
| control: DropdownMenuItem.onSelect: Block a sender | - | - | dropped |
| control: DropdownMenuItem.onSelect: Edit | /mail | mail-accounts-update | done |
| control: DropdownMenuItem.onSelect: Folders to sync |  |  | dropped |
| control: DropdownMenuItem.onSelect: Load remote images |  |  | dropped |
| control: DropdownMenuItem.onSelect: Mark as unread |  |  | dropped |
| control: DropdownMenuItem.onSelect: Rename note | - | - | dropped |
| control: DropdownMenuItem.onSelect: Show mail | - | - | dropped |
| control: DropdownMenuItem.onSelect: Show original |  |  | dropped |
| control: IconButton.onClick: Archive |  |  | dropped |
| control: IconButton.onClick: Delete |  |  | dropped |
| control: IconButton.onClick: Reply |  |  | dropped |
| control: IconButton.onClick: Write |  |  | dropped |
| control: Input.onChange: Find an alias | - | - | dropped |
| control: MailAccountSettings.onChange: Personal · alex@example.com |  |  | dropped |
| control: MailComposer.onDiscard |  |  | dropped |
| control: MailComposer.onSend |  |  | dropped |
| control: MailFolderList.onSelect: Mailboxes |  |  | dropped |
| control: MessageList.onSelect: Messages | /mail | mail-messages-get | done |
| control: SegmentedControl.onValueChange: Mail view | /mail | client | done |
| control: SettingsSelect.onValueChange: Agents may read | /mail | settings-list | done |
| control: SettingsSelect.onValueChange: Agents may send | /mail | settings-list | done |
| control: SettingsSelect.onValueChange: Check for new mail |  |  | dropped |
| control: SettingsSelect.onValueChange: DavMail mode |  |  | todo-external |
| control: SettingsSelect.onValueChange: Forward aliases to | - | - | dropped |
| control: SettingsSelect.onValueChange: Keep a copy |  |  | dropped |
| control: SettingsSelect.onValueChange: Load remote images |  |  | dropped |
| control: SettingsSelect.onValueChange: Name aliases after | - | - | dropped |
| control: SettingsSelect.onValueChange: Turn off leaking aliases | - | - | dropped |
| control: Switch.onCheckedChange: Make a new alias for every sign-up | - | - | dropped |
| control: Switch.onCheckedChange: Share calendars and contacts |  |  | todo-external |
| control: Switch.onCheckedChange: Use codes from mail | - | - | dropped |
| panel: Open the link of a mail on the phone (not in the design, DECISIONS 307) | /mail | mail-messages-open-link | done |
| panel: Mailboxes agents may see, answered for every mailbox there is now and asked at a new one (DECISIONS 342) | /mail | mail-accounts-agents, mail-accounts-create | done |
| panel: Codes from texts and apps above the list (DECISIONS 342) | /mail | codes-list | done |

## Pages/Internet

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /internet | net-dns-get, net-resolvers, net-dns-stats, net-dns-log, device-get | done |
| story: CustomResolver | /internet | net-dns-get, net-dns-put | done |
| story: Vpn | /internet | net-exits, net-safety-get, net-rules-get, net-apply-status | partial |
| story: Routing | /internet | net-rules-get, net-exits, net-traffic-today, net-rules-test | partial |
| story: RoutingInvalid | /internet | net-rules-get | partial |
| control: Button.onClick | /internet | net-dns-put | done |
| control: Button.onClick: Allow | /internet | net-dns-allow | done |
| control: Button.onClick: Edit | /internet | net-dns-get, net-dns-put | done |
| control: Button.onClick: Full log | /internet | net-dns-log | done |
| control: DnsStats.onPageChange: DNS today | /internet | net-dns-stats | done |
| control: DnsView.onResolver | /internet | net-dns-put | done |
| control: DropdownMenuItem.onSelect | /internet | net-exit-probe, net-exit-speed, net-exit-config | done |
| control: RadioGroup.onValueChange: DNS resolver | /internet | net-dns-put | done |
| control: RouteTestForm.onTest | /internet | net-rules-test, device-get, devices-apps-list | done |
| control: RouteView.onRules | /internet | net-rules-put | done |
| control: RoutingRuleEditor.onAdd | /internet | net-rules-put | partial |
| control: RoutingRuleEditor.onDefaultExitChange | /internet | net-rules-put | done |
| control: RoutingRuleEditor.onEdit | /internet | net-rules-put | partial |
| control: RoutingRuleEditor.onRulesChange | /internet | net-rules-put | done |
| control: SegmentedControl.onValueChange: DNS protocol | /internet | net-dns-put | done |
| control: SegmentedControl.onValueChange: Internet view | /internet | client | done |
| control: SettingsSelect.onValueChange | /internet | net-dns-put | done |
| control: SettingsSelect.onValueChange: Reconnect after | /internet | net-safety-put | done |
| control: Switch.onCheckedChange: Ads and trackers | /internet | net-dns-put | done |
| control: Switch.onCheckedChange: Adult content | /internet | net-dns-put | done |
| control: Switch.onCheckedChange: Fall back to plain DNS | /internet | net-dns-put | done |
| control: Switch.onCheckedChange: Kill switch | /internet | net-safety-put | done |
| control: Switch.onCheckedChange: Malware and phishing | /internet | net-dns-put | done |
| control: Switch.onCheckedChange: Use the VPN's DNS | /internet | net-safety-put | done |
| control: VpnConnectionCard.onConnect | /internet | net-exit-update | done |
| control: VpnConnectionCard.onDisconnect | /internet | net-exit-update | done |
| control: VpnConnectionCard.onEdit | /internet | net-exit-update | done |
| control: VpnConnectionCard.onRemove | /internet | net-exit-remove | done |
| control: VpnImportOptions.onImport: Add a connection | /internet | net-exit-import, net-exit-import-openvpn | partial |
| panel: Keep apps off this server's network: automatic, off or chosen subnets (not in the design) | /internet | net-lan, net-safety-put | planned |
| panel: Country and tags of an exit, which skills ask for (not in the design, DECISIONS 150) | /internet | net-exit-update | done |
| panel: The rules as rows on a narrow screen, with the place, the switch and Delete in what a row opens (DECISIONS 348) | /internet | net-rules-get, net-rules-put, net-rules-test | done |

## Pages/News

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /news | link-news, link-status, link-asset | partial |
| story: ImageUpdate | /news | link-news, link-asset | partial |
| story: Loading | /news | link-news | done |
| story: LoadFailed | /news | link-news, link-status, link-refresh | done |
| story: LinkOff | /news | link-news, link-status | done |
| control: IntegrationOffNotice.onOpenSettings: The popcan.app link is off | /news | client | done |
| control: NewsList.onOpen: News | /news | link-news-read | done |
| control: NewsList.onRetry: News | /news | link-refresh | done |
| control: SegmentedControl.onValueChange: News filter | /news | link-news | done |
| control: Switch.onCheckedChange: Achievements | - | - | dropped |
| control: Switch.onCheckedChange: Address under cans.page | - | - | dropped |
| control: Switch.onCheckedChange: News from popcan.app | - | - | dropped |

## Pages/Settings

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /settings | settings-list, settings-put | done |
| story: SignInAndSecurity | /settings/:tab | passkeys-list, passkey-add-begin, passkey-add-finish, passkey-delete, password-change, sessions-list, session-revoke, sessions-revoke-others | done |
| story: ApiAndMcpAccess | /settings/:tab/:part | tokens-list, tokens-create, tokens-revoke, settings-put | done |
| story: StorageAndRetention | /settings/:tab/:part | storage-usage, cleanup-plan, cleanup-run, settings-list, settings-put | done |
| story: NothingMatches | /settings | client | done |
| story: AccessibilityPage | /settings/:tab | settings-list, settings-put | done |
| story: VoicePage | /settings/:tab/:part | settings-list, settings-put, settings-reset | partial |
| control: AppearancePanel.onFollowSystemChange | /settings/:tab | settings-put | done |
| control: AppearancePanel.onLookChange | /settings/:tab | settings-put | done |
| control: Button.onClick | /settings/:tab/:part | tokens-create, system-export | done |
| control: Button.onClick: Check now |  |  | todo-external |
| control: Button.onClick: Connect |  |  | todo-external |
| control: Button.onClick: Edit | /settings/:tab/:part | webhooks-list, webhooks-create, webhooks-update, webhooks-delete, webhooks-test | done |
| control: Button.onClick: Edit list | /settings/:tab/:part | settings-put | done |
| control: Button.onClick: Install local voice | /settings/:tab/:part | voice-install, voice-status | done |
| control: Button.onClick: Open | /settings/:tab | client | done |
| control: Button.onClick: Open Internet | /settings/:tab | client | done |
| control: Button.onClick: Open log | /settings/:tab/:part | audit-list, audit-export | done |
| control: Button.onClick: Remove |  |  | planned |
| control: Button.onClick: Reset appearance | /settings/:tab | settings-reset | done |
| control: Button.onClick: Reset… | /settings/:tab/:part | system-reset | done |
| control: Button.onClick: Rotate now |  |  | planned |
| control: Button.onClick: Show | /settings/:tab | system-licences | done |
| control: Button.onClick: Show new codes | /settings/:tab | recovery-codes, recovery-codes-new | done |
| control: Button.onClick: Show public key | /skills | skills-remote | partial |
| control: Button.onClick: Sign out everywhere else | /settings/:tab | sessions-revoke-others | done |
| control: DropdownMenuItem.onSelect |  |  | planned |
| control: InlineConfirm.onConfirm: Forget | /settings/:tab | agent-forget | done |
| control: InlineConfirm.onConfirm: Revoke | /settings/:tab | session-revoke | done |
| control: Input.onChange: Find a setting | /settings | client | done |
| control: PasskeyList.onAdd | /settings/:tab | passkey-add-begin, passkey-add-finish | done |
| control: PasskeyList.onRemove | /settings/:tab | passkey-delete | done |
| control: SegmentedControl.onValueChange | /settings/:tab | settings-put | done |
| control: SettingsLayout.onLinkClick | /settings | client | done |
| control: SettingsLayout.onValueChange | /settings/:tab | client | done |
| control: SettingsSelect.onValueChange: Agent needs approval | /settings/:tab | settings-put | done |
| control: SettingsSelect.onValueChange: Agents may read screen text | /settings/:tab/:part | settings-put | done |
| control: SettingsSelect.onValueChange: App notifications | /settings/:tab | settings-put | done |
| control: SettingsSelect.onValueChange: Captured traffic | /settings/:tab | settings-put | done |
| control: SettingsSelect.onValueChange: Cleanup threshold | /settings/:tab/:part | settings-put | done |
| control: SettingsSelect.onValueChange: Failed tasks and backups | /settings/:tab | settings-put | done |
| control: SettingsSelect.onValueChange: Give the keyboard back |  |  | planned |
| control: SettingsSelect.onValueChange: Language | /settings/:tab | settings-put | done |
| control: SettingsSelect.onValueChange: Logcat | - | - | dropped |
| control: SettingsSelect.onValueChange: New devices go to | - | - | dropped |
| control: SettingsSelect.onValueChange: Open on start | /settings/:tab | settings-put | done |
| control: SettingsSelect.onValueChange: Passing messages stay |  |  | planned |
| control: SettingsSelect.onValueChange: Session recordings | - | - | dropped |
| control: SettingsSelect.onValueChange: Skill artifacts | /settings/:tab/:part | settings-put | done |
| control: SettingsSelect.onValueChange: Speech-to-text model | /settings/:tab | settings-put | partial |
| control: SettingsSelect.onValueChange: Stay signed in for | /settings/:tab | settings-put | done |
| control: SettingsSelect.onValueChange: Task run history | /settings/:tab/:part | settings-put | done |
| control: SettingsSelect.onValueChange: Text-to-speech model | /settings/:tab | settings-put | partial |
| control: SettingsSelect.onValueChange: Time zone | /settings/:tab | settings-put | done |
| control: SettingsSelect.onValueChange: Token lifetime | /settings/:tab/:part | settings-put | done |
| control: SettingsSelect.onValueChange: Voice | /settings/:tab/:part | settings-put | partial |
| control: Slider.onValueChange | /settings/:tab/:part | settings-put | done |
| control: StorageCleanup.onCleanUp | /settings/:tab/:part | cleanup-plan, cleanup-run | done |
| control: Switch.onCheckedChange | /settings/:tab | settings-put | done |
| control: Switch.onCheckedChange: Accessibility mode | /settings/:tab | settings-put | done |
| control: Switch.onCheckedChange: Frosted glass | /settings/:tab | settings-put | done |
| control: TokenList.onRevoke | /settings/:tab/:part | tokens-revoke | done |
| control: TokenList.onRevoke: MCP clients | /settings/:tab/:part | tokens-revoke | done |
| control: VoiceControl.onEnd |  |  | planned |
| control: VoiceControl.onStart |  |  | planned |
| control: VoiceControl.onStop |  |  | planned |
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
| panel: Connect other programs: claude.ai or another, address, key and steps, the programs that have a key (DECISIONS 273, 346) | /settings/:tab/:part | address-get, tokens-list, tokens-create, tokens-revoke | done |
| panel: popcan.app ID shown (not in the design) | /settings/:tab/:part | link-status | done |
| panel: popcan.app ID create with confirm step (not in the design) | /settings/:tab/:part | link-id-create | done |
| panel: popcan.app ID restore from 12 words (not in the design) | /settings/:tab/:part | link-id-restore | done |
| panel: popcan.app ID forget (not in the design) | /settings/:tab/:part | link-id-forget | done |
| panel: popcan.app ID merge from the other ID's 12 words (not in the design) | /settings/:tab/:part | link-id-merge | done |
| panel: popcan.app ID delete with a typed word (not in the design) | /settings/:tab/:part | link-id-delete | done |
| panel: popcan.app ID export request, pending since and download (not in the design) | /settings/:tab/:part | link-id-export-request, link-id-export-download, link-status | done |
| panel: Place for the weather, typed or from the browser, and off (not in the design, DECISIONS 154) | /settings/:tab | settings-put, settings-reset | done |
| panel: Accessibility: accessibility mode, size, contrast, motion, how long passing messages stay, the key that gives the keyboard back, Tab to the phone, full resolution, who reads the screen and the apps that are not read (not in the design, DECISIONS 185, 298) | /settings/:tab | settings-list, settings-put | done |
| panel: Voice: what listens and speaks (the roles stt and tts), where audio goes, local voice install and removal, cloud voice, language, voice name, how you talk, the pause that ends a phrase, noise suppression, spoken replies and the talk and stop shortcuts (not in the design, DECISIONS 187) | /settings/:tab/:part | voice-status, voice-install, voice-remove, settings-list, settings-put, settings-reset | done |
| panel: voice bar (VoiceControl) in the Agent chat and app work chats: push to talk drafts, conversation sends, stop and sleep handled first, replies read aloud; the listening socket is raw | /agent/:id | client, voice-status, voice-speak | done |
| panel: voice commands on the phone's screen: global commands, scrolling, numbers (NumberOverlay), names, grid (GridOverlay) and dictation; the listening and accessibility sockets are raw | /phone/:part | client, voice-status, devices-input-dictate | done |
| panel: Accessibility, Fixing apps: the models for voice requests and for guessed names and recognised screens, where screen contents go, guessing names, recognising screens, forgetting guesses (not in the design, DECISIONS 188, 189) | /settings/:tab/:part | a11y-status, a11y-guesses-forget, settings-put | done |
| panel: Accessibility, Your fixes: the owner's fixes by app, delete one or an app's, export and import an app's as a file (not in the design, DECISIONS 189) | /settings/:tab/:part | a11y-fixes, a11y-fix-delete, a11y-fixes-delete, a11y-fixes-export, a11y-fixes-import | done |
| panel: Voice, Your way of saying commands: understanding other requests, the owner's phrases, recording one, deleting one or all (not in the design, DECISIONS 188) | /settings/:tab/:part | voice-phrases, voice-phrase-add, voice-phrase-delete, voice-phrases-forget, settings-put | done |
| panel: voice requests the commands do not cover on the phone's screen (one action or a spoken numbered choice), assist with spoken progress and stop, confirm and deny by an approval's code, fill code, the app's own voice commands (DECISIONS 188, 189) | /phone/:part | voice-intent, devices-apps-launch, agent-chat-create, agent-chat-get, agent-chat-cancel, inbox-list, inbox-decide, devices-input-fill-code | done |
| panel: Fix label in the mirror's context menu: name, role, hide and a voice command of one element (not in the design, DECISIONS 189) | /phone/:part | a11y-fix-add | done |
| panel: the Reader tab of the text view and Recognize screen (DECISIONS 189); recognition goes through the raw accessibility socket | /phone/:part | devices-a11y-reader | done |
| panel: the panel's microphone as the phone's microphone (More menu on the phone's screen); the microphone socket is raw | /phone/:part | client, device-get | done |
| panel: captions of the phone's sound under its screen with their history, and typed text said into the phone's microphone (not in the design, DECISIONS 190); the captions socket is raw | /phone/:part | voice-status, devices-microphone-say | done |
| panel: Accessibility, Hearing: captions of the phone's sound and visual alerts; visual alerts over every page from the shell's status (not in the design, DECISIONS 190) | /settings/:tab | settings-put, shell-status | done |
| panel: Ask for help from the phone's menu and the text view's protected screen: mode, time, the link, its state, revoke and the last links; the helper's page at /help/<token> (six states as drawn, DECISIONS 358) sits outside the panel's routes and its screen socket is raw (not in the design, DECISIONS 191) | /phone/:part | help-create, help-list, help-revoke, help-visit, help-claim | done |

## Pages/Shell

| Item | Route | API | Status |
|---|---|---|---|
| story: Everyday | / | shell-status, inbox-list, settings-put | done |
| story: Develop | /skills | shell-status, skills-list, skills-files | done |
| story: Task | /agent/:id | shell-status | done |
| story: ConnectionLost | / | shell-status | done |
| story: Narrow | / | client | done |
| story: NarrowMenu | / | shell-status | done |
| story: NarrowDevelopMenu | /skills | shell-status, skills-list, skills-files | done |
| story: NarrowConnectionLost | / | shell-status | done |
| story: RightToLeft | / | client | done |
| story: LargeText | / | client | done |
| control: ConnectionBanner.onRetry: Last update at 14:20. Trying again on its own. | / | shell-status | done |
| control: PageHeader.onBack | /pages/:skill/:name | client | done |
| control: PageHeader.onTabChange | /tasks | client | done |
| control: ShellFrame.onMode | / | client | done |
| control: ShellFrame.onPage | / | client | done |
| panel: One line on top, tabs under it and an item in place of its list on a narrow screen (DECISIONS 348) | / | client | done |

## Pages/Numbers

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /calls | numbers-overview, conversations-list, conversations-get | done |
| story: Conversation | /calls/talk/:talk | conversations-get, conversations-update, numbers-send | done |
| story: Phishing | /calls/talk/:talk | conversations-get, numbers-block | done |
| story: Calls | /calls | conversations-list, conversations-get, calls-heard, calls-overview | done |
| story: Lines | /calls/:tab | numbers-overview, numbers-lines-update, numbers-accounts-create, numbers-lines-release, numbers-usage, calls-overview, calls-routes-set, calls-trunks-create, settings-put | done |
| control: Button.onClick | /calls/:tab | numbers-accounts-create, calls-trunks-create | done |
| control: Button.onClick: Block number | /calls/talk/:talk | numbers-block | done |
| control: CallList.onCallBack: Recent calls | /calls/talk/:talk | calls-overview, calls-call-back | done |
| control: CodeCard.onCopy | /calls/talk/:talk | client | done |
| control: DropdownMenuItem.onSelect: Add to contacts | /calls/talk/:talk | contacts-create, contacts-list | done |
| control: DropdownMenuItem.onSelect: Block number | /calls/talk/:talk | numbers-block | done |
| control: DropdownMenuItem.onSelect: Mark as unread | /calls/talk/:talk | conversations-update | done |
| control: DropdownMenuItem.onSelect: Show usage | /calls/:tab | numbers-usage | done |
| control: IconButton.onClick | /calls | calls-overview | done |
| control: LineCard.onEnabledChange | /calls/:tab | numbers-lines-update | done |
| control: LineCard.onRelease | /calls/:tab | numbers-lines-release | done |
| control: LineCard.onRouting | /calls/:tab | calls-routes-set | done |
| control: LineSettings.onChange: US number settings | /calls/:tab | numbers-lines-update, calls-routes-set | done |
| control: ReplyComposer.onAssist: Message | /calls/talk/:talk | numbers-draft | done |
| control: ReplyComposer.onSend: Message | /calls/talk/:talk | numbers-send | done |
| control: ReplyComposer.onValueChange: Message | /calls/talk/:talk | client | done |
| control: SegmentedControl.onValueChange: Line | /calls | conversations-list | done |
| control: SegmentedControl.onValueChange: Numbers view | /calls | client | done |
| control: SettingsSelect.onValueChange: Agents may answer | - | - | dropped |
| control: SettingsSelect.onValueChange: Agents may call | - | - | dropped |
| control: SettingsSelect.onValueChange: Agents may read SMS | /calls/:tab | settings-put, numbers-threads-list, numbers-threads-get | done |
| control: SettingsSelect.onValueChange: Agents may send SMS | /calls/:tab | settings-put, numbers-send | done |
| control: SettingsSelect.onValueChange: Sign-up number | /calls/:tab | settings-put, numbers-overview | done |
| control: SmsThreadList.onSelect: Conversations | /calls/talk/:talk | conversations-get, conversations-update | done |
| control: Switch.onCheckedChange: Agent answers unknown numbers | - | - | dropped |
| control: Switch.onCheckedChange: Block likely spam | /calls/:tab | settings-put | done |
| control: Switch.onCheckedChange: Record calls | /calls/:tab | settings-put | done |
| control: Switch.onCheckedChange: SIP encryption | - | - | dropped |
| control: Switch.onCheckedChange: Voicemail | /calls/:tab | settings-put | done |
| control: VoicemailPlayer.onPlayingChange: Voicemail from Unknown caller | /calls/talk/:talk | calls-heard | done |
| panel: Calls into text: the switch with the address recordings go to, the text under a recording with both sides, ask again, search (not in the design, DECISIONS 147) | /calls | settings-put, model-roles, calls-transcript, calls-transcribe, calls-list | done |
| panel: Recording: which calls, the notice with its dialog and the owner's own phrase, when it starts, how long it is kept, each side alone, the button on the card of a call; dialling any number (not in the design, DECISIONS 289) | /calls/:tab | settings-put, calls-notice, calls-notice-set, calls-notice-phrase-set, calls-notice-phrase-delete, calls-list | done |
| panel: Own SIP server: encryption of one connection, why it was refused, the next extension on it (not in the design, DECISIONS 295) | /calls/:tab | calls-overview, calls-trunks-create, calls-trunks-update | done |
| panel: Numbers: lines, accounts, this month, who listens, recording, in and out, with a dialog for each thing (DECISIONS 341) | /calls/:tab | numbers-overview, numbers-usage, numbers-accounts-create, numbers-accounts-update, numbers-accounts-refresh, numbers-accounts-delete, numbers-lines-update, numbers-lines-release, calls-overview, calls-routes-set, calls-trunks-create, calls-trunks-update, calls-trunks-delete, calls-trunks-certificate, calls-notice, calls-notice-set, calls-notice-phrase-set, calls-notice-phrase-delete, model-roles, model-role-set, agent-connections, settings-list, settings-put | done |
| panel: The card of a call over every page, in every state (DECISIONS 341) | / | calls-list, calls-waits-list, calls-waits-code, calls-waits-close, calls-notice, numbers-overview, settings-list | done |
| panel: One list of messages and calls with six filters, a line and a search over names, numbers, messages and what was said; a hit opens at its place (DECISIONS 333, 340) | /calls | conversations-list, conversations-get | done |
| panel: Send again a message that failed, went out in part or may have been sent; the reason why there is no message field (DECISIONS 333, 340) | /calls/talk/:talk | numbers-send, numbers-overview | done |
| panel: Delete a conversation, with a choice between messages and everything, or one call with its recording and text (DECISIONS 333, 340) | /calls/talk/:talk | conversations-delete, calls-delete | done |
| panel: New message or call: contacts, a keypad, the line, what a call may cost, emergency numbers refused (DECISIONS 340) | /calls | contacts-list, calls-number-check, conversations-list, numbers-send | done |
| panel: Wait for a call with a code: a row on top of the list that opens large, listen, take the call, give the code to a task, wait again (DECISIONS 282, 333, 340) | /calls | calls-waits-open, calls-waits-list, calls-waits-code, calls-waits-close | done |
| panel: A contact's conversations and the line it is called and written from (DECISIONS 340) | /contacts | conversations-list, calls-overview, numbers-overview | done |

## Pages/Skills

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /skills | skills-list, skills-files, runs-list | partial |
| story: Git | /skills | skills-history, skills-diff, skills-save, skills-revert, skills-status, skills-push | done |
| story: Artifacts | /skills | skills-artifacts, skills-artifact-get, skills-artifact-delete | done |
| story: Problems | /skills | skills-check, skills-save | partial |
| story: Review | /skills | skills-review, skills-approve, skills-reject | done |
| control: ArtifactList.onOpen: Artifacts | /skills | skills-artifact-get | done |
| control: BottomPanel.onValueChange: Bottom panel | /skills | client | done |
| control: Button.onClick | /skills | skills-approve, skills-revoke, skills-test, skills-check, runs-start | done |
| control: CodeEditor.onChange | /skills | client | done |
| control: CodeEditor.onSave | /skills | skills-files, skills-save | done |
| control: CommitList.onSelect: History | /skills | skills-diff | done |
| control: EditorTabs.onClose: Open files | /skills | client | done |
| control: EditorTabs.onValueChange: Open files | /skills | client | done |
| control: FileTree.onExpandedChange: Skill files | /skills | client | done |
| control: FileTree.onSelect: Skill files | /skills | skills-files | done |
| control: GitPanel.onCommit | /skills | skills-save | done |
| control: GitPanel.onMessageChange | /skills | client | done |
| control: GitPanel.onOpenChange | /skills | client | done |
| control: GitPanel.onPush | /skills | skills-push | done |
| control: IconButton.onClick: New folder | /skills | client | done |
| control: IconButton.onClick: New skill | /skills | skills-save | done |
| control: ProblemList.onSelect: Problems | /skills | client | partial |
| control: RunList.onOpen: Runs | /skills | runs-list | done |
| control: SegmentedControl.onValueChange: Inspector | /skills | client | done |
| control: SkillInspector.onSide | /skills | client | done |
| control: SkillReview.onApprove: Skip promos that need a coupon code | /skills | skills-approve | done |
| control: SkillReview.onReject: Skip promos that need a coupon code | /skills | skills-reject | done |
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
| panel: Settings of the widgets, pages and Wallet items of a skill, also from a page (not in the design, DECISIONS 154) | /skills | views-config, views-config-set | done |
| panel: The quiet Develop page: editor, runs below, phone, changes and skill beside it, one part at a time in a narrow window (DECISIONS 326) | /skills | client | done |
| panel: The phone beside the code follows the run at work; take over, give back, open the phone (DECISIONS 326) | /skills | device-get, slots-get, slots-action | done |
| panel: Who or what started a run, with its profile (DECISIONS 326) | /skills | runs-list | done |
| panel: The tree of skills and files as a piece of its own, with an address for every file (DECISIONS 326) | /skills/* | skills-list, skills-files | done |

## Pages/Support Popcan

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /support | link-support | partial |
| story: OneTime | /support | link-support | partial |
| control: Button.onClick | /support | link-support-pay | done |
| control: SegmentedControl.onValueChange | /support | client | done |
| control: SupportAmounts.onValueChange: Amount | /support | client | done |

## Pages/Tasks

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /tasks | tasks-list, tasks-recent, shell-status, skills-list | done |
| story: FailedScript | /tasks/:id | runs-list, runs-cancel | done |
| story: NewTask | /tasks | tasks-create | done |
| story: NoTasks | /tasks | tasks-list | done |
| control: Button.onClick | /tasks/:id | tasks-run, tasks-delete, tasks-update | done |
| control: Button.onClick: Cancel | /tasks | client | done |
| control: Button.onClick: Create | /tasks | tasks-create | done |
| control: Dialog.onOpenChange | /tasks | client | done |
| control: NewTaskDialog.onOpenChange | /tasks | client | done |
| control: RunsTable.onOpen | /tasks/:id | runs-list, agent-chats | done |
| control: ScheduleEditor.onValueChange | /tasks/:id | tasks-update | done |
| control: SegmentedControl.onValueChange: Filter tasks | /tasks | client | done |
| control: TaskRow.onClick | /tasks | tasks-list | done |
| control: TextButton.onClick | /tasks/:id | runs-list, agent-chats | done |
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

## Pages/Usage

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /usage | usage-get, settings-list, settings-put | done |
| story: TodayByChat | /usage | usage-get, settings-list, settings-put | done |
| story: McpClients | /usage | usage-get, settings-list, settings-put | done |
| control: SegmentedControl.onValueChange: Cache lifetime | /usage | settings-put | done |
| control: SegmentedControl.onValueChange: Group by | /usage | client | done |
| control: SegmentedControl.onValueChange: Period | /usage | usage-get | done |
| control: Select.onValueChange | /usage | settings-put | done |
| panel: Models, places and prices are rows that open on a narrow screen (DECISIONS 348) | /usage | usage-get | done |

## Pages/Stash

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /stash | stash-list, stash-get | done |
| story: Persona | /stash | stash-get, stash-reveal, stash-update | done |
| story: Card | /stash | stash-get, stash-reveal, stash-update | done |
| story: OneTimeCode | /stash | stash-otp | done |
| story: NothingFound | /stash | stash-list, stash-get | done |
| story: PersonaEditing | /stash | stash-reveal, stash-update | done |
| story: NewEntryType | /stash | stash-create | done |
| story: CardRiskAcceptance | /stash | stash-create | done |
| control: Button.onClick | /stash | stash-create, stash-import, stash-update | done |
| control: Button.onClick: Continue | /stash | client | done |
| control: Button.onClick: Done | /stash | stash-update | done |
| control: CardView.onCopy | /stash | stash-reveal | done |
| control: Chip.onClick | /stash | stash-list, stash-get | done |
| control: CodeBlock.onCopy: Script snippet | /stash | client | done |
| control: CopyButton.onClick | /stash | client | done |
| control: Dialog.onOpenChange | /stash | client | done |
| control: DropdownMenuItem.onSelect | /stash | stash-duplicate, stash-delete, stash-get | done |
| control: EntryRow.onSelect | /stash | stash-list, stash-get | done |
| control: EntryTypePicker.onValueChange: Entry type | /stash | client | done |
| control: FilterChips.onChange | /stash | stash-list, stash-get | done |
| control: Input.onChange: Find | /stash | stash-list, stash-get | done |
| control: OtpCode.onCopy | /stash | stash-otp | done |
| control: PersonaView.onAdd | /stash | client | done |
| control: PersonaView.onChange | /stash | stash-update | done |
| control: PersonaView.onCopy | /stash | stash-reveal | done |
| control: RadioGroup.onValueChange: Preferred pickup point | /stash | stash-update | done |
| control: RiskAcceptDialog.onAccept | /stash | client | done |
| control: RiskAcceptDialog.onOpenChange | /stash | client | done |
| control: SecretValue.onCopy | /stash | stash-reveal | done |
| control: VaultRow.onClick | /stash | stash-list, stash-get | done |
| panel: Slots of skills, filled with a saved entry or emptied (not in the design, DECISIONS 150) | /stash | stash-slots, stash-slot-link, stash-list | done |
| panel: Who may use an entry, in one choice (not in the design, DECISIONS 302) | /stash | stash-update | done |
| panel: Recently deleted, with Restore (not in the design, DECISIONS 306) | /stash | stash-deleted, stash-restore | done |
| panel: Duplicates side by side, and delete everything (DECISIONS 342) | /stash | stash-alike, stash-join, stash-apart, stash-take-out, stash-clear | done |
| panel: The consent before Stash opens, and why it is not a safe place (DECISIONS 342) | /stash | agreements-get, agreements-decide | done |
| panel: Export of all logins to a file (DECISIONS 342) | /stash | stash-export | done |
| panel: Import of logins from a file (DECISIONS 342) | /stash | stash-import | done |
| panel: Removing a passkey (DECISIONS 342) | /stash | stash-passkey-remove | done |
| panel: Deleting one item for good (DECISIONS 342) | /stash | stash-purge | done |
| panel: History of an item, all of it or its uses (DECISIONS 342) | /stash | stash-get | done |

## Pages/Wallet

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /wallet | wallet-summary, wallet-list, wallet-get, wallet-tx-list | partial |
| story: NoOffers | /wallet | wallet-list, wallet-get | done |
| story: ParcelInLocker | /wallet | wallet-get, wallet-secret-reveal | done |
| story: TrialEnding | /wallet | wallet-get, wallet-act, wallet-tx-list | done |
| story: PromoCodes | /wallet | wallet-list | done |
| story: TrainTicket | /wallet | wallet-get | done |
| story: ReturnWindow | /wallet | wallet-get, wallet-act | done |
| story: GiftCard | /wallet | wallet-get, wallet-secret-reveal, wallet-act | done |
| story: Parking | /wallet | wallet-get, wallet-act | done |
| control: Button.onClick | /wallet | wallet-status, wallet-act, wallet-open, wallet-secret-reveal | partial |
| control: Button.onClick: Cancel subscription | /wallet | wallet-act | done |
| control: Button.onClick: Stop parking | /wallet | wallet-act | done |
| control: CardMain.onActivate | /wallet | wallet-act | done |
| control: CardStack.onSelect | /wallet | wallet-get | done |
| control: Chip.onClick | /wallet | client | done |
| control: Detail.onActivate | /wallet | wallet-act | done |
| control: Detail.onSelect | /wallet | wallet-get | done |
| control: IconButton.onClick: Add a card | /wallet | wallet-create | done |
| control: LoyaltyCardStack.onSelect: Cards | /wallet | wallet-get, wallet-list | done |
| control: NeedsLane.onOpen | /wallet | wallet-summary, wallet-get | done |
| control: NeedsYouCard.onClick | /wallet | wallet-summary, wallet-get | done |
| control: OfferCard.onActivate | /wallet | wallet-act | done |
| control: OfferCard.onOpen | /wallet | client | done |
| control: OfferDialog.onActivate | /wallet | wallet-act | done |
| control: OfferDialog.onClose | /wallet | client | done |
| control: OfferDialog.onCopy | /wallet | client | done |
| control: OfferDialog.onOpenInApp | /wallet | wallet-open | done |
| control: OfferDialog.onRedeem | /wallet | wallet-act | done |
| control: OrderDetail.onRevealCode | /wallet | wallet-secret-reveal | done |
| control: PromoCodesPane.onAdd | /wallet | wallet-create | done |
| control: PromoCodesPane.onCheckout | /wallet | wallet-act | done |
| control: PromoCodesPane.onCopy | /wallet | client | done |
| control: PromoCodesPane.onSelect | /wallet | wallet-get | done |
| control: SourceListItem.onClick | /wallet | wallet-list | done |
| control: SubscriptionView.onCancelTrial | /wallet | wallet-act | done |
| control: SubscriptionView.onKeepTrial | /wallet | wallet-act | done |
| panel: Parcel card in the Mail reader | /mail | wallet-parcel | done |
| panel: An item says which actions failed on their last run (not in the design) | /wallet | wallet-get | done |
| panel: Items whose skill is paused or whose app is not installed are listed under Paused with their actions off (not in the design) | /wallet | wallet-list | done |
| panel: Offers of every card in one view, with their images (not in the design) | /wallet | wallet-list, wallet-act, wallet-open | done |
| panel: Card logos, and card and offer codes in every format drawn from the server's encoding | /wallet | wallet-get, wallet-list | done |
| panel: The Wallet, an open item and the Offers view reload when an agent or skill writes (not in the design) | /wallet | wallet-changes, wallet-summary, wallet-list, wallet-get, wallet-tx-list | done |
| panel: A card's code encodes its codeValue while its number is printed, and its balance's money value shows under the balance (not in the design) | /wallet | wallet-get, wallet-list | done |
| panel: "Found by" names the agent connection that wrote the item (not in the design) | /wallet | wallet-get | done |
| panel: Cards, their rows and offers without a picture take their app's launcher icon and colour, read by the server from the item's package (not in the design) | /wallet | wallet-get, wallet-list | done |
| panel: The big table behind a Wallet item (not in the design, DECISIONS 149) | /wallet | views-table | done |
| panel: Credit for the weather under items that show it (not in the design, DECISIONS 154) | /wallet | views-list | done |
| panel: Edit, archive with an undo, and delete after a question, in the menu of an item (DECISIONS 348) | /wallet | wallet-get, wallet-update, wallet-status, wallet-delete | done |
