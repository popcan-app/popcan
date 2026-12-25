import {
  Button,
  cn,
  Dialog,
  DialogContent,
  DnsStats,
  Empty,
  Field,
  Input,
  Meter,
  RadioGroup,
  RadioGroupItem,
  SegmentedControl,
  SegmentedControlItem,
  Skeleton,
  Switch,
  Tag,
  Textarea,
} from "@popcan/ui"
import { Plus } from "lucide-react"
import { useState, type ReactNode } from "react"
import { netDnsLog, netDnsStats, type DNSSettings, type Resolver } from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { H2, Line, Lines } from "../../lib/page-parts"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Dlg, DlgActions } from "../settings/quiet"
import {
  canSaveCustom,
  customRows,
  customServers,
  editAllow,
  listDescription,
  listsSummary,
  logDetail,
  MAX_ALLOW,
  MAX_CUSTOM,
  pagedDomains,
  parseAllowList,
  protocolScope,
  resolverAddress,
  resolverInUse,
  resolverName,
  resolverTags,
  serviceText,
  validServer,
  type LogNames,
} from "./dns-model"
import { errText } from "./errors"
import { ErrorNote, Failed } from "./parts"

export interface DnsViewProps {
  dns: DNSSettings
  resolvers: readonly Resolver[]
  names: LogNames
  onSave: (change: (current: DNSSettings) => DNSSettings) => void
  onAllow: (domain: string) => Promise<unknown>
}

const PAGE_SIZE = 10
const LOOK_MS = 30_000
const touch = "max-md:min-h-11"

function Today() {
  const stats = useQuery("net:dns-stats:1", () => netDnsStats({ page: 1, pageSize: PAGE_SIZE }), LOOK_MS)
  const s = stats.data
  if (!s)
    return stats.error ? <Failed error={stats.error} onRetry={stats.reload} /> : <Skeleton className="h-16 max-w-80" />
  const share = s.total > 0 ? s.blocked / s.total : 0
  return (
    <section aria-label={t("internetp.dns.today.meter")} className="grid min-w-0 gap-3">
      <div className="min-w-0">
        <p className="text-2xl font-medium tracking-tight tabular-nums">{s.blocked.toLocaleString(locale)}</p>
        <p className="text-sm text-muted-foreground">{t("internetp.dns.today.blocked", { total: s.total })}</p>
      </div>
      <Meter
        label={t("internetp.dns.today.meter")}
        value={s.blocked}
        max={Math.max(1, s.total)}
        valueText={share.toLocaleString(locale, { style: "percent", maximumFractionDigits: 0 })}
      />
    </section>
  )
}

function StatsDialog({ resolver, onClose }: { resolver: { name: string; address: string }; onClose: () => void }) {
  const [page, setPage] = useState(1)
  const stats = useQuery(`net:dns-stats:${page}`, () => netDnsStats({ page, pageSize: PAGE_SIZE }), LOOK_MS)
  const s = stats.data
  return (
    <Dlg title={t("internet.dns.stats.label")} onClose={onClose}>
      {stats.error && !s ? (
        <Failed error={stats.error} onRetry={stats.reload} />
      ) : (
        <DnsStats
          {...kitProps.dnsStats}
          title={t("internet.dns.stats.label")}
          total={s?.total ?? 0}
          blocked={s?.blocked ?? 0}
          averageMs={s && s.total > 0 ? s.averageMs : undefined}
          trend={s?.trend}
          resolverName={resolver.name}
          resolverAddress={resolver.address || undefined}
          domains={pagedDomains(s)}
          page={page}
          pageSize={PAGE_SIZE}
          onPageChange={setPage}
          state={s ? "ready" : "loading"}
        />
      )}
    </Dlg>
  )
}

function serverLabel(i: number): string {
  if (i === 0) return t("internet.dns.custom.primary")
  if (i === 1) return t("internet.dns.custom.secondary")
  return t("internetp.dns.custom.more", { number: i + 1 })
}

