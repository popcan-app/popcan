# Coverage

Every story and control of label's `Pages/*` stories, mapped to the panel route that renders it, the API operations (`operationId`, comma-separated; `client` for what needs no server call) behind it, and a status: `done` (works against the real backend), `partial` (works, with limits noted in docs/PLAN.md), `planned` (not built yet) or `todo-external` (needs an external integration, PLAN §14). `web/src/coverage.test.ts` fails when a story or control has no row, a status is unknown, or a `done`/`partial` row names a route or operation that does not exist. Run `bun scripts/coverage.ts` after vendoring label to add rows for new stories and controls.

## Pages/Achievements

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: Skills |  |  | planned |
| control: CategoryTabs.onValueChange |  |  | planned |
| control: SegmentedControl.onValueChange: Category |  |  | planned |

## Pages/Agent

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: Connections |  |  | planned |
| story: SigningIn |  |  | planned |
| story: Settings |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: Button.onClick: Disconnect |  |  | planned |
| control: Button.onClick: Make default |  |  | planned |
| control: Button.onClick: Reset |  |  | planned |
| control: Button.onClick: Set up |  |  | planned |
| control: Button.onClick: Sign in |  |  | planned |
| control: Button.onClick: Test |  |  | planned |
| control: ChatComposer.onSend |  |  | planned |
| control: Chip.onClick |  |  | planned |
| control: DeviceCode.onCancel |  |  | planned |
| control: DeviceCode.onCopy |  |  | planned |
| control: IconButton.onClick: New chat |  |  | planned |
| control: SegmentedControl.onValueChange: Agent view |  |  | planned |
| control: SegmentedControl.onValueChange: Ask me |  |  | planned |
| control: SourceListItem.onClick |  |  | planned |
| control: Switch.onCheckedChange |  |  | planned |
| control: Textarea.onChange |  |  | planned |
| control: TokenList.onRevoke: MCP clients |  |  | planned |

## Pages/Agent data

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: AgentMemory |  |  | planned |
| story: Sql |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: SwitchRow.onCheckedChange: Other agents read |  |  | planned |
| control: SwitchRow.onCheckedChange: Owner changes the schema |  |  | planned |
| control: SwitchRow.onCheckedChange: Owner writes |  |  | planned |

## Pages/Apps

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | `/apps/:package` | devices-list, devices-packages-list, devices-apps-list | partial |
| story: SystemApp | `/apps/:package` | devices-packages-list | partial |
| story: NoMatches | `/apps/:package` | devices-packages-list | done |
| control: ActionTile.onClick | `/apps/:package` | devices-apps-launch, devices-packages-uninstall | partial |
| control: ActionTile.onClick: Force stop |  |  | planned |
| control: ActionTile.onClick: Open | `/apps/:package` | devices-apps-launch | done |
| control: ActionTile.onClick: Uninstall | `/apps/:package` | devices-packages-uninstall | done |
| control: ActionTile.onClick: Update |  |  | planned |
| control: AppDetail.onSelect |  |  | planned |
| control: AppListItem.onClick | `/apps/:package` | devices-packages-list | done |
| control: Apps.onSelect |  |  | planned |
| control: Button.onClick | `/apps/:package` | devices-packages-install | done |
| control: Button.onClick: Clear cache |  |  | planned |
| control: Button.onClick: Clear data |  |  | planned |
| control: Button.onClick: Open Stash |  |  | planned |
| control: Button.onClick: Routing |  |  | planned |
| control: Chip.onClick | `/apps/:package` | devices-packages-list | done |
| control: Input.onChange: Find an app | `/apps/:package` | devices-packages-list | done |
| control: PermissionRow.onLevelChange |  |  | planned |
| control: SegmentedControl.onValueChange: Battery |  |  | planned |
| control: SegmentedControl.onValueChange: Phone | `/apps/:package` | devices-list | done |
| control: Select.onValueChange |  |  | planned |
| control: Switch.onCheckedChange |  |  | planned |
| control: Switch.onCheckedChange: Background data |  |  | planned |
| control: Switch.onCheckedChange: Display over other apps |  |  | planned |
| control: Switch.onCheckedChange: Install unknown apps |  |  | planned |
| control: Switch.onCheckedChange: Open supported links |  |  | planned |
| control: button.onClick |  |  | planned |
| control: button.onClick: Apps data |  |  | planned |

