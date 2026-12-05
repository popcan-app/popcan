import {
  Button,
  Dialog,
  DialogContent,
  DnsStats,
  Empty,
  Field,
  Input,
  RadioGroup,
  RadioGroupItem,
  SegmentedControl,
  SegmentedControlItem,
  SettingsAction,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  Sheet,
  SheetContent,
  Switch,
  Tag,
  Textarea,
} from "@popcan/ui"
import { Plus, Shield, ShieldAlert, ShieldOff, X } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  netDnsAllow,
  netDnsLog,
  netDnsStats,
  type DNSLogEntry,
  type DNSSettings,
  type Device,
  type Resolver,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import {
  canSaveCustom,
  customRows,
  customServers,
  listDescription,
  listsSummary,
  logDetail,
  MAX_CUSTOM,
  pagedDomains,
  parseAllowList,
  resolverAddress,
  resolverName,
  resolverTags,
  validServer,
  withDeviceResolver,
  type LogNames,
} from "./dns-model"
import { errText, ErrorNote, heading } from "./parts"

export interface DnsViewProps {
  dns: DNSSettings
  resolvers: readonly Resolver[]
  devices: readonly Device[]
  names: LogNames
  onSave: (next: DNSSettings) => void
  onSaved: (next: DNSSettings) => void
}

const PAGE_SIZE = 10
const shieldIcon = <Shield />
const malwareIcon = <ShieldAlert />
const adultIcon = <ShieldOff />
const blockedIcon = <X />

function ResolverTags({ r }: { r: Resolver }): ReactNode {
  const tags = resolverTags(r)
  if (tags.length === 0) return <span className="text-muted-foreground">{t("internet.dns.resolver.noFiltering")}</span>
  return tags.map((tag) => (
    <Tag key={tag.text} tone={tag.tone}>
      {tag.text}
    </Tag>
  ))
}

function Stats({ device }: { device: string }) {
  const [page, setPage] = useState(1)
  const stats = useQuery(
    `net:dns-stats:${device}:${page}`,
    () => netDnsStats({ device: device || undefined, page, pageSize: PAGE_SIZE }),
    30_000,
  )
  const s = stats.data
  return (
    <DnsStats
      {...kitProps.dnsStats}
      title={t("internet.dns.stats.label")}
      total={s?.total ?? 0}
      blocked={s?.blocked ?? 0}
      averageMs={s && s.total > 0 ? s.averageMs : undefined}
      trend={s?.trend}
      resolverName={s?.resolverName ?? ""}
      resolverAddress={s?.resolverAddress || undefined}
      domains={pagedDomains(s)}
      page={page}
      pageSize={PAGE_SIZE}
      onPageChange={setPage}
      state={stats.error && !s ? "error" : !s ? "loading" : "ready"}
      error={stats.error ? errText(stats.error) : undefined}
      onRetry={stats.reload}
    />
  )
}

function serverLabel(i: number): string {
  if (i === 0) return t("internet.dns.custom.primary")
  if (i === 1) return t("internet.dns.custom.secondary")
  return t("internetp.dns.custom.more", { number: i + 1 })
}

function CustomServers({ custom, onSave }: { custom: readonly string[]; onSave: (servers: string[]) => void }) {
  const [rows, setRows] = useState(() => customRows(custom).map((value, key) => ({ key, value, touched: false })))
  const commit = (key: number) => {
    const next = rows.map((r) => (r.key === key ? { ...r, touched: true } : r))
    setRows(next)
    const values = next.map((r) => r.value)
    const list = customServers(values)
    if (canSaveCustom(values) && list.join(",") !== custom.join(",")) onSave(list)
  }
  return (
    <SettingsGroup title={t("internet.dns.custom.title")}>
      {rows.map((row, i) => {
        const bad = row.touched && row.value.trim() !== "" && !validServer(row.value)
        return (
          <SettingsRow
            key={row.key}
            label={serverLabel(i)}
            description={bad ? t("internet.dns.custom.hint") : undefined}
          >
            <Input
              value={row.value}
              aria-label={t("internet.dns.custom.serverLabel", { label: serverLabel(i) })}
              aria-invalid={bad || undefined}
              dir="ltr"
              spellCheck={false}
              autoComplete="off"
              maxLength={255}
              className="w-56 max-w-full font-mono"
              onChange={(e) => {
                const value = e.currentTarget.value
                setRows((r) => r.map((x) => (x.key === row.key ? { ...x, value } : x)))
              }}
              onBlur={() => commit(row.key)}
            />
          </SettingsRow>
        )
      })}
      <SettingsAction hint={t("internet.dns.custom.hint")}>
        <Button
          size="sm"
          disabled={rows.length >= MAX_CUSTOM}
          onClick={() =>
            setRows((r) =>
              r.length >= MAX_CUSTOM
                ? r
                : [...r, { key: r.reduce((n, x) => Math.max(n, x.key + 1), 0), value: "", touched: false }],
            )
          }
        >
          <Plus aria-hidden />
          {t("internet.dns.custom.add")}
        </Button>
      </SettingsAction>
    </SettingsGroup>
  )
}

