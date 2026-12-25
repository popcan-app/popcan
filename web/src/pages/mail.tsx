import {
  Button,
  Callout,
  Chip,
  CodeCard,
  DropdownMenuItem,
  Empty,
  IconButton,
  Input,
  LoadError,
  MailComposer,
  MailFolderList,
  MessageList,
  MessageView,
  MoreMenu,
  PhoneLayout,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Dialog,
  DialogContent,
  Tag,
  type MailDraft,
  type MailFolderGroup,
  type MailMessageSummary as KitSummary,
} from "@popcan/ui"
import { Archive, AtSign, Inbox, KeyRound, Plus, Reply, Trash, TriangleExclamationPoint } from "lucide-react"
import { useEffect, useMemo, useState, type ReactNode } from "react"
import {
  codesList,
  mailAccountsList,
  mailAliasesList,
  mailAliasesUpdate,
  mailMessagesDelete,
  mailMessagesGet,
  mailMessagesList,
  mailMessagesUpdate,
  mailSend,
  type Code,
  type MailAccount,
  type MailAlias,
  type MailMessage,
  type MailMessageSummary,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { copy, errorText } from "../lib/act"
import { download } from "../lib/download"
import { when } from "../lib/format"
import { useSettings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { AccountsTab } from "./mail-accounts"
import { AliasesTab, BlockDialog, NewAliasDialog } from "./mail-aliases"
import {
  boxId,
  codeFor,
  listParams,
  parseBox,
  quickReplies,
  quickReplyBody,
  quote,
  remaining,
  replySubject,
  replyTarget,
  sendFrom,
  senderName,
  splitAddresses,
} from "./mail-model"
import { accountError, mailIcon, searchIcon, warnIcon } from "./mail-shared"
import { WalletParcelCard } from "./wallet-parcel"

type Tab = "mail" | "aliases" | "accounts"

const maxImages = 20

function folderGroups(
  list: readonly MailAccount[],
  unread: number,
  codes: number,
  alias: MailAlias | undefined,
): MailFolderGroup[] {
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
        ...(alias
          ? [
              {
                id: boxId({ kind: "alias", id: alias.id }),
                name: alias.address,
                icon: <AtSign />,
                count: alias.mails,
              },
            ]
          : []),
        { id: "f:archive", name: t("mailp.folders.archive"), kind: "archive" },
        { id: "f:sent", name: t("mailp.folders.sent"), kind: "sent" },
        { id: "f:trash", name: t("mailp.folders.trash"), kind: "trash" },
      ],
    },
  ]
}

