import {
  Button,
  Callout,
  Chip,
  CodeCard,
  Empty,
  Input,
  LoadError,
  MessageList,
  MessageView,
  PhoneLayout,
  SegmentedControl,
  SegmentedControlItem,
  Tag,
  type MailMessageSummary as KitSummary,
} from "@popcan/ui"
import { AtSign, KeyRound, Smartphone, TriangleExclamationPoint, X } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  codesList,
  mailAccountsList,
  mailAliasesList,
  mailAliasesUpdate,
  mailMessagesGet,
  mailMessagesList,
  mailMessagesOpenLink,
  type Code,
  type MailAccount,
  type MailAlias,
  type MailMessageSummary,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { copy, errorText } from "../lib/act"
import { when } from "../lib/format"
import { useSettings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { AccountsTab } from "./mail-accounts"
import { AliasesTab, NewAliasDialog } from "./mail-aliases"
import { codeFor, remaining, senderName } from "./mail-model"
import { mailIcon, searchIcon, warnIcon } from "./mail-shared"
import { WalletParcelCard } from "./wallet-parcel"

type Tab = "mail" | "aliases" | "accounts"

function badgeOf(m: MailMessageSummary): ReactNode {
  if (!m.code && !m.lure && !m.leak && !m.junk) return undefined
  return (
    <>
      {m.junk && <Tag size="sm">{t("mailp.junk")}</Tag>}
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
  if (c.source === "sms") return t("mailp.code.sms", { sender: c.sender })
  return t("mailp.code.app", { app: c.sender || c.app || "?", device: t("shell.section.devices") })
}

function LiveCode({ code, source }: { code: Code; source: string }) {
  const now = useNow(1000)
  const [copied, setCopied] = useState(false)
  return (
    <CodeCard
      {...kitProps.codeCard}
      code={code.code}
      source={source}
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

function OpenLink({ id, site }: { id: string; site: string }) {
  const [state, setState] = useState<"idle" | "busy" | "opened">("idle")
  const [error, setError] = useState<string>()
  const open = () => {
    setState("busy")
    setError(undefined)
    mailMessagesOpenLink({ id })
      .then(() => setState("opened"))
      .catch((e: unknown) => {
        setState("idle")
        setError(errorText(e))
      })
  }
  return (
    <div className="grid min-w-0 gap-2">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Button size="sm" disabled={state === "busy"} onClick={open}>
          <Smartphone aria-hidden />
          {t("mailp.link.open")}
        </Button>
        <span role="status" className="min-w-0 truncate text-xs text-muted-foreground">
          {state === "opened" ? t("mailp.link.opened", { site }) : t("mailp.link.site", { site })}
        </span>
      </div>
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
    </div>
  )
}

function Reader({
  id,
  accounts,
  codes,
  now,
  onChanged,
}: {
  id: string
  accounts: readonly MailAccount[]
  codes: readonly Code[]
  now: number
  onChanged: () => void
}) {
  const q = useQuery(`mail:${id}`, () => mailMessagesGet({ id }))
  const [newAlias, setNewAlias] = useState(false)
  const [error, setError] = useState<string>()
  const m = q.data
  if (q.error && !m) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  if (!m)
    return <MessageView {...kitProps.messageView} subject="" from={{ address: "" }} time="" body="" state="loading" />
  const turnOff = (alias: string) => {
    setError(undefined)
    mailAliasesUpdate({ id: alias }, { enabled: false })
      .then(q.reload)
      .catch((e: unknown) => setError(errorText(e)))
  }
  const live = codeFor(codes, m.id)
  const source = t("inbox.mail.reader.code.detail", { sender: senderName(m) })
  const account = accounts.find((a) => a.id === m.account)
  const alias = m.aliasInfo
  const notice = (
    <div className="grid min-w-0 gap-2.5">
      <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs">
        {account && <Tag size="sm">{account.name}</Tag>}
        {m.junk && <Tag size="sm">{t("mailp.junk")}</Tag>}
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
              <Button size="sm" variant="danger" disabled={!alias.enabled} onClick={() => turnOff(alias.id)}>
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
        <LiveCode code={live} source={source} />
      ) : (
        m.code && <CodeCard {...kitProps.codeCard} code={m.code} source={source} onCopy={() => copy(m.code ?? "")} />
      )}
      {m.linkSite && <OpenLink id={m.id} site={m.linkSite} />}
      <WalletParcelCard messageId={m.id} />
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
    </div>
  )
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
      />
      {newAlias && (
        <NewAliasDialog
          open
          onOpenChange={setNewAlias}
          site={alias?.site ?? ""}
          onMade={(a) => {
            copy(a.address)
            onChanged()
          }}
        />
      )}
    </>
  )
}

export function MailTab({
  accounts,
  codes,
  alias,
  onClearAlias,
  onChanged,
}: {
  accounts: readonly MailAccount[]
  codes: readonly Code[]
  alias?: MailAlias
  onClearAlias: () => void
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [q, setQ] = useState("")
  const [selected, setSelected] = useState<string>()
  const params = { alias: alias?.id, q: q.trim() }
  const list = useQuery(`mail:list:${JSON.stringify(params)}`, () => mailMessagesList(params), 60_000)
  const messages: KitSummary[] = (list.data?.items ?? []).map((m) => ({
    id: m.id,
    from: senderName(m),
    fromAddress: m.from.address,
    subject: m.subject,
    preview: m.preview,
    time: when(m.at, now),
    dateTime: new Date(m.at * 1000).toISOString(),
    attachments: m.attachments,
    accent: accounts.find((a) => a.id === m.account)?.accent,
    badge: badgeOf(m),
  }))
  const others = codes.filter((c) => c.source !== "mail")
  return (
    <PhoneLayout
      {...kitProps.phoneLayout}
      view={selected === undefined ? "list" : "detail"}
      onBack={() => setSelected(undefined)}
      listWidth="44%"
      listLabel={t("inbox.mail.list.label")}
      detailLabel={t("mailp.reader.label")}
      list={
        <div className="grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)]">
          <div className="grid min-w-0 gap-1.5 border-b border-border px-3 py-1.5">
            <Input
              variant="search"
              aria-label={t("inbox.mail.search.label")}
              placeholder={t("inbox.mail.search.placeholder")}
              start={searchIcon}
              value={q}
              maxLength={100}
              onChange={(e) => setQ(e.target.value)}
            />
            {alias && (
              <Chip aria-label={t("mailp.alias.clear", { address: alias.address })} onClick={onClearAlias}>
                <AtSign aria-hidden />
                <bdi className="min-w-0 truncate">{alias.address}</bdi>
                <X aria-hidden />
              </Chip>
            )}
          </div>
          <div className="min-h-0 overflow-y-auto">
            {others.length > 0 && (
              <div className="grid min-w-0 gap-2 border-b border-border p-3">
                {others.map((c) => (
                  <LiveCode key={c.id} code={c} source={codeSource(c)} />
                ))}
              </div>
            )}
            <MessageList
              {...kitProps.messageList}
              label={t("inbox.mail.list.label")}
              messages={messages}
              selectedId={selected}
              onSelect={setSelected}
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
            onChanged={() => {
              list.reload()
              onChanged()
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
  )
}

export default function Page() {
  const [tab, setTab] = useState<Tab>("mail")
  const [aliasId, setAliasId] = useState<string>()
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
        key={aliasId ?? ""}
        accounts={items}
        codes={codes.data?.items ?? []}
        alias={aliases.data?.items.find((a) => a.id === aliasId)}
        onClearAlias={() => setAliasId(undefined)}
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
            setAliasId(id)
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
      status={t("mailp.status", { synced, total: items.length, aliases: aliasesOn })}
    >
      {body}
    </PageShell>
  )
}