## Pages/Backups

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: Restoring |  |  | planned |
| story: NoBackups |  |  | planned |
| story: Loading |  |  | planned |
| control: BackupDeviceRow.onSelect |  |  | planned |
| control: BackupTable.onDelete |  |  | planned |
| control: BackupTable.onDownload |  |  | planned |
| control: BackupTable.onPin |  |  | planned |
| control: BackupTable.onRestore |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: Switch.onCheckedChange: Automatic backups |  |  | planned |
| control: Switch.onCheckedChange: Back up before updates |  |  | planned |
| control: Switch.onCheckedChange: Encrypt copies |  |  | planned |

## Pages/Calendar

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: Month |  |  | planned |
| story: Year |  |  | planned |
| story: NoEvents |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: Button.onClick: Close |  |  | planned |
| control: Button.onClick: Today |  |  | planned |
| control: CalendarList.onSelect |  |  | planned |
| control: Checkbox.onCheckedChange |  |  | planned |
| control: Dialog.onOpenChange |  |  | planned |
| control: EventDialog.onClose |  |  | planned |
| control: IconButton.onClick: Next |  |  | planned |
| control: IconButton.onClick: Previous |  |  | planned |
| control: MonthGrid.onDaySelect |  |  | planned |
| control: MonthGrid.onEventSelect |  |  | planned |
| control: NowAndNext.onSelect |  |  | planned |
| control: NowAndNext.onToggle |  |  | planned |
| control: PastDeck.onSelect |  |  | planned |
| control: SegmentedControl.onValueChange: Calendar view |  |  | planned |
| control: WeekGrid.onDaySelect: Week |  |  | planned |
| control: WeekGrid.onEventSelect: Week |  |  | planned |
| control: YearGrid.onMonthSelect |  |  | planned |

## Pages/Contacts and calls

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: Duplicate |  |  | planned |
| story: AgentAnswers |  |  | planned |
| story: Calls |  |  | planned |
| story: Access |  |  | planned |
| control: Button.onClick: Merge |  |  | planned |
| control: Button.onClick: Open audit log |  |  | planned |
| control: CallList.onSelect: Calls |  |  | planned |
| control: ContactCard.onAddToDevice |  |  | planned |
| control: ContactCard.onCall |  |  | planned |
| control: ContactCard.onCopyValue |  |  | planned |
| control: ContactCard.onEdit |  |  | planned |
| control: ContactCard.onEmail |  |  | planned |
| control: ContactCard.onMessage |  |  | planned |
| control: ContactList.onSelect: Contacts |  |  | planned |
| control: IconButton.onClick: New contact |  |  | planned |
| control: Input.onChange: Search contacts |  |  | planned |
| control: SegmentedControl.onValueChange: Contacts view |  |  | planned |
| control: SegmentedControl.onValueChange: Device |  |  | planned |
| control: SegmentedControl.onValueChange: Filter calls |  |  | planned |
| control: Select.onValueChange |  |  | planned |
| control: Switch.onCheckedChange |  |  | planned |
| control: Switch.onCheckedChange: Block likely spam |  |  | planned |
| control: Switch.onCheckedChange: Let agents answer unknown numbers |  |  | planned |

## Pages/Apps data

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: Schema |  |  | planned |
| story: Sql |  |  | planned |
| story: Loading |  |  | planned |
| control: Button.onClick |  |  | planned |

## Pages/Devices

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | `/devices/:id` | devices-list, devices-get, devices-displays-list | partial |
| story: Asleep | `/devices/:id` | devices-list, devices-start | done |
| control: Button.onClick: Take over |  |  | planned |
| control: DeviceInspector.onControlChange |  |  | planned |
| control: DeviceInspector.onModeChange |  |  | planned |
| control: DropdownMenuItem.onSelect | `/devices/:id` | devices-settings, devices-state, devices-screenshot, devices-restart, devices-delete, devices-displays-create | done |
| control: IconButton.onClick: Power | `/devices/:id` | devices-start, devices-stop | done |
| control: IconButton.onClick: Take snapshot | `/devices/:id` | devices-snapshots-create | done |
| control: LauncherGrid.onOpen | `/devices/:id` | devices-apps-launch | done |
| control: LauncherGrid.onStop |  |  | planned |
| control: LauncherGrid.onUninstall | `/devices/:id` | devices-packages-uninstall | done |
| control: SegmentedControl.onValueChange: Device | `/devices/:id` | devices-list | done |
| control: StageControls.onBack | `/devices/:id` | client | done |
| control: StageControls.onHome | `/devices/:id` | client | done |
| control: StageControls.onPower | `/devices/:id` | client | done |
| control: StageControls.onRecents | `/devices/:id` | client | done |
| control: StageControls.onRotate | `/devices/:id` | devices-state, devices-settings | done |
| control: StageControls.onScreenshot | `/devices/:id` | devices-screenshot | done |
| control: StageControls.onSoundChange |  |  | planned |
| control: StageOverlay.onWake | `/devices/:id` | devices-start | done |
| control: SwitchRow.onCheckedChange: Camera |  |  | planned |
| control: SwitchRow.onCheckedChange: Forward notifications |  |  | planned |
| control: SwitchRow.onCheckedChange: Location |  |  | planned |