function ResolverText({ r }: { r: Resolver }): ReactNode {
  const tags = resolverTags(r)
  return (
    <span className="grid min-w-0 gap-1.5">
      <span className={cn("[overflow-wrap:anywhere]", r.servers.length > 0 && "font-mono")}>
        <bdi>{resolverAddress(r)}</bdi>
      </span>
      {r.id !== "default" && r.id !== "custom" && (
        <span className="flex min-w-0 flex-wrap gap-1">
          {tags.length === 0
            ? t("internet.dns.resolver.noFiltering")
            : tags.map((tag) => (
                <Tag key={tag.text} tone={tag.tone}>
                  {tag.text}
                </Tag>
              ))}
        </span>
      )}
    </span>
  )
}

type Service = Pick<DNSSettings, "resolver" | "custom" | "protocol" | "fallback">

function ServiceDialog({
  dns,
  resolvers,
  onClose,
  onSave,
}: {
  dns: DNSSettings
  resolvers: readonly Resolver[]
  onClose: () => void
  onSave: (next: Service) => void
}) {
  const [resolver, setResolver] = useState(dns.resolver)
  const [servers, setServers] = useState(() => customRows(dns.custom))
  const [protocol, setProtocol] = useState(dns.protocol)
  const [fallback, setFallback] = useState(dns.fallback)
  const [tried, setTried] = useState(false)
  const own = resolver === "custom"
  const scope = protocolScope({ resolver })
  const none = customServers(servers).length === 0
  const wrong = (server: string, at: number) => {
    if (!tried) return undefined
    if (server.trim() !== "") return validServer(server) ? undefined : t("internet.dns.custom.hint")
    return none && at === 0 ? t("internetp.dns.custom.missing") : undefined
  }
  const save = () => {
    setTried(true)
    if (own && !canSaveCustom(servers)) return
    onSave({ resolver, protocol, fallback, custom: canSaveCustom(servers) ? customServers(servers) : dns.custom })
    onClose()
  }
  return (
    <Dlg
      title={t("internet.dns.resolver.title")}
      description={t("internetp.dns.service.about")}
      onClose={onClose}
      footer={<DlgActions onCancel={onClose} label={t("common.action.save")} onDo={save} />}
    >
      <div className="grid min-w-0 gap-7">
        <RadioGroup
          variant="row"
          aria-label={t("internet.dns.resolver.label")}
          value={resolver}
          onValueChange={setResolver}
          className="max-md:[&_label]:min-h-12"
        >
          {resolvers.map((r) => (
            <RadioGroupItem key={r.id} value={r.id} label={resolverName(r)} description={<ResolverText r={r} />} />
          ))}
        </RadioGroup>
        {own && (
          <section className="grid min-w-0 gap-3">
            <h3 className="text-sm font-medium">{t("internet.dns.custom.title")}</h3>
            {servers.map((server, at) => (
              <Field
                key={serverLabel(at)}
                label={serverLabel(at)}
                description={at === 0 ? t("internet.dns.custom.hint") : undefined}
                error={wrong(server, at)}
              >
                <Input
                  dir="ltr"
                  className="font-mono max-md:min-h-11"
                  spellCheck={false}
                  autoCapitalize="none"
                  autoComplete="off"
                  maxLength={255}
                  value={server}
                  onChange={(e) => setServers(servers.map((s, i) => (i === at ? e.target.value : s)))}
                />
              </Field>
            ))}
            {servers.length < MAX_CUSTOM && (
              <Button className={cn("justify-self-start", touch)} onClick={() => setServers([...servers, ""])}>
                <Plus aria-hidden />
                {t("internet.dns.custom.add")}
              </Button>
            )}
          </section>
        )}
        {scope.applies ? (
          <section className="grid min-w-0 gap-3">
            <h3 className="text-sm font-medium">{t("internet.dns.encryption.title")}</h3>
            <SegmentedControl
              aria-label={t("internet.dns.encryption.title")}
              value={protocol}
              onValueChange={(v) => {
                if (v === "plain" || v === "doh" || v === "dot") setProtocol(v)
              }}
              className="justify-self-start max-md:[&_button]:min-h-11"
            >
              <SegmentedControlItem value="plain">{t("internet.dns.encryption.protocol.plain")}</SegmentedControlItem>
              <SegmentedControlItem value="doh">{t("internet.dns.encryption.protocol.https")}</SegmentedControlItem>
              <SegmentedControlItem value="dot">{t("internet.dns.encryption.protocol.tls")}</SegmentedControlItem>
            </SegmentedControl>
            {protocol !== "plain" && (
              <SwitchLine
                label={t("internet.dns.encryption.fallback.label")}
                text={t("internet.dns.encryption.fallback.description")}
                checked={fallback}
                onChange={setFallback}
              />
            )}
          </section>
        ) : (
          <p className="min-w-0 text-sm text-muted-foreground">{scope.note}</p>
        )}
      </div>
    </Dlg>
  )
}

