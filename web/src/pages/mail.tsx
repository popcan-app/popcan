import {
  AccountCard,
  Button,
  Callout,
  Chip,
  CodeCard,
  CopyField,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  Empty,
  Field,
  IconButton,
  Input,
  LoadError,
  MailComposer,
  MailFolderList,
  MessageList,
  MessageView,
  MoreMenu,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Switch,
  Tag,
  Textarea,
  type MailDraft,
  type MailFolderGroup,
  type MailMessageSummary as KitSummary,
} from "@popcan/ui"
import { Archive, Inbox, KeyRound, Mail, Plus, Reply, Search, Trash, TriangleExclamationPoint } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  mailAccountsCreate,
  mailAccountsDelete,
  mailAccountsList,
  mailAccountsSync,
  mailAccountsUpdate,
  mailMessagesDelete,
  mailMessagesGet,
  mailMessagesList,
  mailMessagesUpdate,
  mailSend,
  type MailAccount,
  type MailMessage,
  type MailMessageSummary,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { download } from "../lib/download"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import {
  boxId,
  emptyForm,
  formOf,
  formProblem,
  inputOf,
  listParams,
  parseBox,
  quote,
  replySubject,
  replyTarget,
  sendFrom,
  senderName,
  splitAddresses,
  type AccountForm,
} from "./mail-model"

type Tab = "mail" | "accounts"

const searchIcon = <Search aria-hidden />
const warnIcon = <TriangleExclamationPoint />
const mailIcon = <Mail />

function errText(e: unknown): string {
  return e instanceof Error && e.message ? e.message : t("mailp.error")
}

function kindLabel(a: MailAccount): string {
  if (a.kind === "imap") return a.canSend ? t("mailp.account.kind.imapSmtp") : t("mailp.account.kind.imap")
  return a.canSend ? t("mailp.account.kind.webhookSmtp") : t("mailp.account.kind.webhook")
}

function accountError(a: MailAccount): string | undefined {
  return a.error ? t(`mailp.account.error.${a.error}`) : undefined
}

function folderGroups(list: readonly MailAccount[], unread: number, codes: number): MailFolderGroup[] {
  return [
    {
      id: "all",
      folders: [
        { id: "all", name: t("inbox.mail.folders.all"), kind: "inbox", unread },
        { id: "codes", name: t("inbox.mail.folders.codes"), icon: <KeyRound />, tone: "ok", count: codes },
      ],
    },
    {
      id: "boxes",
      label: t("inbox.mail.folders.mailboxes"),
      folders: list.map((a) => ({
        id: boxId({ kind: "account", id: a.id }),
        name: a.name,
        accent: a.accent,
        description: a.address,
        unread: a.unread,
        error: accountError(a),
        disabled: !a.enabled,
      })),
    },
    {
      id: "folders",
      label: t("mailp.folders.folders"),
      folders: [
        { id: "f:archive", name: t("mailp.folders.archive"), kind: "archive" },
        { id: "f:sent", name: t("mailp.folders.sent"), kind: "sent" },
        { id: "f:trash", name: t("mailp.folders.trash"), kind: "trash" },
      ],
    },
  ]
}

function badgeOf(m: MailMessageSummary): ReactNode {
  if (!m.code && !m.lure) return undefined
  return (
    <>
      {m.lure && (
        <Tag size="sm" tone="danger">
          <TriangleExclamationPoint aria-hidden />
          {t("mailp.lure")}
        </Tag>
      )}
      {m.code && (
        <Tag size="sm" tone="ok" className="font-mono tabular-nums">
          <KeyRound aria-hidden />
          {m.code}
        </Tag>
      )}
    </>
  )
}

function ReplyBox({
  message,
  accounts,
  onSent,
  onClose,
}: {
  message: MailMessage
  accounts: readonly MailAccount[]
  onSent: () => void
  onClose: () => void
}) {
  const from = sendFrom(accounts, message.account)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState<string>()
  const send = (d: MailDraft) => {
    if (!from) return
    setSending(true)
    setError(undefined)
    mailSend({
      account: from.id,
      to: splitAddresses(d.to),
      cc: splitAddresses(d.cc),
      subject: d.subject,
      body: d.body,
      replyTo: message.id,
    })
      .then(() => {
        onSent()
        onClose()
      })
      .catch(() => setError(t("mailp.send.error")))
      .finally(() => setSending(false))
  }
  if (!from) return <Callout tone="warn" icon={warnIcon} title={t("mailp.compose.cantSend")} />
  return (
    <div className="rounded-lg border border-border bg-surface p-3">
      <MailComposer
        {...kitProps.mailComposer}
        variant="reply"
        fromLabel={t("inbox.mail.reply.from")}
        from={<span className="min-w-0 truncate font-mono">{from.address}</span>}
        bodyLabel={t("inbox.mail.reply.body")}
        defaultValue={{
          to: replyTarget(message),
          cc: "",
          subject: replySubject(message.subject),
          body: `\n\n${quote(message)}`,
        }}
        sending={sending}
        error={error}
        onSend={send}
        onDiscard={onClose}
      />
    </div>
  )
}