## Pages/Files

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: GridOfPhotos |  |  | planned |
| story: DeviceDownloads |  |  | planned |
| story: AsleepDevice |  |  | planned |
| story: EmptyFolder |  |  | planned |
| story: Loading |  |  | planned |
| control: Breadcrumbs.onNavigate |  |  | planned |
| control: BulkBar.onClear |  |  | planned |
| control: BulkBar.onCopy |  |  | planned |
| control: BulkBar.onDelete |  |  | planned |
| control: BulkBar.onDownload |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: DropdownMenuItem.onSelect |  |  | planned |
| control: FileBrowser.onCheckedIdsChange: Files |  |  | planned |
| control: FileBrowser.onOpen: Files |  |  | planned |
| control: FileBrowser.onSelect: Files |  |  | planned |
| control: FilePreview.onCopyTo |  |  | planned |
| control: FilePreview.onDownload |  |  | planned |
| control: FilePreview.onOpen |  |  | planned |
| control: FilesInspector.onOpenFolder |  |  | planned |
| control: FilesInspector.onSaveText |  |  | planned |
| control: IconButton.onClick: New folder |  |  | planned |
| control: Input.onChange: Find in folder |  |  | planned |
| control: SegmentedControl.onValueChange: View |  |  | planned |
| control: StorageTree.onSelect: Storage |  |  | planned |

## Pages/Overview

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: Arranging |  |  | planned |
| story: NoWidgets |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: Button.onClick: Calendar |  |  | planned |
| control: Camera.onAction |  |  | planned |
| control: DropdownMenuItem.onSelect |  |  | planned |
| control: DropdownMenuRadioGroup.onValueChange |  |  | planned |
| control: EventCard.onSelect |  |  | planned |
| control: HomeWidget.onLook |  |  | planned |
| control: HomeWidget.onRemove |  |  | planned |
| control: IconButton.onClick |  |  | planned |
| control: WidgetGallery.onOpen |  |  | planned |
| control: WidgetMenu.onLook |  |  | planned |
| control: WidgetMenu.onRemove |  |  | planned |
| control: WidgetShortcuts.onRun |  |  | planned |
| control: WidgetSummary.onClick |  |  | planned |
| control: button.onClick |  |  | planned |
| control: button.onClick: Open Inbox |  |  | planned |

## Pages/Inbox

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /inbox | inbox-list | done |
| story: Reply | /inbox/:id | inbox-get, inbox-reply | partial |
| story: AgentQuestion | /inbox/:id | inbox-answer | done |
| story: AllCaughtUp | /inbox | inbox-list | done |
| control: ApprovalCard.onAllow | /inbox/:id | inbox-decide | done |
| control: ApprovalCard.onDeny | /inbox/:id | inbox-decide | done |
| control: Button.onClick | /inbox/:id | inbox-action | partial |
| control: Detail.onAnswer | /inbox/:id | inbox-answer, inbox-decide, inbox-reply | done |
| control: Detail.onDone | /inbox/:id | inbox-done | done |
| control: IconButton.onClick: Mark all as read | /inbox | inbox-read-all | done |
| control: IconButton.onClick: Mark as done | /inbox/:id | inbox-done | done |
| control: IconButton.onClick: Mute this sender | /inbox/:id | inbox-mute | done |
| control: IconButton.onClick: Notification settings | /settings/:tab | settings-list | partial |
| control: KeyRound.onSubmit | /inbox/:id | inbox-answer | done |
| control: NotificationRow.onSelect | /inbox/:id | inbox-read | done |
| control: ReplyComposer.onSend: Reply | /inbox/:id | inbox-reply | partial |
| control: SegmentedControl.onValueChange: Filter | /inbox | inbox-list | done |