function SwitchLine({
  label,
  text,
  failed,
  checked,
  onChange,
}: {
  label: string
  text: string
  failed?: boolean
  checked: boolean
  onChange: (on: boolean) => void
}) {
  return (
    <label className="flex min-h-14 min-w-0 items-center justify-between gap-4 py-2 text-sm">
      <span className="grid min-w-0 gap-0.5">
        <span className="font-medium">{label}</span>
        <span className={cn("text-xs [overflow-wrap:anywhere]", failed ? "text-warn" : "text-muted-foreground")}>
          {text}
        </span>
      </span>
      <Switch aria-label={label} checked={checked} onCheckedChange={onChange} />
    </label>
  )
}

function AllowDialog({
  allow,
  onClose,
  onSave,
}: {
  allow: readonly string[]
  onClose: () => void
  onSave: (opened: readonly string[], edited: readonly string[]) => void
}) {
  const [opened] = useState(allow)
  const [text, setText] = useState(allow.join("\n"))
  const parsed = parseAllowList(text)
  const problem =
    parsed.invalid.length > 0
      ? t("internetp.dns.allow.invalid", { domain: parsed.invalid[0] ?? "" })
      : parsed.over > 0
        ? t("internetp.dns.allow.tooMany", { count: parsed.over, max: MAX_ALLOW })
        : undefined
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("internet.dns.blocking.allow.label")}
        description={t("internet.dns.blocking.allow.description")}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (problem) return
            onSave(opened, parsed.domains)
            onClose()
          }}
        >
          <Field label={t("internetp.dns.allow.field")} description={t("internetp.dns.allow.hint")} error={problem}>
            <Textarea
              value={text}
              rows={8}
              dir="ltr"
              spellCheck={false}
              className="font-mono"
              maxLength={128_000}
              onChange={(e) => setText(e.currentTarget.value)}
            />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" className={touch} onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="neutral" className={touch} disabled={problem !== undefined}>
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function LogDialog({
  names,
  allowed,
  error,
  onClose,
  onAllow,
}: {
  names: LogNames
  allowed: readonly string[]
  error: string | undefined
  onClose: () => void
  onAllow: (domain: string) => void
}) {
  const [blocked, setBlocked] = useState(false)
  const log = useQuery(
    `net:dns-log:full:${blocked}`,
    () => netDnsLog({ blocked: blocked || undefined, limit: 200 }),
    10_000,
  )
  const list = log.data
  return (
    <Dlg title={t("internetp.dns.log.title")} description={t("internetp.dns.log.description")} onClose={onClose}>
      <label className="flex min-h-11 items-center justify-between gap-3 text-sm">
        {t("internetp.dns.log.blockedOnly")}
        <Switch checked={blocked} onCheckedChange={setBlocked} aria-label={t("internetp.dns.log.blockedOnly")} />
      </label>
      <ErrorNote text={error} />
      {log.error ? <Failed error={log.error} onRetry={log.reload} /> : null}
      {!list ? (
        log.error ? null : (
          <Skeleton className="h-40" />
        )
      ) : list.length === 0 ? (
        <Empty title={t("internetp.dns.log.empty")} />
      ) : (
        <Lines>
          {list.map((q) => {
            const d = logDetail(q, names)
            const free = allowed.includes(q.name.toLowerCase())
            const state = q.blocked && t(free ? "internetp.dns.log.allowed" : "internetp.dns.log.blocked")
            return (
              <Line
                key={q.id}
                title={<bdi className="font-mono">{q.name}</bdi>}
                text={[d.app, d.time, state].filter(Boolean).join(", ")}
                end={
                  q.blocked && !free ? (
                    <Button
                      variant="ghost"
                      className={cn("bg-hover", touch)}
                      aria-label={t("internetp.dns.log.allow", { domain: q.name })}
                      onClick={() => onAllow(q.name)}
                    >
                      {t("common.action.allow")}
                    </Button>
                  ) : undefined
                }
              />
            )
          })}
        </Lines>
      )}
    </Dlg>
  )
}

