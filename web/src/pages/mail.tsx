import {
  Button,
  Callout,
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
import { KeyRound, Smartphone, TriangleExclamationPoint } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  codesList,
  mailAccountsList,
  mailMessagesGet,
  mailMessagesList,
  mailMessagesOpenLink,
  type Code,
  type MailAccount,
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
import { codeFor, remaining, senderName } from "./mail-model"
import { mailIcon, searchIcon, warnIcon } from "./mail-shared"
import { WalletParcelCard } from "./wallet-parcel"

type Tab = "mail" | "accounts"

function badgeOf(m: MailMessageSummary): ReactNode {
  if (!m.code && !m.lure && !m.junk) return undefined
  return (
    <>
      {m.junk && <Tag size="sm">{t("mailp.junk")}</Tag>}
      {m.lure && (
        <Tag size="sm" tone="danger">
          <TriangleExclamationPoint aria-hidden />
          {t("mailp.lure.title")}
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
}: {
  id: string
  accounts: readonly MailAccount[]
  codes: readonly Code[]
  now: number
}) {
  const q = useQuery(`mail:${id}`, () => mailMessagesGet({ id }))
  const m = q.data
  if (q.error && !m) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  if (!m)
    return <MessageView {...kitProps.messageView} subject="" from={{ address: "" }} time="" body="" state="loading" />
  const live = codeFor(codes, m.id)
  const source = t("inbox.mail.reader.code.detail", { sender: senderName(m) })
  const account = accounts.find((a) => a.id === m.account)
  const notice = (
    <div className="grid min-w-0 gap-2.5">
      <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs">
        {account && <Tag size="sm">{account.name}</Tag>}
        {m.junk && <Tag size="sm">{t("mailp.junk")}</Tag>}
      </div>
      {m.lure && (
        <Callout tone="danger" icon={warnIcon} title={t("mailp.lure.title")}>
          {t("mailp.lure.detail")}
        </Callout>
      )}
      {live ? (
        <LiveCode code={live} source={source} />
      ) : (
        m.code && <CodeCard {...kitProps.codeCard} code={m.code} source={source} onCopy={() => copy(m.code ?? "")} />
      )}
      {m.linkSite && <OpenLink id={m.id} site={m.linkSite} />}
      <WalletParcelCard messageId={m.id} />
    </div>
  )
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
    />
  )
}

export function MailTab({ accounts, codes }: { accounts: readonly MailAccount[]; codes: readonly Code[] }) {
  const now = useNow(60_000)
  const [q, setQ] = useState("")
  const [selected, setSelected] = useState<string>()
  const params = { q: q.trim() }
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
          <Reader key={selected} id={selected} accounts={accounts} codes={codes} now={now} />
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
  const settings = useSettings()
  const accounts = useQuery("mail:accounts", () => mailAccountsList(), 60_000)
  const codes = useQuery("codes", () => codesList(), 15_000)
  const items = accounts.data?.items ?? []
  const synced = items.filter((a) => a.enabled && !a.error).length
  const reload = () => {
    accounts.reload()
    codes.reload()
  }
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
  else if (tab === "mail") body = <MailTab accounts={items} codes={codes.data?.items ?? []} />
  else body = <AccountsTab accounts={items} settings={settings} onChanged={reload} />
  return (
    <PageShell
      section="mail"
      title={t("inbox.mail.title")}
      subtitle={t("mailp.subtitle")}
      tabs={tabs}
      status={t("mailp.status", { synced, total: items.length })}
    >
      {body}
    </PageShell>
  )
}