## Pages/Mail

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | todo-external |
| story: Aliases |  |  | todo-external |
| story: Accounts |  |  | todo-external |
| story: EmptyMailbox |  |  | todo-external |
| control: Button.onClick |  |  | todo-external |
| control: Button.onClick: Manage |  |  | todo-external |
| control: Button.onClick: Open logs |  |  | todo-external |
| control: Button.onClick: Renew |  |  | todo-external |
| control: Button.onClick: Restart |  |  | todo-external |
| control: Button.onClick: Sign in again |  |  | todo-external |
| control: Chip.onClick |  |  | todo-external |
| control: CopyButton.onClick |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Block a sender |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Delete alias |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Edit |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Folders to sync |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Load remote images |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Mark as unread |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Remove |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Rename note |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Show mail |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Show original |  |  | todo-external |
| control: IconButton.onClick: Archive |  |  | todo-external |
| control: IconButton.onClick: Delete |  |  | todo-external |
| control: IconButton.onClick: Reply |  |  | todo-external |
| control: IconButton.onClick: Write |  |  | todo-external |
| control: Input.onChange: Find an alias |  |  | todo-external |
| control: MailComposer.onDiscard |  |  | todo-external |
| control: MailComposer.onSend |  |  | todo-external |
| control: MailFolderList.onSelect: Mailboxes |  |  | todo-external |
| control: MessageList.onSelect: Messages |  |  | todo-external |
| control: SegmentedControl.onValueChange: Mail view |  |  | todo-external |
| control: Switch.onCheckedChange |  |  | todo-external |
| control: Switch.onCheckedChange: Make a new alias for every sign-up |  |  | todo-external |
| control: Switch.onCheckedChange: Share calendars and contacts |  |  | todo-external |
| control: Switch.onCheckedChange: Use codes from mail |  |  | todo-external |

## Pages/Internet

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: CustomResolver |  |  | planned |
| story: Vpn |  |  | planned |
| story: Routing |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: Button.onClick: Allow |  |  | planned |
| control: Button.onClick: Edit |  |  | planned |
| control: Button.onClick: Full log |  |  | planned |
| control: Button.onClick: Test |  |  | planned |
| control: DnsView.onResolver |  |  | planned |
| control: DropdownMenuItem.onSelect |  |  | planned |
| control: DropdownMenuItem.onSelect: Move down |  |  | planned |
| control: DropdownMenuItem.onSelect: Move up |  |  | planned |
| control: DropdownMenuRadioGroup.onValueChange |  |  | planned |
| control: ExitItems.onValueChange |  |  | planned |
| control: Input.onChange |  |  | planned |
| control: RadioGroup.onValueChange: DNS resolver |  |  | planned |
| control: RouteView.onRules |  |  | planned |
| control: RuleRow.onChange |  |  | planned |
| control: RuleRow.onDelete |  |  | planned |
| control: RuleRow.onMove |  |  | planned |
| control: SegmentedControl.onValueChange: DNS protocol |  |  | planned |
| control: SegmentedControl.onValueChange: Internet view |  |  | planned |
| control: Select.onValueChange |  |  | planned |
| control: Switch.onCheckedChange |  |  | planned |
| control: Switch.onCheckedChange: Ads and trackers |  |  | planned |
| control: Switch.onCheckedChange: Adult content |  |  | planned |
| control: Switch.onCheckedChange: Fall back to plain DNS |  |  | planned |
| control: Switch.onCheckedChange: Kill switch |  |  | planned |
| control: Switch.onCheckedChange: Malware and phishing |  |  | planned |
| control: Switch.onCheckedChange: Use the VPN's DNS |  |  | planned |

## Pages/Settings

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: SignInAndSecurity |  |  | planned |
| story: ApiAndMcpAccess |  |  | planned |
| story: StorageAndRetention |  |  | planned |
| story: NothingMatches |  |  | planned |
| control: AppearancePanel.onFollowSystemChange |  |  | planned |
| control: AppearancePanel.onLookChange |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: Button.onClick: Check now |  |  | planned |
| control: Button.onClick: Clean up |  |  | planned |
| control: Button.onClick: Connect |  |  | planned |
| control: Button.onClick: Edit |  |  | planned |
| control: Button.onClick: Edit list |  |  | planned |
| control: Button.onClick: Open |  |  | planned |
| control: Button.onClick: Open Internet |  |  | planned |
| control: Button.onClick: Open log |  |  | planned |
| control: Button.onClick: Reset appearance |  |  | planned |
| control: Button.onClick: Reset… |  |  | planned |
| control: Button.onClick: Rotate now |  |  | planned |
| control: Button.onClick: Show |  |  | planned |
| control: Button.onClick: Show new codes |  |  | planned |
| control: Button.onClick: Show public key |  |  | planned |
| control: Button.onClick: Sign out everywhere else |  |  | planned |
| control: DropdownMenuItem.onSelect |  |  | planned |
| control: InlineConfirm.onConfirm: Forget |  |  | planned |
| control: InlineConfirm.onConfirm: Revoke |  |  | planned |
| control: Input.onChange: Find a setting |  |  | planned |
| control: PasskeyList.onAdd |  |  | planned |
| control: PasskeyList.onRemove |  |  | planned |
| control: SegmentedControl.onValueChange |  |  | planned |
| control: Select.onValueChange |  |  | planned |
| control: SettingsLayout.onLinkClick |  |  | planned |
| control: SettingsLayout.onValueChange |  |  | planned |
| control: Slider.onValueChange |  |  | planned |
| control: Switch.onCheckedChange |  |  | planned |
| control: Switch.onCheckedChange: Frosted glass |  |  | planned |
| control: TokenList.onRevoke |  |  | planned |
| control: TokenList.onRevoke: MCP clients |  |  | planned |

