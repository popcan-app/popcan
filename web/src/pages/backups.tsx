import {
  BackupDeviceRow,
  BackupTable,
  Button,
  Dialog,
  DialogContent,
  Empty,
  Field,
  InspectorGroup,
  Input,
  KeyValueList,
  KeyValueRow,
  KpiTile,
  LoadError,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Switch,
  Tag,
  dayIndexOf,
  type BackupEntry,
} from "@popcan/ui"
import { HardDrive, HardDriveDownload, Smartphone } from "lucide-react"
import { useState } from "react"
import {
  backupsCreate,
  backupsDelete,
  backupsKeyCreate,
  backupsKeyDelete,
  backupsList,
  backupsPin,
  backupsRestore,
  backupsRestoreCancel,
  backupsStatus,
  type BackupItem,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { download } from "../lib/download"
import { bytes, clock, when } from "../lib/format"
import { dailyAt, dailySpec, useSettings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { needsReauth, Reauth } from "../shell/reauth"
import { kitProps } from "../i18n/kit.gen"
import {
  PHONE,
  SERVER,
  attemptsOf,
  contentId,
  contentName,
  contentReason,
  failureOf,
  kindOf,
  labelOf,
  newestContents,
  newestServer,
  restoringFor,
  rowsOf,
  sizeOf,
  type LabelText,
} from "./backups-model"

const KEEP = ["3", "7", "14", "30", "90"]

function labelText(l: LabelText): string {
  if (l.key === "app") return t("backups.label.app", { app: l.app })
  return t(`backups.label.${l.key}`)
}

const partKeys: Readonly<Record<string, MessageKey>> = {
  database: "backups.part.database",
  devices: "backups.part.devices",
  skills: "backups.part.skills",
  "agent-data": "backups.part.agentData",
  storage: "backups.part.storage",
  "app-files": "backups.part.appFiles",
  "stash-key": "backups.part.stashKey",
}

function partName(p: string): string {
  const key = partKeys[p]
  return key ? t(key) : p
}

function Contents({ backup }: { backup: BackupItem }) {
  return (
    <ul className="grid max-h-80 min-w-0 gap-1.5 overflow-y-auto text-xs">
      {backup.contents.map((c) => (
        <li key={contentId(c)} className="flex min-w-0 items-baseline gap-2">
          <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
            <span className="text-muted-foreground">{`${t(`backups.contents.kind.${c.kind}`)} · `}</span>
            <bdi>{contentName(c)}</bdi>
          </span>
          <span className={c.missing ? "shrink-0 text-warn" : "shrink-0 text-muted-foreground tabular-nums"}>
            {c.missing ? t(`backups.contents.missing.${contentReason(c.missing)}`) : bytes(c.bytes)}
          </span>
        </li>
      ))}
    </ul>
  )
}

function entry(b: BackupItem, row: string): BackupEntry {
  return {
    id: b.id,
    device: b.status === "failed" ? t(`backups.row.${failureOf(b)}`) : labelText(labelOf(b, row)),
    name: [...(b.phoneSkipped ? [t(`backups.phoneSkipped.row.${b.phoneSkipped}`)] : []), ...b.parts.map(partName)].join(
      " · ",
    ),
    kind: kindOf(b),
    takenAt: b.created * 1000,
    size: sizeOf(b, row),
    pinned: b.pinned,
  }
}

export default function Page() {
  const now = useNow(30_000)
  const [watch, setWatch] = useState<{ id: string; before: number } | null>(null)
  const status = useQuery("backups-status", () => backupsStatus(), watch === null ? 15_000 : 2_000)
  const list = useQuery("backups-list", () => backupsList({ limit: 200 }), 15_000)
  const settings = useSettings()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [confirm, setConfirm] = useState<BackupItem | null>(null)
  const [recovery, setRecovery] = useState("")
  const [newKey, setNewKey] = useState<string | null>(null)
  const [seen, setSeen] = useState(0)
  const [selected, setSelected] = useState(SERVER)
  const [reauth, setReauth] = useState<null | (() => void)>(null)
  const st = status.data
  const items = list.data?.items ?? []
  const rows = rowsOf(items, t("backups.row.server"), t("backups.devices.title"))
  const row = rows.find((r) => r.key === selected) ?? rows[0]
  const rowKey = row?.key ?? SERVER
  const shown = (row?.items ?? []).filter((b) => b.status !== "running")
  const last = st?.lastRestore
  const declared = newestContents(items)
  const newest = newestServer(items)
  if (watch !== null && last && last.id === watch.id && (last.finished ?? 0) !== watch.before) setWatch(null)
  const reload = () => {
    status.reload()
    list.reload()
  }
  const guarded = async (fn: () => Promise<void>) => {
    setError(undefined)
    try {
      await fn()
    } catch (e) {
      if (needsReauth(e)) setReauth(() => () => void guarded(fn))
      else if (e instanceof ApiError && e.status === 422) setError(t("backups.restore.keyWrong"))
      else setError(t("app.error"))
    }
  }
  const backUp = async () => {
    setBusy(true)
    await guarded(async () => {
      const b = await backupsCreate()
      if (b.status === "failed") setError(t("backups.failed"))
    })
    setBusy(false)
    reload()
  }
  const restore = (b: BackupItem, phoneOnly?: boolean, recoveryKey?: string) =>
    void guarded(async () => {
      const before = last?.finished ?? 0
      await backupsRestore({ id: b.id }, { phoneOnly: phoneOnly || undefined, recoveryKey: recoveryKey || undefined })
      setWatch({ id: b.id, before })
    }).then(reload)
  const schedule = settings.get("backups.schedule")
  const time = dailyAt(schedule)
  const keep = settings.get("backups.keep")
  const beforeUpdates = settings.get("backups.beforeUpdates") === "true"
  const zone = -new Date(now).getTimezoneOffset()
  const phoneRowName = rows.find((r) => r.key === PHONE)?.name ?? t("backups.devices.title")

  const inspector = (
    <div className="min-w-0">
      <InspectorGroup title={t("backups.settings.schedule.title")}>
        <KeyValueList>
          <KeyValueRow
            label={t("backups.settings.schedule.automatic")}
            value={
              <Switch
                aria-label={t("backups.settings.schedule.automatic")}
                checked={st?.scheduleValid ?? false}
                disabled={!settings.ready}
                onCheckedChange={(on) => void settings.put("backups.schedule", on ? "0 18 * * *" : "off").then(reload)}
              />
            }
          />
          {st?.scheduleValid ? (
            <KeyValueRow
              label={t("backups.settings.schedule.time")}
              value={
                time ? (
                  <Input
                    type="time"
                    aria-label={t("backups.settings.schedule.time")}
                    defaultValue={time}
                    key={time}
                    className="w-28"
                    onBlur={(e) => {
                      const spec = dailySpec(e.currentTarget.value)
                      if (spec && spec !== schedule) void settings.put("backups.schedule", spec).then(reload)
                    }}
                  />
                ) : (
                  <code className="font-mono text-xs">{schedule}</code>
                )
              }
            />
          ) : null}
          <KeyValueRow
            label={t("backups.settings.schedule.beforeUpdates")}
            value={
              <Switch
                aria-label={t("backups.settings.schedule.beforeUpdatesSwitch")}
                checked={beforeUpdates}
                disabled={!settings.ready || !st?.devicesReady}
                onCheckedChange={(on) =>
                  void guarded(() => settings.put("backups.beforeUpdates", on ? "true" : "false"))
                }
              />
            }
          />
          <KeyValueRow
            label={t("backups.kpi.next.label")}
            value={st?.next ? <span className="tabular-nums">{when(st.next, now)}</span> : t("common.state.off")}
          />
        </KeyValueList>
        <p className="px-3 pb-3 text-xs text-muted-foreground">{t("backups.beforeUpdates.hint")}</p>
      </InspectorGroup>
      <InspectorGroup title={t("backups.settings.keep.title")}>
        <KeyValueList>
          <KeyValueRow
            label={t("backups.keep.label")}
            value={
              <Select
                value={keep}
                disabled={!settings.ready}
                onValueChange={(v) => void settings.put("backups.keep", v).then(reload)}
              >
                <SelectTrigger aria-label={t("backups.keep.label")} className="w-24" />
                <SelectContent>
                  {(KEEP.includes(keep) || !keep ? KEEP : [keep, ...KEEP]).map((k) => (
                    <SelectItem key={k} value={k}>
                      {k}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            }
          />
          <KeyValueRow label={t("backups.settings.keep.pinned")} value={t("backups.settings.keep.forever")} />
        </KeyValueList>
      </InspectorGroup>
      <InspectorGroup title={t("backups.settings.where.title")}>
        <KeyValueList>
          <KeyValueRow
            label={
              <span className="flex min-w-0 items-center gap-2 text-foreground">
                <HardDrive aria-hidden className="size-4 shrink-0" />
                <span className="truncate">{t("backups.settings.where.serverDisk")}</span>
              </span>
            }
            value={
              <Tag tone="ok" size="sm">
                {t("backups.settings.where.primary")}
              </Tag>
            }
          />
        </KeyValueList>
      </InspectorGroup>
      <InspectorGroup title={t("backups.settings.encryption.title")}>
        <KeyValueList>
          <KeyValueRow
            label={t("backups.settings.encryption.encrypt")}
            value={
              <Switch
                aria-label={t("backups.settings.encryption.encrypt")}
                checked={Boolean(st?.encryptKeyId)}
                disabled={!st}
                onCheckedChange={(on) =>
                  void guarded(async () => {
                    if (on) setNewKey((await backupsKeyCreate()).recoveryKey)
                    else await backupsKeyDelete()
                  }).then(reload)
                }
              />
            }
          />
          <KeyValueRow
            label={t("backups.settings.encryption.key")}
            value={st?.encryptKeyId ?? t("common.state.off")}
            mono={Boolean(st?.encryptKeyId)}
          />
        </KeyValueList>
        <p className="px-3 pb-3 text-xs text-muted-foreground">{t("backups.encryption.hint")}</p>
      </InspectorGroup>
      <InspectorGroup title={t("backups.contents.title")}>
        <p className="px-3 pb-3 text-xs text-muted-foreground">
          {st?.devicesReady ? t("backups.contents.withDevices") : t("backups.contents.noDevices")}
        </p>
        {newest?.phoneSkipped ? (
          <p className="px-3 pb-3 text-xs text-warn">
            {t(`backups.phoneSkipped.newest.${newest.phoneSkipped}`, { time: when(newest.created, now) })}
          </p>
        ) : null}
        {declared ? (
          <div className="grid min-w-0 gap-1.5 px-3 pb-3">
            <p className="text-xs font-semibold">
              {t("backups.contents.declared", { time: when(declared.created, now) })}
            </p>
            <Contents backup={declared} />
          </div>
        ) : null}
      </InspectorGroup>
    </div>
  )

  const actions = (
    <Button variant="primary" onClick={() => void backUp()} disabled={busy || st?.running}>
      <HardDriveDownload aria-hidden />
      {t("backups.page.backUpNow")}
    </Button>
  )

  const lastNote =
    last && last.finished && last.finished > seen && !st?.restoring
      ? last.error
        ? t(`backups.restore.error.${last.error}`)
        : last.phoneOnly
          ? t("backups.restore.deviceDone", { device: phoneRowName })
          : last.devicesSkipped
            ? t("backups.restore.devicesSkipped")
            : null
      : null

  const failed = list.error ?? status.error
  return (
    <PageShell
      section="backups"
      subtitle={t("backups.page.subtitleServer")}
      actions={actions}
      inspector={inspector}
      inspectorLabel={t("backups.settings.label")}
      status={st ? t("backups.page.statusBytes", { size: bytes(st.bytes) }) : undefined}
    >
      <div className="grid min-w-0 gap-2 px-4.5 py-4">
        {failed && !list.data ? <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={reload} /> : null}
        {st?.pendingRestore ? (
          <div
            role="status"
            className="flex min-w-0 flex-wrap items-center gap-3 rounded-lg bg-warn-soft px-3.5 py-3 text-sm"
          >
            <span className="min-w-0 flex-1">{t("backups.restore.pending", { id: st.pendingRestore })}</span>
            <Button size="sm" onClick={() => void guarded(() => backupsRestoreCancel()).then(reload)}>
              {t("backups.restore.cancel")}
            </Button>
          </div>
        ) : null}
        {st?.appFiles ? (
          <p role="status" className="rounded-lg bg-surface px-3.5 py-3 text-sm inset-ring inset-ring-border">
            {t("backups.restore.appsWaiting", { count: st.appFiles })}
          </p>
        ) : null}
        {lastNote && last ? (
          <div
            role="status"
            className="flex min-w-0 flex-wrap items-center gap-3 rounded-lg bg-surface px-3.5 py-3 text-sm inset-ring inset-ring-border"
          >
            <span className="min-w-0 flex-1">{lastNote}</span>
            <Button size="sm" onClick={() => setSeen(last.finished ?? 0)}>
              {t("common.action.done")}
            </Button>
          </div>
        ) : null}
        {error ? (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        ) : null}
        <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(9.375rem,1fr))] gap-2.5">
          <KpiTile
            {...kitProps.kpiTile}
            label={t("backups.kpi.stored.label")}
            value={st ? bytes(st.bytes) : "—"}
            hint={st ? t("backups.devices.count", { count: st.count }) : undefined}
            loading={!st}
          />
          <KpiTile
            {...kitProps.kpiTile}
            label={t("backups.kpi.last.label")}
            value={st?.last ? when(st.last.created, now) : "—"}
            hint={st?.last ? t(`backups.status.${st.last.status}`) : undefined}
            tone={st?.last?.status === "failed" ? "danger" : undefined}
            loading={!st}
          />
          <KpiTile
            {...kitProps.kpiTile}
            label={t("backups.kpi.next.label")}
            value={st?.next ? when(st.next, now) : t("common.state.off")}
            hint={st?.next ? clock(st.next) : undefined}
            loading={!st}
          />
          <KpiTile
            {...kitProps.kpiTile}
            label={t("backups.kpi.keep.label")}
            value={st ? String(st.keep) : "—"}
            loading={!st}
          />
        </div>
        <section className="mt-2.5 grid min-w-0 gap-1.5" aria-label={t("backups.devices.title")}>
          <h2 className="text-2xs font-semibold text-muted-foreground">{t("backups.history.title")}</h2>
          {rows.map((r) => (
            <BackupDeviceRow
              {...kitProps.backupDeviceRow}
              key={r.key}
              name={r.name}
              icon={r.key === SERVER ? <HardDrive /> : <Smartphone />}
              count={t("backups.devices.count", { count: r.items.filter((b) => b.status === "done").length })}
              attempts={attemptsOf(r.items)}
              today={dayIndexOf(now, zone)}
              selected={r.key === rowKey}
              onSelect={() => setSelected(r.key)}
            />
          ))}
        </section>
        <section className="mt-3 grid min-w-0 gap-2" aria-label={row?.name ?? t("backups.table.title")}>
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-3">
            <h2 className="min-w-0 flex-1 truncate text-2xs font-semibold text-muted-foreground">
              {row?.name ?? t("backups.table.title")}
            </h2>
            {rowKey !== SERVER ? (
              <span className="text-2xs text-muted-foreground">{t("backups.table.warning")}</span>
            ) : null}
          </div>
          <div className="squircle min-w-0 overflow-auto rounded-xl bg-surface inset-ring inset-ring-border">
            <BackupTable
              {...kitProps.backupTable}
              backups={shown.map((b) => entry(b, rowKey))}
              now={now}
              loading={list.loading && !list.data}
              labels={{
                ...kitProps.backupTable.labels,
                device: t("backups.table.device"),
                table: t("backups.table.label", { name: row?.name ?? "" }),
              }}
              restoring={restoringFor(st?.restoring, rowKey)}
              onRestore={(e) => {
                const b = shown.find((x) => x.id === e.id && x.status === "done")
                if (!b) return
                if (rowKey === SERVER) {
                  setRecovery("")
                  setConfirm(b)
                } else restore(b, true)
              }}
              onDownload={
                rowKey === SERVER
                  ? (b) =>
                      void guarded(() =>
                        download(
                          `/api/v1/backups/${encodeURIComponent(b.id)}/archive`,
                          shown.find((x) => x.id === b.id)?.encrypted ? `${b.id}.tar.gz.pcbk` : `${b.id}.tar.gz`,
                        ),
                      )
                  : undefined
              }
              onPin={(b) =>
                void guarded(() => backupsPin({ id: b.id }, { pinned: !b.pinned }).then(() => {})).then(reload)
              }
              onDelete={(b) => void guarded(() => backupsDelete({ id: b.id })).then(reload)}
              empty={
                <Empty
                  icon={<HardDriveDownload />}
                  title={t("backups.empty.title")}
                  description={
                    time ? t("backups.empty.description", { time }) : t("backups.empty.descriptionNoSchedule")
                  }
                />
              }
            />
          </div>
        </section>
      </div>
      <Dialog open={confirm !== null} onOpenChange={(o) => !o && setConfirm(null)}>
        <DialogContent {...kitProps.dialogContent} title={t("backups.restore.title")}>
          <form
            className="grid gap-3"
            onSubmit={(e) => {
              e.preventDefault()
              const b = confirm
              setConfirm(null)
              if (b) restore(b, undefined, recovery.trim())
            }}
          >
            <p className="text-sm text-muted-foreground">{t("backups.restore.warning")}</p>
            {confirm?.phoneSkipped ? (
              <p className="text-sm text-warn">{t(`backups.phoneSkipped.row.${confirm.phoneSkipped}`)}</p>
            ) : null}
            {confirm && confirm.contents.length > 0 ? <Contents backup={confirm} /> : null}
            {confirm?.encrypted ? (
              <Field label={t("backups.restore.keyLabel")} description={t("backups.restore.keyHint")}>
                <Input
                  value={recovery}
                  onChange={(e) => setRecovery(e.currentTarget.value)}
                  required
                  maxLength={256}
                  autoComplete="off"
                  spellCheck={false}
                  className="font-mono"
                />
              </Field>
            ) : null}
            <div className="flex justify-end gap-2">
              <Button type="button" onClick={() => setConfirm(null)}>
                {t("common.action.cancel")}
              </Button>
              <Button type="submit" variant="danger">
                {t("backups.restore.confirm")}
              </Button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
      <Dialog open={newKey !== null} onOpenChange={(o) => !o && setNewKey(null)}>
        <DialogContent {...kitProps.dialogContent} title={t("backups.encryption.keyTitle")}>
          <p className="text-sm text-muted-foreground">{t("backups.encryption.keyWarning")}</p>
          <code className="block rounded-lg bg-surface px-3 py-2 font-mono text-sm break-all select-all inset-ring inset-ring-border">
            {newKey}
          </code>
          <div className="flex justify-end">
            <Button variant="primary" onClick={() => setNewKey(null)}>
              {t("backups.encryption.keySaved")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
      <Reauth
        open={reauth !== null}
        onOpenChange={(o) => !o && setReauth(null)}
        onDone={() => {
          const r = reauth
          setReauth(null)
          r?.()
        }}
      />
    </PageShell>
  )
}