function Reader({
  id,
  accounts,
  now,
  onChanged,
  onGone,
}: {
  id: string
  accounts: readonly MailAccount[]
  now: number
  onChanged: () => void
  onGone: () => void
}) {
  const q = useQuery(`mail:${id}`, () => mailMessagesGet({ id }))
  const [replying, setReplying] = useState(false)
  const [error, setError] = useState<string>()
  const m = q.data
  const run = (p: Promise<unknown>, after: () => void) => {
    setError(undefined)
    p.then(after).catch((e: unknown) => setError(errText(e)))
  }
  const notice = useMemo(() => {
    if (!m) return undefined
    const account = accounts.find((a) => a.id === m.account)
    return (
      <div className="grid min-w-0 gap-2.5">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs">
          <span className="text-muted-foreground">{t("inbox.mail.reader.to")}</span>
          <bdi className="min-w-0 truncate font-mono">{m.to.map((a) => a.address).join(", ")}</bdi>
          {account && <Tag size="sm">{account.name}</Tag>}
        </div>
        {m.lure && (
          <Callout tone="danger" icon={warnIcon} title={t("mailp.lure")}>
            {t("mailp.lure.detail")}
          </Callout>
        )}
        {m.code && (
          <CodeCard
            {...kitProps.codeCard}
            code={m.code}
            source={t("inbox.mail.reader.code.detail", { sender: senderName(m) })}
            onCopy={() => void navigator.clipboard.writeText(m.code ?? "")}
          />
        )}
        {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      </div>
    )
  }, [m, accounts, error])
  if (q.error && !m) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  if (!m)
    return <MessageView {...kitProps.messageView} subject="" from={{ address: "" }} time="" body="" state="loading" />
  const canReply = m.folder !== "sent" && sendFrom(accounts, m.account) !== undefined
  const footer = replying ? (
    <ReplyBox message={m} accounts={accounts} onSent={onChanged} onClose={() => setReplying(false)} />
  ) : canReply ? (
    <div className="flex min-w-0 flex-wrap gap-1.5">
      <Chip onClick={() => setReplying(true)}>
        <Reply aria-hidden />
        {t("inbox.mail.reader.reply")}
      </Chip>
    </div>
  ) : undefined
  return (
    <MessageView
      {...kitProps.messageView}
      subject={m.subject}
      from={{ name: m.from.name, address: m.from.address }}
      to={m.to}
      cc={m.cc}
      time={when(m.at, now)}
      dateTime={new Date(m.at * 1000).toISOString()}
      body={m.body}
      notice={notice}
      footer={footer}
      actions={
        <>
          {canReply && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("inbox.mail.reader.reply")}
              onClick={() => setReplying(true)}
            >
              <Reply aria-hidden />
            </IconButton>
          )}
          {m.folder === "inbox" ? (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("inbox.mail.reader.archive")}
              onClick={() => run(mailMessagesUpdate({ id }, { folder: "archive" }), onGone)}
            >
              <Archive aria-hidden />
            </IconButton>
          ) : (
            m.folder !== "sent" && (
              <IconButton
                size="sm"
                variant="ghost"
                label={t("mailp.moveToInbox")}
                onClick={() => run(mailMessagesUpdate({ id }, { folder: "inbox" }), onGone)}
              >
                <Inbox aria-hidden />
              </IconButton>
            )
          )}
          <IconButton
            size="sm"
            variant="ghost"
            label={m.folder === "trash" ? t("mailp.delete.forever") : t("common.action.delete")}
            onClick={() => run(mailMessagesDelete({ id }), onGone)}
          >
            <Trash aria-hidden />
          </IconButton>
          <span className="flex-1" />
          <MoreMenu label={t("common.action.more")}>
            <DropdownMenuItem onSelect={() => run(mailMessagesUpdate({ id }, { unread: true }), onChanged)}>
              {t("inbox.mail.reader.markUnread")}
            </DropdownMenuItem>
            {m.hasOriginal && (
              <DropdownMenuItem
                onSelect={() =>
                  run(download(`/api/v1/mail/messages/${encodeURIComponent(id)}/original`, "message.eml"), () => {})
                }
              >
                {t("inbox.mail.reader.showOriginal")}
              </DropdownMenuItem>
            )}
          </MoreMenu>
        </>
      }
    />
  )
}