function AllowDialog({
  allow,
  onClose,
  onSave,
}: {
  allow: readonly string[]
  onClose: () => void
  onSave: (allow: string[]) => void
}) {
  const [text, setText] = useState(allow.join("\n"))
  const parsed = parseAllowList(text)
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
            if (parsed.invalid.length > 0) return
            onSave(parsed.domains)
            onClose()
          }}
        >
          <Field
            label={t("internetp.dns.allow.field")}
            description={t("internetp.dns.allow.hint")}
            error={
              parsed.invalid.length > 0
                ? t("internetp.dns.allow.invalid", { domain: parsed.invalid[0] ?? "" })
                : undefined
            }
          >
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
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={parsed.invalid.length > 0}>
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function LogRows({
  entries,
  names,
  onAllow,
}: {
  entries: readonly DNSLogEntry[]
  names: LogNames
  onAllow: (domain: string) => void
}) {
  return entries.map((q) => {
    const d = logDetail(q, names)
    return (
      <SettingsRow
        key={q.id}
        icon={q.blocked ? blockedIcon : undefined}
        iconTone={q.blocked ? "danger" : undefined}
        label={<bdi className="font-mono">{q.name}</bdi>}
        description={
          <>
            <bdi>{d.app}</bdi> · <bdi>{d.device}</bdi> · <span className="tabular-nums">{d.time}</span>
          </>
        }
      >
        {q.blocked ? (
          <Button size="sm" variant="flat" onClick={() => onAllow(q.name)}>
            {t("common.action.allow")}
          </Button>
        ) : null}
      </SettingsRow>
    )
  })
}

