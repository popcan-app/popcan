import {
  BackupDeviceRow,
  BackupTable,
  Button,
  Dialog,
  DialogContent,
  Empty,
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
  type BackupAttempt,
  type BackupEntry,
} from "@popcan/ui"
import { HardDrive, HardDriveDownload } from "lucide-react"
import { useState } from "react"
import {
  backupsCreate,
  backupsDelete,
  backupsList,
  backupsRestore,
  backupsRestoreCancel,
  backupsStatus,
  type BackupItem,
  type BackupRestore,
} from "../api/api.gen"
import { t } from "../i18n"
import { download } from "../lib/download"
import { bytes, clock, when } from "../lib/format"
import { dailyAt, dailySpec, useSettings } from "../lib/settings"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { needsReauth, Reauth } from "../shell/reauth"
import { kitProps } from "../i18n/kit.gen"

const KEEP = ["3", "7", "14", "30", "90"]

function entry(b: BackupItem): BackupEntry {
  return {
    id: b.id,
    device: b.status === "failed" ? t("backups.row.failed") : t("backups.row.server"),
    name: b.parts.map((p) => t(`backups.part.${p}`)).join(" · "),
    kind: b.trigger === "schedule" ? "scheduled" : "manual",
    takenAt: b.created * 1000,
    size: b.size,
  }
}

function attempts(items: readonly BackupItem[]): BackupAttempt[] {
  const byDay = new Map<number, BackupAttempt>()
  for (const b of items) {
    const day = dayIndexOf(b.created * 1000, -new Date(b.created * 1000).getTimezoneOffset())
    const prev = byDay.get(day)
    if (b.status === "done") byDay.set(day, { day, status: "ok" })
    else if (b.status === "failed" && !prev) byDay.set(day, { day, status: "failed" })
  }
  return [...byDay.values()].toSorted((a, b) => a.day - b.day)
}

export default function Page() {
  const now = useNow(30_000)
  const status = useQuery("backups-status", () => backupsStatus(), 15_000)
  const list = useQuery("backups-list", () => backupsList({ limit: 200 }), 15_000)
  const settings = useSettings()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [confirm, setConfirm] = useState<BackupItem | null>(null)
  const [restored, setRestored] = useState<BackupRestore | null>(null)
  const [reauth, setReauth] = useState<null | (() => void)>(null)
  const st = status.data
  const items = list.data?.items ?? []
  const done = items.filter((b) => b.status !== "running")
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
  const schedule = settings.get("backups.schedule")
  const time = dailyAt(schedule)
  const keep = settings.get("backups.keep")
  const zone = -new Date(now).getTimezoneOffset()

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
            label={t("backups.kpi.next.label")}
            value={st?.next ? <span className="tabular-nums">{when(st.next, now)}</span> : t("common.state.off")}
          />
        </KeyValueList>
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
      <InspectorGroup title={t("backups.contents.title")}>
        <p className="px-3 pb-3 text-xs text-muted-foreground">
          {st?.devicesReady ? t("backups.contents.withDevices") : t("backups.contents.noDevices")}
        </p>
      </InspectorGroup>
    </div>
  )

  const actions = (
    <Button variant="primary" onClick={() => void backUp()} disabled={busy || st?.running}>
      <HardDriveDownload aria-hidden />
      {t("backups.page.backUpNow")}
    </Button>
  )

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
        <section className="mt-2.5 grid min-w-0 gap-1.5" aria-label={t("backups.history.title")}>
          <h2 className="text-2xs font-semibold text-muted-foreground">{t("backups.history.title")}</h2>
          <BackupDeviceRow
            {...kitProps.backupDeviceRow}
            name={t("backups.row.server")}
            icon={<HardDrive />}
            count={t("backups.devices.count", { count: st?.count ?? 0 })}
            attempts={attempts(done)}
            today={dayIndexOf(now, zone)}
            selected
          />
        </section>
        <section className="mt-3 grid min-w-0 gap-2" aria-label={t("backups.table.title")}>
          <h2 className="text-2xs font-semibold text-muted-foreground">{t("backups.table.title")}</h2>
          <div className="squircle min-w-0 overflow-auto rounded-xl bg-surface inset-ring inset-ring-border">
            <BackupTable
              {...kitProps.backupTable}
              backups={done.map(entry)}
              now={now}
              loading={list.loading && !list.data}
              labels={{
                ...kitProps.backupTable.labels,
                device: t("backups.table.device"),
                table: t("backups.table.title"),
              }}
              onRestore={(b) => setConfirm(done.find((x) => x.id === b.id && x.status === "done") ?? null)}
              onDownload={(b) =>
                void guarded(() => download(`/api/v1/backups/${encodeURIComponent(b.id)}/archive`, `${b.id}.tar.gz`))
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
          <p className="text-sm text-muted-foreground">{t("backups.restore.warning")}</p>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setConfirm(null)}>{t("common.action.cancel")}</Button>
            <Button
              variant="danger"
              onClick={() => {
                const b = confirm
                setConfirm(null)
                if (b)
                  void guarded(async () => {
                    setRestored(await backupsRestore({ id: b.id }))
                  }).then(reload)
              }}
            >
              {t("backups.restore.confirm")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
      <Dialog open={restored !== null} onOpenChange={(o) => !o && setRestored(null)}>
        <DialogContent {...kitProps.dialogContent} title={t("backups.restore.staged")}>
          <p className="text-sm text-muted-foreground">{t("backups.restore.restart")}</p>
          {restored?.devicesSkipped ? (
            <p className="text-sm text-muted-foreground">{t("backups.restore.devicesSkipped")}</p>
          ) : null}
          <div className="flex justify-end">
            <Button onClick={() => setRestored(null)}>{t("common.action.done")}</Button>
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