function Compose({
  accounts,
  open,
  onOpenChange,
  onSent,
}: {
  accounts: readonly MailAccount[]
  open: boolean
  onOpenChange: (open: boolean) => void
  onSent: () => void
}) {
  const senders = accounts.filter((a) => a.canSend && a.enabled)
  const [from, setFrom] = useState<string>()
  const [sending, setSending] = useState(false)
  const [error, setError] = useState<string>()
  const account = sendFrom(accounts, from)
  const send = (d: MailDraft) => {
    if (!account) return
    setSending(true)
    setError(undefined)
    mailSend({
      account: account.id,
      to: splitAddresses(d.to),
      cc: splitAddresses(d.cc),
      subject: d.subject,
      body: d.body,
    })
      .then(() => {
        onSent()
        onOpenChange(false)
      })
      .catch(() => setError(t("mailp.send.error")))
      .finally(() => setSending(false))
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("mailp.compose.title")} className="max-w-2xl">
        {account ? (
          <MailComposer
            {...kitProps.mailComposer}
            from={
              <Select value={account.id} onValueChange={setFrom}>
                <SelectTrigger aria-label={t("inbox.mail.reply.from")} />
                <SelectContent>
                  {senders.map((a) => (
                    <SelectItem key={a.id} value={a.id}>
                      {a.name} · {a.address}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            }
            showCc
            sending={sending}
            error={error}
            onSend={send}
            onDiscard={() => onOpenChange(false)}
          />
        ) : (
          <Callout tone="warn" icon={warnIcon} title={t("mailp.compose.cantSend")} />
        )}
      </DialogContent>
    </Dialog>
  )
}

function MailTab({
  accounts,
  unread,
  codes,
  onChanged,
}: {
  accounts: readonly MailAccount[]
  unread: number
  codes: number
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [box, setBox] = useState("all")
  const [q, setQ] = useState("")
  const [selected, setSelected] = useState<string>()
  const [composing, setComposing] = useState(false)
  const params = listParams(parseBox(box), q)
  const list = useQuery(`mail:list:${JSON.stringify(params)}`, () => mailMessagesList(params), 60_000)
  const items = list.data?.items ?? []
  const refresh = () => {
    list.reload()
    onChanged()
  }
  const summaries: KitSummary[] = items.map((m) => ({
    id: m.id,
    from: senderName(m),
    fromAddress: m.from.address,
    subject: m.subject,
    preview: m.preview,
    time: when(m.at, now),
    dateTime: new Date(m.at * 1000).toISOString(),
    unread: m.unread,
    attachments: m.attachments,
    accent: accounts.find((a) => a.id === m.account)?.accent,
    badge: badgeOf(m),
  }))
  const select = (id: string) => {
    setSelected(id)
    const m = items.find((x) => x.id === id)
    if (m?.unread) void mailMessagesUpdate({ id }, { unread: false }).then(refresh)
  }
  return (
    <div className="grid h-full min-h-0 grid-cols-[15rem_minmax(17rem,1fr)_minmax(0,1.25fr)]">
      <div className="min-h-0 overflow-y-auto border-e border-border bg-background p-1.5">
        <MailFolderList
          {...kitProps.mailFolderList}
          label={t("inbox.mail.folders.label")}
          groups={folderGroups(accounts, unread, codes)}
          selectedId={box}
          onSelect={(id) => {
            setBox(id)
            setSelected(undefined)
          }}
        />
      </div>
      <div className="grid min-h-0 grid-rows-[auto_minmax(0,1fr)] border-e border-border">
        <div className="flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border px-3 py-1.5">
          <Input
            variant="search"
            aria-label={t("inbox.mail.search.label")}
            placeholder={t("inbox.mail.search.placeholder")}
            start={searchIcon}
            className="flex-1"
            value={q}
            maxLength={200}
            onChange={(e) => setQ(e.target.value)}
          />
          <IconButton label={t("inbox.mail.write")} onClick={() => setComposing(true)}>
            <Plus aria-hidden />
          </IconButton>
        </div>
        <div className="min-h-0 overflow-y-auto">
          <MessageList
            {...kitProps.messageList}
            label={t("inbox.mail.list.label")}
            messages={summaries}
            selectedId={selected}
            onSelect={select}
            state={list.loading && !list.data ? "loading" : list.error && !list.data ? "error" : undefined}
            error={list.error ? errText(list.error) : undefined}
            onRetry={list.reload}
            emptyTitle={t("inbox.mail.list.empty.title")}
            emptyDescription={t("inbox.mail.list.empty.description")}
          />
        </div>
      </div>
      <div className="min-h-0 overflow-y-auto">
        {selected ? (
          <Reader
            key={selected}
            id={selected}
            accounts={accounts}
            now={now}
            onChanged={refresh}
            onGone={() => {
              setSelected(undefined)
              refresh()
            }}
          />
        ) : (
          <Empty
            icon={mailIcon}
            title={t("mailp.reader.empty.title")}
            description={t("mailp.reader.empty.description")}
          />
        )}
      </div>
      <Compose accounts={accounts} open={composing} onOpenChange={setComposing} onSent={refresh} />
    </div>
  )
}

function SecuritySelect({
  value,
  onChange,
  label,
}: {
  value: AccountForm["imapSecurity"]
  onChange: (v: AccountForm["imapSecurity"]) => void
  label: string
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as AccountForm["imapSecurity"])}>
      <SelectTrigger aria-label={label} />
      <SelectContent>
        <SelectItem value="tls">{t("mailp.account.security.tls")}</SelectItem>
        <SelectItem value="starttls">{t("mailp.account.security.starttls")}</SelectItem>
        <SelectItem value="none">{t("mailp.account.security.none")}</SelectItem>
      </SelectContent>
    </Select>
  )
}

function AccountEditor({
  account,
  open,
  onOpenChange,
  onSaved,
}: {
  account: MailAccount | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const [f, setF] = useState<AccountForm>(() => (account ? formOf(account) : emptyForm()))
  const [enabled, setEnabled] = useState(account?.enabled ?? true)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const set = <K extends keyof AccountForm>(k: K, v: AccountForm[K]) => setF((x) => ({ ...x, [k]: v }))
  const text = (k: keyof AccountForm) => ({
    value: f[k],
    onChange: (e: { target: { value: string } }) => set(k, e.target.value as never),
  })
  const editing = account !== null
  const problem = formProblem(f, editing)
  const submit = () => {
    if (problem) {
      setError(t(`mailp.account.problem.${problem}`))
      return
    }
    setBusy(true)
    setError(undefined)
    const body = inputOf(f, enabled)
    ;(account ? mailAccountsUpdate({ id: account.id }, body) : mailAccountsCreate(body))
      .then(() => {
        onSaved()
        onOpenChange(false)
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={account ? t("mailp.account.edit.title", { name: account.name }) : t("mailp.account.add.title")}
        className="max-w-2xl"
      >
        <form
          className="grid max-h-[70vh] gap-3 overflow-y-auto pe-1"
          autoComplete="off"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <div className="grid grid-cols-2 gap-3">
            <Field label={t("mailp.account.field.name")}>
              <Input maxLength={100} {...text("name")} />
            </Field>
            <Field label={t("mailp.account.field.address")}>
              <Input type="email" maxLength={254} {...text("address")} />
            </Field>
          </div>
          <Field label={t("mailp.account.field.kind")}>
            <SegmentedControl
              aria-label={t("mailp.account.field.kind")}
              value={f.kind}
              onValueChange={(v) => !editing && set("kind", v as AccountForm["kind"])}
            >
              <SegmentedControlItem value="imap" disabled={editing}>
                {t("mailp.account.kind.imap")}
              </SegmentedControlItem>
              <SegmentedControlItem value="webhook" disabled={editing}>
                {t("mailp.account.kind.webhook")}
              </SegmentedControlItem>
            </SegmentedControl>
          </Field>
          <h3 className="text-label font-semibold text-muted-foreground">{t("mailp.account.receive.title")}</h3>
          {f.kind === "imap" ? (
            <>
              <div className="grid grid-cols-[1fr_6rem_9rem] gap-3">
                <Field label={t("mailp.account.field.host")}>
                  <Input maxLength={253} placeholder="imap.example.com" {...text("imapHost")} />
                </Field>
                <Field label={t("mailp.account.field.port")}>
                  <Input inputMode="numeric" maxLength={5} className="tabular-nums" {...text("imapPort")} />
                </Field>
                <Field label={t("mailp.account.field.security")}>
                  <SecuritySelect
                    label={t("mailp.account.field.security")}
                    value={f.imapSecurity}
                    onChange={(v) => set("imapSecurity", v)}
                  />
                </Field>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <Field label={t("mailp.account.field.username")}>
                  <Input
                    maxLength={254}
                    placeholder={t("mailp.account.field.username.placeholder")}
                    {...text("imapUser")}
                  />
                </Field>
                <Field label={t("mailp.account.field.folder")}>
                  <Input
                    maxLength={200}
                    placeholder={t("mailp.account.field.folder.placeholder")}
                    {...text("imapFolder")}
                  />
                </Field>
              </div>
              <Field
                label={t("mailp.account.field.password")}
                description={editing && account.hasPassword ? t("mailp.account.field.password.keep") : undefined}
              >
                <Input type="password" maxLength={1000} autoComplete="new-password" {...text("password")} />
              </Field>
            </>
          ) : (
            <>
              <Field label={t("mailp.account.field.provider")}>
                <Select
                  value={f.hookProvider}
                  onValueChange={(v) => set("hookProvider", v as AccountForm["hookProvider"])}
                >
                  <SelectTrigger aria-label={t("mailp.account.field.provider")} />
                  <SelectContent>
                    <SelectItem value="raw">{t("mailp.account.provider.raw")}</SelectItem>
                    <SelectItem value="mailgun">{t("mailp.account.provider.mailgun")}</SelectItem>
                    <SelectItem value="sendgrid">{t("mailp.account.provider.sendgrid")}</SelectItem>
                    <SelectItem value="postmark">{t("mailp.account.provider.postmark")}</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              {f.hookProvider === "mailgun" && (
                <Field
                  label={t("mailp.account.field.signingKey")}
                  description={editing && account.hook?.hasKey ? t("mailp.account.field.password.keep") : undefined}
                >
                  <Input type="password" maxLength={1000} autoComplete="new-password" {...text("signingKey")} />
                </Field>
              )}
            </>
          )}
          <h3 className="text-label font-semibold text-muted-foreground">{t("mailp.account.send.title")}</h3>
          <p className="text-xs text-muted-foreground">{t("mailp.account.send.description")}</p>
          <div className="grid grid-cols-[1fr_6rem_9rem] gap-3">
            <Field label={t("mailp.account.field.host")}>
              <Input maxLength={253} placeholder="smtp.example.com" {...text("smtpHost")} />
            </Field>
            <Field label={t("mailp.account.field.port")}>
              <Input inputMode="numeric" maxLength={5} className="tabular-nums" {...text("smtpPort")} />
            </Field>
            <Field label={t("mailp.account.field.security")}>
              <SecuritySelect
                label={t("mailp.account.field.security")}
                value={f.smtpSecurity}
                onChange={(v) => set("smtpSecurity", v)}
              />
            </Field>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <Field label={t("mailp.account.field.username")}>
              <Input
                maxLength={254}
                placeholder={t("mailp.account.field.username.placeholder")}
                {...text("smtpUser")}
              />
            </Field>
            <Field
              label={t("mailp.account.field.smtpPassword")}
              description={f.kind === "imap" ? t("mailp.account.field.smtpPassword.same") : undefined}
            >
              <Input type="password" maxLength={1000} autoComplete="new-password" {...text("smtpPassword")} />
            </Field>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <Field label={t("mailp.account.field.displayName")}>
              <Input maxLength={200} {...text("displayName")} />
            </Field>
            <Field label={t("mailp.account.enabled")}>
              <Switch aria-label={t("mailp.account.enabled")} checked={enabled} onCheckedChange={setEnabled} />
            </Field>
          </div>
          <Field label={t("mailp.account.field.signature")} error={error}>
            <Textarea rows={3} maxLength={2000} {...text("signature")} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={() => onOpenChange(false)}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={busy}>
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function AccountsTab({ accounts, onChanged }: { accounts: readonly MailAccount[]; onChanged: () => void }) {
  const now = useNow(60_000)
  const [editing, setEditing] = useState<MailAccount | null | undefined>()
  const [error, setError] = useState<string>()
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(onChanged).catch((e: unknown) => setError(errText(e)))
  }
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8">
      <section className="grid min-w-0 gap-1.5">
        <div className="flex min-h-6 min-w-0 flex-wrap items-center gap-2 ps-1">
          <h2 className="min-w-0 flex-1 truncate text-label font-semibold text-muted-foreground">
            {t("inbox.mail.accounts.mailboxes")}
          </h2>
          <Button size="sm" variant="primary" onClick={() => setEditing(null)}>
            <Plus aria-hidden />
            {t("inbox.mail.accounts.add")}
          </Button>
        </div>
        {error && <Callout tone="danger" icon={warnIcon} title={error} />}
        {accounts.length === 0 ? (
          <Empty
            icon={mailIcon}
            title={t("mailp.accounts.empty.title")}
            description={t("mailp.accounts.empty.description")}
          />
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-2.5">
            {accounts.map((a) => (
              <div key={a.id} className="grid min-w-0 content-start gap-2">
                <AccountCard
                  {...kitProps.accountCard}
                  name={a.name}
                  address={a.address}
                  kind={kindLabel(a)}
                  accent={a.accent}
                  status={
                    !a.enabled
                      ? t("mailp.account.off")
                      : a.syncedAt
                        ? t("mailp.account.synced", { when: when(a.syncedAt, now) })
                        : a.kind === "imap"
                          ? t("mailp.account.never")
                          : undefined
                  }
                  error={accountError(a)}
                  onReconnect={a.error ? () => setEditing(a) : undefined}
                  onRemove={() => {
                    if (window.confirm(t("mailp.account.remove.confirm", { name: a.name })))
                      run(mailAccountsDelete({ id: a.id }))
                  }}
                  menuItems={
                    <>
                      <DropdownMenuItem onSelect={() => setEditing(a)}>{t("mailp.account.menu.edit")}</DropdownMenuItem>
                      {a.kind === "imap" && (
                        <DropdownMenuItem onSelect={() => run(mailAccountsSync({ id: a.id }))}>
                          {t("mailp.account.menu.sync")}
                        </DropdownMenuItem>
                      )}
                    </>
                  }
                />
                {a.hook && (
                  <CopyField
                    {...kitProps.copyField}
                    label={t("mailp.account.hook.label")}
                    value={`${window.location.origin}${a.hook.path}`}
                    onCopy={(v) => void navigator.clipboard.writeText(v)}
                  />
                )}
              </div>
            ))}
          </div>
        )}
        {accounts.some((a) => a.hook) && (
          <p className="ps-1 text-xs text-muted-foreground">{t("mailp.account.hook.description")}</p>
        )}
      </section>
      {editing !== undefined && (
        <AccountEditor
          key={editing?.id ?? "new"}
          account={editing}
          open
          onOpenChange={(o) => !o && setEditing(undefined)}
          onSaved={onChanged}
        />
      )}
    </div>
  )
}

export default function Page() {
  const [tab, setTab] = useState<Tab>("mail")
  const accounts = useQuery("mail:accounts", () => mailAccountsList(), 60_000)
  const items = accounts.data?.items ?? []
  const synced = items.filter((a) => a.enabled && !a.error).length
  const tabs = useMemo(
    () => (
      <SegmentedControl aria-label={t("inbox.mail.tabs.label")} value={tab} onValueChange={(v) => setTab(v as Tab)}>
        <SegmentedControlItem value="mail">{t("inbox.mail.tabs.mail")}</SegmentedControlItem>
        <SegmentedControlItem value="accounts">{t("inbox.mail.tabs.accounts")}</SegmentedControlItem>
      </SegmentedControl>
    ),
    [tab],
  )
  let body: ReactNode
  if (accounts.error && !accounts.data) body = <LoadError {...kitProps.loadError} onRetry={accounts.reload} />
  else if (!accounts.data) body = null
  else if (tab === "mail")
    body = (
      <MailTab accounts={items} unread={accounts.data.unread} codes={accounts.data.codes} onChanged={accounts.reload} />
    )
  else body = <AccountsTab accounts={items} onChanged={accounts.reload} />
  return (
    <PageShell
      section="mail"
      title={t("inbox.mail.title")}
      subtitle={t("mailp.subtitle")}
      tabs={tabs}
      status={t("mailp.status", { synced, total: items.length, unread: accounts.data?.unread ?? 0 })}
    >
      {body}
    </PageShell>
  )
}