function FullLog({ names, onClose, onAllow }: { names: LogNames; onClose: () => void; onAllow: (d: string) => void }) {
  const [blocked, setBlocked] = useState(false)
  const log = useQuery(
    `net:dns-log:full:${blocked}`,
    () => netDnsLog({ blocked: blocked || undefined, limit: 200 }),
    10_000,
  )
  const list = log.data ?? []
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        {...kitProps.sheetContent}
        title={t("internetp.dns.log.title")}
        description={t("internetp.dns.log.description")}
      >
        <div className="grid min-w-0 gap-3">
          <label className="flex items-center justify-between gap-2 text-sm">
            {t("internetp.dns.log.blockedOnly")}
            <Switch checked={blocked} onCheckedChange={setBlocked} aria-label={t("internetp.dns.log.blockedOnly")} />
          </label>
          <ErrorNote text={log.error ? errText(log.error) : undefined} />
          {list.length === 0 && !log.loading ? (
            <Empty title={t("internetp.dns.log.empty")} />
          ) : (
            <SettingsGroup>
              <LogRows entries={list} names={names} onAllow={onAllow} />
            </SettingsGroup>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}

export function DnsView({ dns, resolvers, devices, names, onSave, onSaved }: DnsViewProps) {
  const now = useNow(60_000)
  const [picked, setPicked] = useState<string>()
  const [allowOpen, setAllowOpen] = useState(false)
  const [logOpen, setLogOpen] = useState(false)
  const [error, setError] = useState<string>()
  const recent = useQuery("net:dns-log:recent", () => netDnsLog({ blocked: true, limit: 5 }), 30_000)
  const resolver = picked ?? dns.resolver
  const lists = listsSummary(dns.lists)
  const list = (id: string) => dns.lists.find((l) => l.id === id)
  const save = (patch: Partial<DNSSettings>) => onSave({ ...dns, ...patch })
  const allow = (domain: string) => {
    setError(undefined)
    netDnsAllow({ domain })
      .then((next) => {
        onSaved(next)
        recent.reload()
      })
      .catch((e: unknown) => setError(errText(e)))
  }
  const pick = (id: string) => {
    if (id === "custom" && dns.custom.length === 0) {
      setPicked(id)
      return
    }
    setPicked(undefined)
    save({ resolver: id })
  }
  const deviceOptions = [
    { value: "default", label: t("internet.dns.perDevice.sameAsAbove") },
    ...resolvers
      .filter((r) => r.id !== "default" && r.id !== "custom")
      .map((r) => ({ value: r.id, label: resolverName(r) })),
  ]
  const fullLog = (
    <Button size="sm" variant="ghost" onClick={() => setLogOpen(true)}>
      {t("internet.dns.recent.fullLog")}
    </Button>
  )
  return (
    <>
      <Stats device="" />
      <ErrorNote text={error} />
      <section className="grid min-w-0 gap-1.5">
        <h2 className={heading}>{t("internet.dns.resolver.title")}</h2>
        <RadioGroup variant="card" aria-label={t("internet.dns.resolver.label")} value={resolver} onValueChange={pick}>
          {resolvers.map((r) => (
            <RadioGroupItem
              key={r.id}
              value={r.id}
              label={resolverName(r)}
              description={
                <span className="font-mono" dir="ltr" title={resolverAddress(r)}>
                  {resolverAddress(r)}
                </span>
              }
              meta={<ResolverTags r={r} />}
            />
          ))}
        </RadioGroup>
      </section>
      {resolver === "custom" ? (
        <CustomServers
          key={dns.custom.join(",")}
          custom={dns.custom}
          onSave={(custom) => {
            setPicked(undefined)
            save({ custom, resolver: "custom" })
          }}
        />
      ) : null}
      <SettingsGroup title={t("internet.dns.encryption.title")}>
        <SettingsRow
          label={t("internet.dns.encryption.protocol.label")}
          description={t("internet.dns.encryption.protocol.description")}
        >
          <SegmentedControl
            aria-label={t("internet.dns.encryption.protocol.ariaLabel")}
            value={dns.protocol}
            onValueChange={(v) => {
              if (v === "plain" || v === "doh" || v === "dot") save({ protocol: v })
            }}
          >
            <SegmentedControlItem value="plain">{t("internet.dns.encryption.protocol.plain")}</SegmentedControlItem>
            <SegmentedControlItem value="doh">{t("internet.dns.encryption.protocol.https")}</SegmentedControlItem>
            <SegmentedControlItem value="dot">{t("internet.dns.encryption.protocol.tls")}</SegmentedControlItem>
          </SegmentedControl>
        </SettingsRow>
        <SettingsRow
          label={t("internet.dns.encryption.fallback.label")}
          description={t("internet.dns.encryption.fallback.description")}
        >
          <Switch
            aria-label={t("internet.dns.encryption.fallback.label")}
            checked={dns.fallback}
            onCheckedChange={(fallback) => save({ fallback })}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("internet.dns.blocking.title")}>
        <SettingsRow
          label={t("internet.dns.blocking.lists.label")}
          description={t("internet.dns.blocking.lists.description")}
        >
          <span className="text-sm text-muted-foreground tabular-nums">
            {t("internet.dns.blocking.lists.summary", lists)}
          </span>
        </SettingsRow>
        <SettingsRow
          icon={shieldIcon}
          iconTone="agent"
          label={t("internet.dns.blocking.ads.label")}
          description={listDescription(list("ads"), now)}
        >
          <Switch
            aria-label={t("internet.dns.blocking.ads.label")}
            checked={dns.blocks.ads}
            onCheckedChange={(ads) => save({ blocks: { ...dns.blocks, ads } })}
          />
        </SettingsRow>
        <SettingsRow
          icon={malwareIcon}
          iconTone="danger"
          label={t("internet.dns.blocking.malware.label")}
          description={listDescription(list("malware"), now)}
        >
          <Switch
            aria-label={t("internet.dns.blocking.malware.label")}
            checked={dns.blocks.malware}
            onCheckedChange={(malware) => save({ blocks: { ...dns.blocks, malware } })}
          />
        </SettingsRow>
        <SettingsRow
          icon={adultIcon}
          label={t("internet.dns.blocking.adult.label")}
          description={listDescription(list("adult"), now)}
        >
          <Switch
            aria-label={t("internet.dns.blocking.adult.label")}
            checked={dns.blocks.adult}
            onCheckedChange={(adult) => save({ blocks: { ...dns.blocks, adult } })}
          />
        </SettingsRow>
        <SettingsRow label={t("internetp.dns.all.label")} description={t("internetp.dns.all.description")}>
          <Switch
            aria-label={t("internetp.dns.all.label")}
            checked={dns.all}
            onCheckedChange={(all) => save({ all })}
          />
        </SettingsRow>
        <SettingsRow
          label={t("internet.dns.blocking.allow.label")}
          description={t("internet.dns.blocking.allow.description")}
        >
          <span className="text-sm text-muted-foreground tabular-nums">
            {t("internet.dns.blocking.allow.count", { count: dns.allow.length })}
          </span>
          <Button size="sm" onClick={() => setAllowOpen(true)}>
            {t("common.action.edit")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      {devices.length > 0 ? (
        <SettingsGroup title={t("internet.dns.perDevice.title")}>
          {devices.map((d) => (
            <SettingsRow key={d.id} label={<bdi>{d.name}</bdi>}>
              <SettingsSelect
                label={t("internet.dns.perDevice.label", { name: d.name })}
                value={dns.devices[d.id] ?? "default"}
                options={deviceOptions}
                onValueChange={(r) => save({ devices: withDeviceResolver(dns.devices, d.id, r) })}
              />
            </SettingsRow>
          ))}
        </SettingsGroup>
      ) : null}
      <SettingsGroup title={t("internet.dns.recent.title")} action={fullLog}>
        {(recent.data ?? []).length === 0 ? (
          <div className="px-3 py-2.5 text-xs text-muted-foreground">
            {recent.error ? errText(recent.error) : t("internetp.dns.recent.empty")}
          </div>
        ) : (
          <LogRows entries={recent.data ?? []} names={names} onAllow={allow} />
        )}
      </SettingsGroup>
      {allowOpen ? (
        <AllowDialog allow={dns.allow} onClose={() => setAllowOpen(false)} onSave={(a) => save({ allow: a })} />
      ) : null}
      {logOpen ? <FullLog names={names} onClose={() => setLogOpen(false)} onAllow={allow} /> : null}
    </>
  )
}