## Pages/Numbers

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | todo-external |
| story: Conversation |  |  | todo-external |
| story: Phishing |  |  | todo-external |
| story: Calls |  |  | todo-external |
| story: Lines |  |  | todo-external |
| control: Button.onClick |  |  | todo-external |
| control: Button.onClick: Routing |  |  | todo-external |
| control: CallList.onCallBack: Recent calls |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Add to contacts |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Block number |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Mark as unread |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Release number |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Rename |  |  | todo-external |
| control: DropdownMenuItem.onSelect: Show usage |  |  | todo-external |
| control: IconButton.onClick |  |  | todo-external |
| control: MessageList.onSelect: Conversations |  |  | todo-external |
| control: ReplyComposer.onAssist: Message |  |  | todo-external |
| control: ReplyComposer.onSend: Message |  |  | todo-external |
| control: ReplyComposer.onValueChange: Message |  |  | todo-external |
| control: SegmentedControl.onValueChange: Line |  |  | todo-external |
| control: SegmentedControl.onValueChange: Numbers view |  |  | todo-external |
| control: Switch.onCheckedChange |  |  | todo-external |
| control: Switch.onCheckedChange: Agent answers unknown numbers |  |  | todo-external |
| control: Switch.onCheckedChange: Block likely spam |  |  | todo-external |
| control: Switch.onCheckedChange: Record calls |  |  | todo-external |
| control: Switch.onCheckedChange: SIP encryption |  |  | todo-external |
| control: Switch.onCheckedChange: Voicemail |  |  | todo-external |
| control: VoicemailPlayer.onPlayingChange: Voicemail from Unknown caller |  |  | todo-external |

## Pages/Skills

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: Git |  |  | planned |
| story: Artifacts |  |  | planned |
| control: ArtifactList.onOpen: Artifacts |  |  | planned |
| control: BottomPanel.onValueChange: Bottom panel |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: CommitList.onSelect: History |  |  | planned |
| control: EditorTabs.onClose: Open files |  |  | planned |
| control: EditorTabs.onValueChange: Open files |  |  | planned |
| control: FileTree.onExpandedChange: Skill files |  |  | planned |
| control: FileTree.onSelect: Skill files |  |  | planned |
| control: GitPanel.onCommit |  |  | planned |
| control: GitPanel.onMessageChange |  |  | planned |
| control: GitPanel.onOpenChange |  |  | planned |
| control: GitPanel.onPush |  |  | planned |
| control: IconButton.onClick: New folder |  |  | planned |
| control: IconButton.onClick: New skill |  |  | planned |
| control: RunList.onOpen: Runs |  |  | planned |
| control: SegmentedControl.onValueChange: Inspector |  |  | planned |
| control: SkillInspector.onSide |  |  | planned |

## Pages/Support Popcan

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: OneTime |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: SegmentedControl.onValueChange |  |  | planned |
| control: SupportAmounts.onValueChange: Amount |  |  | planned |

## Pages/Tasks

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: FailedScript |  |  | planned |
| story: NewTask |  |  | planned |
| story: NoTasks |  |  | planned |
| control: Button.onClick |  |  | planned |
| control: Button.onClick: Cancel |  |  | planned |
| control: Button.onClick: Create |  |  | planned |
| control: Dialog.onOpenChange |  |  | planned |
| control: NewTaskDialog.onOpenChange |  |  | planned |
| control: RunsTable.onOpen |  |  | planned |
| control: ScheduleEditor.onValueChange |  |  | planned |
| control: SegmentedControl.onValueChange: Filter tasks |  |  | planned |
| control: TaskRow.onClick |  |  | planned |
| control: button.onClick |  |  | planned |