function badgeOf(m: MailMessageSummary): ReactNode {
  if (!m.code && !m.lure && !m.leak) return undefined
  return (
    <>
      {(m.lure || m.leak) && (
        <Tag size="sm" tone="danger">
          <TriangleExclamationPoint aria-hidden />
          {m.lure ? t("mailp.lure.title") : t("mailp.leak")}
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

function codeSource(c: Code): string {
  if (c.source === "mail") return t("inbox.mail.reader.code.detail", { sender: c.sender })
  if (c.source === "sms") return t("mailp.code.sms", { sender: c.sender })
  return t("mailp.code.app", { app: c.sender || c.app || "?", device: t("shell.section.devices") })
}

function LiveCode({ code, source }: { code: Code; source?: string }) {
  const now = useNow(1000)
  const [copied, setCopied] = useState(false)
  return (
    <CodeCard
      {...kitProps.codeCard}
      code={code.code}
      source={source ?? codeSource(code)}
      remainingSeconds={remaining(code, now)}
      totalSeconds={code.totalSeconds}
      copied={copied}
      onCopy={() => {
        copy(code.code)
        setCopied(true)
      }}
    />
  )
}

async function loadImages(id: string, count: number): Promise<string[]> {
  const out: string[] = []
  for (let n = 0; n < Math.min(count, maxImages); n++) {
    const res = await fetch(`/api/v1/mail/messages/${encodeURIComponent(id)}/images/${n}`, {
      headers: { "X-Popcan": "1" },
      credentials: "same-origin",
    })
    if (res.ok) out.push(URL.createObjectURL(await res.blob()))
  }
  return out
}

function RemoteImages({ id, count }: { id: string; count: number }) {
  const q = useQuery(`mail:images:${id}`, () => loadImages(id, count))
  const urls = q.data
  useEffect(() => () => urls?.forEach((u) => URL.revokeObjectURL(u)), [urls])
  if (q.error) return <Callout tone="warn" icon={warnIcon} title={t("mailp.images.error")} />
  if (!urls) return <p className="text-xs text-muted-foreground">{t("mailp.images.loading")}</p>
  if (urls.length === 0) return <Callout tone="warn" icon={warnIcon} title={t("mailp.images.error")} />
  return (
    <div className="flex min-w-0 flex-wrap gap-2">
      {urls.map((u) => (
        <img
          key={u}
          src={u}
          alt=""
          referrerPolicy="no-referrer"
          className="max-h-60 max-w-full rounded-md border border-border object-contain"
        />
      ))}
    </div>
  )
}

function ReplyBox({
  message,
  accounts,
  body,
  onSent,
  onClose,
}: {
  message: MailMessage
  accounts: readonly MailAccount[]
  body: string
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
          body,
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
  codes,
  now,
  onChanged,
  onGone,
}: {
  id: string
  accounts: readonly MailAccount[]
  codes: readonly Code[]
  now: number
  onChanged: () => void
  onGone: () => void
}) {
  const q = useQuery(`mail:${id}`, () => mailMessagesGet({ id }))
  const [replying, setReplying] = useState<string>()
  const [images, setImages] = useState(false)
  const [blocking, setBlocking] = useState(false)
  const [newAlias, setNewAlias] = useState(false)
  const [error, setError] = useState<string>()
  const m = q.data
  const run = (p: Promise<unknown>, after: () => void) => {
    setError(undefined)
    p.then(after).catch((e: unknown) => setError(errorText(e)))
  }
  const live = m ? codeFor(codes, m.id) : undefined
  const showImages = m !== undefined && m.images > 0 && (images || m.imagesAllowed)
  const notice = (() => {
    if (!m) return undefined
    const account = accounts.find((a) => a.id === m.account)
    const alias = m.aliasInfo
    return (
      <div className="grid min-w-0 gap-2.5">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs">
          <span className="text-muted-foreground">{t("inbox.mail.reader.to")}</span>
          <bdi className="min-w-0 truncate font-mono">{m.to.map((a) => a.address).join(", ")}</bdi>
          {account && <Tag size="sm">{account.name}</Tag>}
          {alias && (
            <Tag size="sm">
              <bdi>{t("inbox.mail.reader.aliasFor", { name: alias.site || alias.address })}</bdi>
            </Tag>
          )}
        </div>
        {m.lure && (
          <Callout tone="danger" icon={warnIcon} title={t("mailp.lure.title")}>
            {t("mailp.lure.detail")}
          </Callout>
        )}
        {m.leak && alias && (
          <Callout
            tone="danger"
            icon={warnIcon}
            title={t("inbox.mail.reader.leak.title", { name: alias.site || alias.address })}
            actions={
              <>
                <Button
                  size="sm"
                  variant="danger"
                  disabled={!alias.enabled}
                  onClick={() => run(mailAliasesUpdate({ id: alias.id }, { enabled: false }), q.reload)}
                >
                  {t("inbox.mail.reader.leak.turnOff")}
                </Button>
                <Button size="sm" onClick={() => setNewAlias(true)}>
                  {t("inbox.mail.reader.leak.makeNew")}
                </Button>
              </>
            }
          >
            {t("inbox.mail.reader.leak.detail", { count: alias.leaks })}
          </Callout>
        )}
        {live ? (
          <LiveCode code={live} source={t("inbox.mail.reader.code.detail", { sender: senderName(m) })} />
        ) : (
          m.code && (
            <CodeCard
              {...kitProps.codeCard}
              code={m.code}
              source={t("inbox.mail.reader.code.detail", { sender: senderName(m) })}
              onCopy={() => copy(m.code ?? "")}
            />
          )
        )}
        <WalletParcelCard messageId={m.id} />
        {m.images > 0 && !showImages && (
          <p className="text-xs text-muted-foreground">{t("mailp.images.blocked", { count: m.images })}</p>
        )}
        {showImages && <RemoteImages id={m.id} count={m.images} />}
        {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      </div>
    )
  })()
  if (q.error && !m) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  if (!m)
    return <MessageView {...kitProps.messageView} subject="" from={{ address: "" }} time="" body="" state="loading" />
  const canReply = m.folder !== "sent" && sendFrom(accounts, m.account) !== undefined
  const footer =
    replying !== undefined ? (
      <ReplyBox
        message={m}
        accounts={accounts}
        body={replying}
        onSent={onChanged}
        onClose={() => setReplying(undefined)}
      />
    ) : canReply ? (
      <div className="flex min-w-0 flex-wrap gap-1.5">
        {quickReplies.map((key) => (
          <Chip key={key} onClick={() => setReplying(quickReplyBody(t(key), m))}>
            {t(key)}
          </Chip>
        ))}
        <Chip onClick={() => setReplying(`\n\n${quote(m)}`)}>
          <Reply aria-hidden />
          {t("inbox.mail.reader.reply")}
        </Chip>
      </div>
    ) : undefined
  return (
    <>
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
                onClick={() => setReplying(`\n\n${quote(m)}`)}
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
              {m.images > 0 && !showImages && (
                <DropdownMenuItem onSelect={() => setImages(true)}>
                  {t("inbox.mail.reader.loadImages")}
                </DropdownMenuItem>
              )}
              {m.folder !== "sent" && (
                <DropdownMenuItem onSelect={() => setBlocking(true)}>
                  {t("inbox.mail.alias.menu.block")}
                </DropdownMenuItem>
              )}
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
      {blocking && <BlockDialog sender={m.from.address} onClose={() => setBlocking(false)} onBlocked={onChanged} />}
      {newAlias && (
        <NewAliasDialog
          open
          onOpenChange={setNewAlias}
          site={m.aliasInfo?.site ?? ""}
          onMade={(a) => {
            copy(a.address)
            onChanged()
          }}
        />
      )}
    </>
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

export function MailTab({
  accounts,
  aliases,
  codes,
  unread,
  box,
  onBox,
  onChanged,
}: {
  accounts: readonly MailAccount[]
  aliases: readonly MailAlias[]
  codes: readonly Code[]
  unread: number
  box: string
  onBox: (box: string) => void
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [q, setQ] = useState("")
  const [selected, setSelected] = useState<string>()
  const [folders, setFolders] = useState(false)
  const [composing, setComposing] = useState(false)
  const parsed = parseBox(box)
  const params = listParams(parsed, q)
  const list = useQuery(`mail:list:${JSON.stringify(params)}`, () => mailMessagesList(params), 60_000)
  const items = list.data?.items ?? []
  const alias = parsed.kind === "alias" ? aliases.find((a) => a.id === parsed.id) : undefined
  const others = parsed.kind === "codes" ? codes.filter((c) => c.source !== "mail") : []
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
    if (m?.unread) void mailMessagesUpdate({ id }, { unread: false }).then(refresh, () => undefined)
  }
  const groups = folderGroups(accounts, unread, codes.length, alias)
  return (
    <>
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={folders ? "list" : "detail"}
        onBack={() => setFolders(true)}
        backLabel={t("inbox.mail.folders.label")}
        detailTitle={groups.flatMap((g) => g.folders).find((f) => f.id === box)?.name}
        detailHeader={selected === undefined}
        listWidth="15rem"
        listLabel={t("inbox.mail.folders.label")}
        detailLabel={t("inbox.mail.list.label")}
        list={
          <div className="p-1.5">
            <MailFolderList
              {...kitProps.mailFolderList}
              label={t("inbox.mail.folders.label")}
              groups={groups}
              selectedId={box}
              onSelect={(id) => {
                onBox(id)
                setSelected(undefined)
                setFolders(false)
              }}
            />
          </div>
        }
        detail={
          <PhoneLayout
            {...kitProps.phoneLayout}
            view={selected === undefined ? "list" : "detail"}
            onBack={() => setSelected(undefined)}
            listWidth="44%"
            listLabel={t("inbox.mail.list.label")}
            detailLabel={t("mailp.reader.label")}
            list={
              <div className="grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)]">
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
                  {others.length > 0 && (
                    <div className="grid min-w-0 gap-2 border-b border-border p-3">
                      {others.map((c) => (
                        <LiveCode key={c.id} code={c} />
                      ))}
                    </div>
                  )}
                  <MessageList
                    {...kitProps.messageList}
                    label={t("inbox.mail.list.label")}
                    messages={summaries}
                    selectedId={selected}
                    onSelect={select}
                    state={list.loading && !list.data ? "loading" : list.error && !list.data ? "error" : undefined}
                    error={list.error ? errorText(list.error) : undefined}
                    onRetry={list.reload}
                    emptyTitle={t("inbox.mail.list.empty.title")}
                    emptyDescription={t("inbox.mail.list.empty.description")}
                  />
                </div>
              </div>
            }
            detail={
              selected ? (
                <Reader
                  key={selected}
                  id={selected}
                  accounts={accounts}
                  codes={codes}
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
              )
            }
          />
        }
      />
      <Compose accounts={accounts} open={composing} onOpenChange={setComposing} onSent={refresh} />
    </>
  )
}

export default function Page() {
  const [tab, setTab] = useState<Tab>("mail")
  const [box, setBox] = useState("all")
  const settings = useSettings()
  const accounts = useQuery("mail:accounts", () => mailAccountsList(), 60_000)
  const aliases = useQuery("mail:aliases", () => mailAliasesList(), 60_000)
  const codes = useQuery("codes", () => codesList(), 15_000)
  const items = accounts.data?.items ?? []
  const synced = items.filter((a) => a.enabled && !a.error).length
  const aliasesOn = aliases.data?.items.filter((a) => a.enabled).length ?? 0
  const reload = () => {
    accounts.reload()
    aliases.reload()
    codes.reload()
  }
  const tabs = useMemo(
    () => (
      <SegmentedControl aria-label={t("inbox.mail.tabs.label")} value={tab} onValueChange={(v) => setTab(v as Tab)}>
        <SegmentedControlItem value="mail">{t("inbox.mail.tabs.mail")}</SegmentedControlItem>
        <SegmentedControlItem value="aliases">{t("inbox.mail.tabs.aliases")}</SegmentedControlItem>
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
      <MailTab
        accounts={items}
        aliases={aliases.data?.items ?? []}
        codes={codes.data?.items ?? []}
        unread={accounts.data.unread}
        box={box}
        onBox={setBox}
        onChanged={reload}
      />
    )
  else if (tab === "aliases")
    body =
      aliases.error && !aliases.data ? (
        <LoadError {...kitProps.loadError} onRetry={aliases.reload} />
      ) : aliases.data ? (
        <AliasesTab
          data={aliases.data}
          accounts={items}
          settings={settings}
          onChanged={reload}
          onShowMail={(id) => {
            setBox(boxId({ kind: "alias", id }))
            setTab("mail")
          }}
        />
      ) : null
  else body = <AccountsTab accounts={items} settings={settings} onChanged={reload} />
  return (
    <PageShell
      section="mail"
      title={t("inbox.mail.title")}
      subtitle={t("mailp.subtitle")}
      tabs={tabs}
      status={t("mailp.status", {
        synced,
        total: items.length,
        unread: accounts.data?.unread ?? 0,
        aliases: aliasesOn,
      })}
    >
      {body}
    </PageShell>
  )
}
