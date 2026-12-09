import {
  Button,
  Dialog,
  DialogContent,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Field,
  Panel,
  SettingsGroup,
  SettingsNote,
  SettingsRow,
  SpendBreakdown,
  StorageCleanup,
  Tag,
  Textarea,
  type CleanupStatus,
} from "@popcan/ui"
import { ChevronRight, Download, Eye, Globe, HardDrive, History, Shield, Trash2 } from "lucide-react"
import { useState } from "react"
import {
  auditList,
  cleanupPlan,
  cleanupRun,
  serversList,
  serversRemove,
  storageUsage,
  tokensList,
  type AuditEntry,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { download } from "../lib/download"
import { bytes, dateTime } from "../lib/format"
import { navigate } from "../lib/router"
import type { Settings } from "../lib/settings"
import { useQuery } from "../lib/use-query"
import { Choice, Mono, Muted, TextSetting, Toggle, type Guarded } from "./settings-parts"
import { InboxSettings } from "./inbox-settings"
import { LinkIdentity } from "./settings-link-id"
import { actorOf, cleanable, cleanupKind, parseHosts, storageParts, usedPercent } from "./settings-model"

const days = (list: readonly number[]) => list.map((d) => [String(d), t("settings.option.days", { count: d })] as const)

export function Nodes() {
  const servers = useQuery("settings-servers", () => serversList())
  const [removing, setRemoving] = useState<{ id: string; name: string } | null>(null)
  const list = servers.data?.servers ?? []
  return (
    <>
      <SettingsGroup title={t("settings.nodes.connected.title")}>
        <SettingsRow
          icon={<HardDrive />}
          iconTone="primary"
          label={t("settings.panel.nodes.thisServer")}
          description={<Mono>{servers.data?.id ?? ""}</Mono>}
        >
          <Tag size="sm">{t("settings.nodes.primary")}</Tag>
        </SettingsRow>
        {list.map((sv) => (
          <SettingsRow
            key={sv.id}
            icon={<HardDrive />}
            iconTone="primary"
            label={<bdi className="truncate">{sv.name}</bdi>}
            description={
              <span className="inline-flex min-w-0 flex-wrap items-center gap-1">
                <Tag size="sm">{sv.role === "main" ? t("settings.nodes.primary") : t("settings.nodes.node")}</Tag>
                <Mono>{sv.short}</Mono>
              </span>
            }
          >
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size="sm" variant="flat" aria-label={t("settings.nodes.manageAria", { name: sv.name })}>
                  {t("common.action.manage")}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem tone="danger" onSelect={() => setRemoving({ id: sv.id, name: sv.name })}>
                  <Trash2 aria-hidden />
                  {t("common.action.remove")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </SettingsRow>
        ))}
        {servers.data && list.length === 0 ? <SettingsRow label={t("settings.panel.nodes.none")} /> : null}
      </SettingsGroup>
      <SettingsGroup title={t("settings.nodes.trust.title")}>
        <SettingsRow label={t("settings.nodes.signing.label")} description={t("settings.nodes.signing.description")}>
          <Tag tone="ok">{t("settings.nodes.signing.on")}</Tag>
        </SettingsRow>
      </SettingsGroup>
      <Dialog open={removing !== null} onOpenChange={(o) => !o && setRemoving(null)}>
        <DialogContent {...kitProps.dialogContent} title={t("common.action.remove")}>
          <p className="text-sm text-muted-foreground">
            {t("settings.panel.nodes.removeQuestion", { name: removing?.name ?? "" })}
          </p>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setRemoving(null)}>{t("common.action.cancel")}</Button>
            <Button
              variant="danger"
              onClick={() => {
                const r = removing
                setRemoving(null)
                if (r) void serversRemove({ id: r.id }).then(servers.reload)
              }}
            >
              {t("common.action.remove")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}

function EgressDialog({ s, open, onOpenChange }: { s: Settings; open: boolean; onOpenChange: (o: boolean) => void }) {
  const [allow, setAllow] = useState(() => parseHosts(s.get("agent.httpAllow")).hosts.join("\n"))
  const [deny, setDeny] = useState(() => parseHosts(s.get("agent.httpDeny")).hosts.join("\n"))
  const a = parseHosts(allow)
  const d = parseHosts(deny)
  const invalid = [...a.invalid, ...d.invalid]
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("settings.network.egress.allow.label")}>
        <p className="text-sm text-muted-foreground">{t("settings.panel.egress.help")}</p>
        <Field label={t("settings.panel.egress.allow")}>
          <Textarea
            dir="ltr"
            rows={5}
            value={allow}
            onChange={(e) => setAllow(e.currentTarget.value)}
            spellCheck={false}
          />
        </Field>
        <Field label={t("settings.panel.egress.deny")}>
          <Textarea
            dir="ltr"
            rows={3}
            value={deny}
            onChange={(e) => setDeny(e.currentTarget.value)}
            spellCheck={false}
          />
        </Field>
        {invalid.length > 0 ? (
          <p role="alert" className="text-sm text-danger [overflow-wrap:anywhere]">
            {t("settings.panel.egress.invalid", { hosts: invalid.slice(0, 5).join(", ") })}
          </p>
        ) : null}
        <div className="flex justify-end gap-2">
          <Button onClick={() => onOpenChange(false)}>{t("common.action.cancel")}</Button>
          <Button
            variant="primary"
            disabled={invalid.length > 0}
            onClick={() =>
              void Promise.all([
                s.put("agent.httpAllow", a.hosts.join(",")),
                s.put("agent.httpDeny", d.hosts.join(",")),
              ]).then(() => onOpenChange(false))
            }
          >
            {t("common.action.save")}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

export function Network({ s }: { s: Settings }) {
  const [editing, setEditing] = useState(false)
  const hosts = parseHosts(s.get("agent.httpAllow")).hosts
  return (
    <>
      <SettingsGroup title={t("settings.network.address.title")}>
        <SettingsRow
          label={t("settings.network.publicAddress.label")}
          description={t("settings.network.publicAddress.description")}
        >
          <TextSetting
            s={s}
            k="server.origin"
            label={t("settings.network.publicAddress.label")}
            placeholder="https://popcan.example.com"
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.network.traffic.title")}>
        <SettingsRow label={t("settings.network.routing.label")} description={t("settings.panel.network.routing")}>
          <Button size="sm" onClick={() => navigate("/internet")}>
            {t("settings.network.routing.open")}
            <ChevronRight aria-hidden className="rtl:-scale-x-100" />
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.network.egress.title")}>
        <SettingsRow
          label={t("settings.network.egress.reach.label")}
          description={t("settings.network.egress.reach.description")}
        >
          <Muted>
            {hosts.includes("*")
              ? t("settings.panel.egress.any")
              : t("settings.panel.egress.hosts", { count: hosts.length })}
          </Muted>
        </SettingsRow>
        <SettingsRow label={t("settings.network.egress.allow.label")}>
          <Button size="sm" disabled={!s.ready} onClick={() => setEditing(true)}>
            {t("settings.network.egress.allow.edit")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      {editing ? <EgressDialog s={s} open={editing} onOpenChange={setEditing} /> : null}
    </>
  )
}

export function Notify({ s }: { s: Settings }) {
  return (
    <>
      <SettingsNote icon={<Shield />}>{t("settings.panel.notify.note")}</SettingsNote>
      <SettingsGroup title={t("settings.notify.reaches.title")}>
        <SettingsRow label={t("settings.notify.apps.label")}>
          <Choice
            s={s}
            k="notify.apps"
            label={t("settings.notify.apps.aria")}
            options={[
              ["inbox", t("settings.option.inboxOnly")],
              ["off", t("settings.option.off")],
            ]}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.notify.failed.label")}>
          <Choice
            s={s}
            k="notify.failed"
            label={t("settings.notify.failed.label")}
            options={[
              ["inbox", t("settings.option.inboxOnly")],
              ["digest", t("settings.notify.failed.dailyDigest")],
            ]}
          />
        </SettingsRow>
      </SettingsGroup>
      <InboxSettings />
    </>
  )
}

function StorageBar() {
  const usage = useQuery("settings-storage", () => storageUsage())
  const u = usage.data
  if (!u) return null
  const parts = storageParts(u.parts)
  const total = parts.reduce((sum, p) => sum + p.bytes, 0)
  return (
    <Panel padding="lg">
      <SpendBreakdown
        {...kitProps.spendBreakdown}
        items={parts.map((p) => ({
          id: p.id,
          label: t(`settings.panel.storage.part.${p.id}`),
          value: p.bytes,
          tone: p.tone,
        }))}
        label={t("settings.panel.storage.chart")}
        format={bytes}
        capacity={u.diskTotal > 0 ? total + u.diskFree : undefined}
        legend="inline"
        showShares={false}
        summary={
          <p className="flex min-w-0 flex-wrap items-baseline gap-x-2">
            <b className="text-2xl font-semibold tracking-tight tabular-nums">{bytes(total)}</b>
            <span className="min-w-0 text-sm text-muted-foreground tabular-nums">
              {t("settings.panel.storage.disk", {
                free: bytes(u.diskFree),
                used: usedPercent(u.diskTotal, u.diskFree),
              })}
            </span>
          </p>
        }
      />
    </Panel>
  )
}

function Cleanup() {
  const plan = useQuery("settings-cleanup", () => cleanupPlan())
  const [status, setStatus] = useState<CleanupStatus>("idle")
  const [freed, setFreed] = useState(0)
  const items = cleanable(plan.data ?? [])
  const total = items.reduce((sum, it) => sum + it.bytes, 0)
  return (
    <StorageCleanup
      {...kitProps.storageCleanup}
      items={items.map((it) => ({
        id: it.id,
        label: t(`settings.panel.cleanup.${it.id}.label`),
        description: t(`settings.panel.cleanup.${it.id}.description`, {
          count: it.count,
          days: it.days ?? 0,
          keep: it.keep ?? 0,
        }),
        bytes: it.bytes,
        kind: cleanupKind(it.kind),
      }))}
      framed={false}
      loading={plan.loading && !plan.data}
      description={t("settings.panel.cleanup.about", { size: bytes(total) })}
      className="px-3 py-2.5"
      formatSize={bytes}
      status={status}
      freedBytes={freed}
      error={status === "error" ? t("app.error") : undefined}
      onCleanUp={(ids) => {
        setStatus("running")
        cleanupRun({ items: ids })
          .then((r) => {
            setFreed(r.freed)
            setStatus("done")
            plan.reload()
          })
          .catch(() => setStatus("error"))
      }}
    />
  )
}

export function Storage({ s }: { s: Settings }) {
  return (
    <>
      <StorageBar />
      <SettingsGroup title={t("settings.storage.keep.title")}>
        <SettingsRow label={t("settings.storage.sessionRecordings.label")}>
          <Choice
            s={s}
            k="retention.recordingsDays"
            label={t("settings.storage.sessionRecordings.label")}
            options={[...days([3, 14, 30]), ["0", t("settings.option.forever")]]}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.storage.logcat.label")}>
          <Choice
            s={s}
            k="retention.logcatDays"
            label={t("settings.storage.logcat.label")}
            options={days([1, 7, 30])}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.storage.skillArtifacts.label")}
          description={t("settings.storage.skillArtifacts.description")}
        >
          <Choice
            s={s}
            k="retention.artifactRuns"
            label={t("settings.storage.skillArtifacts.label")}
            options={[5, 20, 100].map((n) => [String(n), t("settings.option.runs", { count: n })] as const)}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.storage.runHistory.label")}>
          <Choice
            s={s}
            k="retention.runDays"
            label={t("settings.storage.runHistory.label")}
            options={[...days([30, 90]), ["365", t("settings.option.year", { count: 1 })]]}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.storage.cleanup.title")}>
        <SettingsRow
          label={t("settings.storage.threshold.label")}
          description={t("settings.storage.threshold.description")}
        >
          <Choice
            s={s}
            k="retention.diskPercent"
            label={t("settings.storage.threshold.aria")}
            options={["75", "85", "95"].map((p) => [p, `${p}%`] as const)}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.storage.free.label")}>
        <Cleanup />
      </SettingsGroup>
    </>
  )
}

function AuditDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const tokens = useQuery("settings-tokens", () => tokensList())
  const [before, setBefore] = useState(0)
  const page = useQuery(`settings-audit-${before}`, () => auditList({ before, limit: 50 }))
  const [seen, setSeen] = useState<AuditEntry[]>([])
  const shown = [...seen, ...(page.data?.entries ?? [])]
  const last = page.data?.entries.at(-1)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("settings.privacy.audit.title")}>
        <ul className="grid max-h-[60dvh] min-w-0 gap-1 overflow-y-auto">
          {shown.map((e) => {
            const who = actorOf(e.actor, tokens.data ?? [])
            return (
              <li key={e.id} className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-baseline gap-2 text-sm">
                <span className="text-xs text-muted-foreground tabular-nums">{dateTime(e.at)}</span>
                <span className="min-w-0 truncate">
                  <bdi>{who.kind === "owner" ? t("settings.panel.audit.you") : who.name}</bdi> · <Mono>{e.action}</Mono>
                  {e.target ? (
                    <>
                      {" "}
                      <Mono>{e.target}</Mono>
                    </>
                  ) : null}
                </span>
                <Tag size="sm" tone={(e.status ?? 0) >= 400 ? "danger" : "ok"} className="tabular-nums">
                  {e.status ?? ""}
                </Tag>
              </li>
            )
          })}
          {page.data && shown.length === 0 ? (
            <li className="text-sm text-muted-foreground">{t("settings.panel.audit.empty")}</li>
          ) : null}
        </ul>
        <div className="flex justify-end gap-2">
          {last && page.data && page.data.entries.length === 50 ? (
            <Button
              onClick={() => {
                setSeen(shown)
                setBefore(last.id)
              }}
            >
              {t("settings.panel.audit.more")}
            </Button>
          ) : null}
          <Button onClick={() => onOpenChange(false)}>{t("common.action.close")}</Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

export function Privacy({ s, guarded }: { s: Settings; guarded: Guarded }) {
  const summary = useQuery("settings-audit-summary", () => auditList({ limit: 1 }))
  const [open, setOpen] = useState(false)
  return (
    <>
      <SettingsNote icon={<Shield />}>{t("settings.privacy.note")}</SettingsNote>
      <SettingsGroup title={t("settings.privacy.audit.title")}>
        <SettingsRow
          icon={<History />}
          iconTone="agent"
          label={t("settings.privacy.audit.label")}
          description={
            summary.data ? (
              <span className="tabular-nums">
                {t("settings.privacy.audit.description", {
                  count: summary.data.total,
                  period: t("settings.option.year", { count: 1 }),
                })}
              </span>
            ) : undefined
          }
        >
          <Button size="sm" onClick={() => setOpen(true)}>
            {t("settings.privacy.audit.open")}
          </Button>
        </SettingsRow>
        <SettingsRow label={t("settings.privacy.export.label")} description={t("settings.privacy.export.description")}>
          <Button size="sm" onClick={() => void guarded(() => download("/api/v1/audit/export", "popcan-audit.jsonl"))}>
            <Download aria-hidden />
            {t("settings.privacy.export.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.privacy.content.title")}>
        <SettingsRow label={t("settings.privacy.screenText.label")}>
          <Choice
            s={s}
            k="privacy.screenText"
            label={t("settings.privacy.screenText.aria")}
            options={[
              ["all", t("settings.privacy.screenText.all")],
              ["none", t("settings.privacy.screenText.none")],
            ]}
          />
        </SettingsRow>
      </SettingsGroup>
      {open ? <AuditDialog open={open} onOpenChange={setOpen} /> : null}
    </>
  )
}

export function PopcanLink({ s, guarded }: { s: Settings; guarded: Guarded }) {
  const on = s.get("link.enabled") === "true"
  return (
    <>
      <SettingsNote icon={<Eye />}>{t("settings.panel.link.note")}</SettingsNote>
      <SettingsGroup title={t("settings.panel.link.title")}>
        <SettingsRow
          icon={<Globe />}
          label={t("settings.panel.link.enabled.label")}
          description={<Mono>{s.get("link.portal")}</Mono>}
        >
          <Toggle s={s} k="link.enabled" label={t("settings.panel.link.enabled.label")} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.link.news.label")}
          description={t("settings.panel.link.news.description")}
        >
          <Toggle s={s} k="link.news" label={t("settings.panel.link.news.label")} disabled={!on} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.link.achievements.label")}
          description={t("settings.panel.link.achievements.description")}
        >
          <Toggle s={s} k="link.achievements" label={t("settings.panel.link.achievements.label")} disabled={!on} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.link.relay.label")}
          description={t("settings.panel.link.relay.description")}
        >
          <Toggle s={s} k="link.relay" label={t("settings.panel.link.relay.label")} disabled={!on} />
        </SettingsRow>
      </SettingsGroup>
      <LinkIdentity guarded={guarded} />
    </>
  )
}