## Pages/Usage

| Item | Route | API | Status |
|---|---|---|---|
| story: Default |  |  | planned |
| story: TodayByChat |  |  | planned |
| story: McpClients |  |  | planned |
| control: SegmentedControl.onValueChange: Cache lifetime |  |  | planned |
| control: SegmentedControl.onValueChange: Group by |  |  | planned |
| control: SegmentedControl.onValueChange: Period |  |  | planned |
| control: Select.onValueChange |  |  | planned |

## Pages/Stash

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /stash | stash-list, stash-get | done |
| story: Persona | /stash | stash-get, stash-reveal | partial |
| story: Card | /stash | stash-get, stash-reveal, stash-update | done |
| story: OneTimeCode | /stash | stash-otp | done |
| story: NothingFound | /stash | stash-list, stash-get | done |
| control: Button.onClick | /stash | stash-create, stash-import, stash-update | done |
| control: Chip.onClick | /stash | stash-list, stash-get | done |
| control: CodeBlock.onCopy: Script snippet | /stash | client | done |
| control: CopyButton.onClick | /stash | client | done |
| control: DropdownMenuItem.onSelect | /stash | stash-update, stash-delete | partial |
| control: EntryRow.onSelect | /stash | stash-list, stash-get | done |
| control: FilterChips.onChange | /stash | stash-list, stash-get | done |
| control: Input.onChange: Find | /stash | stash-list, stash-get | done |
| control: OtpCode.onCopy | /stash | stash-otp | done |
| control: RadioGroup.onValueChange: Preferred pickup point |  |  | planned |
| control: SecretValue.onCopy | /stash | stash-reveal | done |
| control: SecretValue.onCopy: Number | /stash | stash-reveal | done |
| control: SecretValue.onRevealedChange: Number | /stash | stash-reveal | done |
| control: VaultRow.onClick | /stash | stash-list, stash-get | done |

## Pages/Wallet

| Item | Route | API | Status |
|---|---|---|---|
| story: Default | /wallet | wallet-summary, wallet-list, wallet-get | partial |
| story: NoOffers | /wallet | wallet-list | partial |
| story: ParcelInLocker | /wallet | wallet-get | partial |
| story: TrialEnding | /wallet | wallet-get, wallet-act | partial |
| story: PromoCodes | /wallet | wallet-list | partial |
| control: Button.onClick | /wallet | wallet-status, wallet-act | partial |
| control: Button.onClick: Activate | /wallet | wallet-act | partial |
| control: Button.onClick: Cancel subscription | /wallet | wallet-act | partial |
| control: Button.onClick: Cancel the trial | /wallet | wallet-act | partial |
| control: Button.onClick: Details | /wallet | wallet-get | partial |
| control: Button.onClick: Keep it | /wallet | wallet-status | partial |
| control: Button.onClick: Open in the app |  |  | planned |
| control: Button.onClick: Reveal |  |  | planned |
| control: Button.onClick: Stop parking | /wallet | wallet-act | partial |
| control: Button.onClick: Use in the app |  |  | planned |
| control: CardMain.onActivate | /wallet | wallet-act | partial |
| control: CardStack.onSelect | /wallet | wallet-get | done |
| control: Chip.onClick |  |  | planned |
| control: CodesMain.onSelect | /wallet | wallet-get | done |
| control: CopyButton.onClick |  |  | planned |
| control: Detail.onActivate | /wallet | wallet-act | partial |
| control: Detail.onSelect | /wallet | wallet-get | done |
| control: Dialog.onOpenChange | /wallet | client | done |
| control: IconButton.onClick: Add a card | /wallet | wallet-create | done |
| control: NeedsLane.onOpen | /wallet | wallet-summary, wallet-get | done |
| control: OfferAction.onActivate | /wallet | wallet-act | partial |
| control: OfferAction.onOpen |  |  | planned |
| control: OfferCard.onActivate | /wallet | wallet-act | partial |
| control: OfferCard.onOpen |  |  | planned |
| control: OfferDialog.onActivate |  |  | planned |
| control: OfferDialog.onClose |  |  | planned |
| control: SegmentedControl.onValueChange: Codes |  |  | planned |
| control: SourceListItem.onClick | /wallet | wallet-list | done |
| control: button.onClick | /wallet | wallet-get | done |