const BLOCKS = ["ads", "malware", "adult"] as const

type Over = "allow" | "log" | "today" | "service"

export function DnsView({ dns, resolvers, names, onSave, onAllow }: DnsViewProps) {
  const now = useNow(60_000)
  const [over, setOver] = useState<Over>()
  const [error, setError] = useState<string>()
  const lists = listsSummary(dns.lists)
  const inUse = resolverInUse(dns, resolvers)
  const open = (next: Over | undefined) => {
    setError(undefined)
    setOver(next)
  }
  const close = () => open(undefined)
  const allow = (domain: string) => {
    setError(undefined)
    onAllow(domain).catch((e: unknown) => setError(errText(e)))
  }
  return (
    <div className="grid min-w-0 gap-8">
      <Today />
      <section className="min-w-0">
        <H2>{t("internet.dns.blocking.title")}</H2>
        <Lines className="mt-1.5">
          {BLOCKS.map((id) => {
            const list = dns.lists.find((l) => l.id === id)
            return (
              <li key={id}>
                <SwitchLine
                  label={t(`internet.dns.blocking.${id}.label`)}
                  text={listDescription(list, now)}
                  failed={list?.enabled === true && Boolean(list.error)}
                  checked={dns.blocks[id]}
                  onChange={(on) => onSave((cur) => ({ ...cur, blocks: { ...cur.blocks, [id]: on } }))}
                />
              </li>
            )
          })}
          <li>
            <SwitchLine
              label={t("internetp.dns.all.label")}
              text={t("internetp.dns.all.description")}
              checked={dns.all}
              onChange={(all) => onSave((cur) => ({ ...cur, all }))}
            />
          </li>
          <Line
            title={t("internet.dns.blocking.allow.label")}
            text={t("internet.dns.blocking.allow.description")}
            end={<span className="text-muted-foreground">{dns.allow.length.toLocaleString(locale)}</span>}
            onOpen={() => open("allow")}
          />
          <Line title={t("internetp.dns.log.title")} text={t("internetp.dns.log.about")} onOpen={() => open("log")} />
          <Line
            title={t("internet.dns.stats.label")}
            text={t("internetp.dns.today.more")}
            onOpen={() => open("today")}
          />
        </Lines>
        {lists.lists > 0 && (
          <p className="mt-2 text-xs text-muted-foreground tabular-nums">
            {t("internet.dns.blocking.lists.summary", lists)}
          </p>
        )}
      </section>
      <section className="min-w-0">
        <H2>{t("internet.dns.resolver.title")}</H2>
        <Lines className="mt-1.5">
          <Line title={inUse.name} text={serviceText(dns)} onOpen={() => open("service")} />
        </Lines>
      </section>
      {over === "allow" && (
        <AllowDialog
          allow={dns.allow}
          onClose={close}
          onSave={(opened, edited) => onSave((cur) => ({ ...cur, allow: editAllow(cur.allow, opened, edited) }))}
        />
      )}
      {over === "log" && <LogDialog names={names} allowed={dns.allow} error={error} onClose={close} onAllow={allow} />}
      {over === "today" && <StatsDialog resolver={inUse} onClose={close} />}
      {over === "service" && (
        <ServiceDialog
          dns={dns}
          resolvers={resolvers}
          onClose={close}
          onSave={(next) => onSave((cur) => ({ ...cur, ...next }))}
        />
      )}
    </div>
  )
}
