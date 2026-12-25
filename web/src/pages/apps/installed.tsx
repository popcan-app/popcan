import {
  AppBoard,
  AppCard,
  Button,
  Dialog,
  DialogContent,
  InstalledAppRow,
  StoreRowList,
  type AppUpdateStatus,
} from "@popcan/ui"
import { memo, useCallback, useMemo, useState } from "react"
import {
  appsJobsCancel,
  appsUpdate,
  devicesPackagesUninstall,
  type AppJobs,
  type AppRow,
  type AppUpdates,
  type AppUpdateView,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kit, kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import {
  appPath,
  canCancel,
  isCurrent,
  lineOf,
  liveDisplay,
  nameOf,
  removeQuestion,
  rowStatus,
  stateOf,
  type MainHolder,
} from "../apps-model"
import { markedStart, type Mark } from "../store-model"
import { lookOf } from "./look"
import { openOnPhone, useGoOn } from "./parts"

const PICTURE_MS = 15_000

function Picture({ display }: { display: number }) {
  const at = useNow(PICTURE_MS)
  const [broken, setBroken] = useState<number>()
  if (broken === at) return null
  const q = new URLSearchParams({ format: "jpeg", maxSize: "640", quality: "60", at: String(at) })
  return (
    <img
      src={`/api/v1/device/displays/${display}/screenshot?${q}`}
      alt=""
      loading="lazy"
      draggable={false}
      className="size-full object-cover object-top"
      onError={() => setBroken(at)}
    />
  )
}

/** The apps in use now, each with a picture of its screen. */
export function BusyApps({ rows, live }: { rows: readonly AppRow[]; live: boolean }) {
  const now = useNow(60_000)
  return (
    <AppBoard aria-label={kit.appGroup["in-use"]}>
      {rows.map((row) => {
        const display = live ? liveDisplay(row) : undefined
        return (
          <AppCard
            {...kitProps.appCard}
            {...lookOf(row, live)}
            key={row.app}
            state={stateOf(row)}
            line={lineOf(row, now)}
            screen={display === undefined ? undefined : <Picture key={display} display={display} />}
            onClick={() => navigate(appPath(row.app))}
          />
        )
      })}
    </AppBoard>
  )
}

function idleText(row: AppRow, current: boolean): string {
  const state = stateOf(row)
  if (state !== "ready") return kit.appState[state]
  return current ? kit.installedAppRow.upToDate : ""
}

export interface RowProps {
  row: AppRow
  news: AppUpdateView | undefined
  current: boolean
  status: AppUpdateStatus | undefined
  live: boolean
  /** A package without an icon: there is nothing to open */
  bare: boolean
  now: number
  onUpdate: (row: AppRow) => void
  onOpen: (row: AppRow) => void
  onRemove: (row: AppRow) => void
}

const same = (a: unknown, b: unknown) => a === b || JSON.stringify(a) === JSON.stringify(b)

/** Each answer of the server is a new object, so a row is drawn again only when what it says changed. */
export function sameRow(a: RowProps, b: RowProps): boolean {
  return (
    a.row === b.row &&
    a.current === b.current &&
    a.live === b.live &&
    a.bare === b.bare &&
    a.now === b.now &&
    a.onUpdate === b.onUpdate &&
    a.onOpen === b.onOpen &&
    a.onRemove === b.onRemove &&
    same(a.status, b.status) &&
    same(a.news, b.news)
  )
}

const Row = memo(function Row({ row, news, current, status, live, bare, now, onUpdate, onOpen, onRemove }: RowProps) {
  const next = news ?? row.update
  const job = row.job ?? news?.job
  const line = row.state === "installing" ? undefined : lineOf(row, now)
  return (
    <InstalledAppRow
      {...kitProps.installedAppRow}
      labels={{ ...kitProps.installedAppRow.labels, upToDate: idleText(row, current) }}
      actionLabels={kitProps.appUpdateAction.labels}
      {...lookOf(row, live)}
      className="-mx-1 px-1 [contain-intrinsic-size:auto_3.8rem] [content-visibility:auto]"
      href={appPath(row.app)}
      version={row.versionName || String(row.versionCode)}
      nextVersion={next && (next.versionName || String(next.versionCode))}
      news={news?.whatsNew.map((b) => b.text).join(" ") || undefined}
      facts={[
        ...(status && next && next.size > 0 ? [bytes(next.size)] : []),
        ...(status && news ? [news.sourceName || news.source] : []),
        ...(line ? [line] : []),
        ...(row.unread > 0 ? [kit.appListItem.unread(row.unread)] : []),
      ]}
      status={status}
      onUpdate={() => onUpdate(row)}
      onCancel={job && canCancel(job) ? () => void attempt(() => appsJobsCancel({ job: job.id })) : undefined}
      menu={[
        {
          id: "open",
          label: t("apps.row.openOnPhone"),
          disabled: !live || bare || !row.enabled,
          onSelect: () => onOpen(row),
        },
        ...(["permissions", "history", "app"] as const).map((tab, i) => ({
          id: tab,
          label: t(`apps.tab.${tab}`),
          separated: i === 0,
          onSelect: () => navigate(appPath(row.app, tab)),
        })),
        ...(row.system || row.user > 0
          ? []
          : [
              {
                id: "remove",
                label: t("common.action.remove"),
                tone: "danger" as const,
                separated: true,
                disabled: !live || row.job !== undefined,
                onSelect: () => onRemove(row),
              },
            ]),
      ]}
    />
  )
}, sameRow)

/** The apps of the phone as rows with Update and a menu. */
export function InstalledRows({
  rows,
  all,
  updates,
  jobs,
  marks,
  start,
  live,
  main,
  here = true,
  reload,
}: {
  rows: readonly AppRow[]
  /** Every app of the phone, to count the copies of one */
  all: readonly AppRow[]
  updates: AppUpdates | undefined
  jobs: AppJobs | undefined
  marks: Readonly<Record<string, Mark>>
  start: (pkg: string, run: () => Promise<Mark>) => void
  live: boolean
  main: MainHolder
  /** Whether the owner still looks at the list */
  here?: boolean
  reload: () => void
}) {
  const now = useNow(60_000)
  const goOn = useGoOn(here)
  const [removing, setRemoving] = useState<AppRow>()
  const onUpdate = useCallback(
    (row: AppRow) =>
      start(row.package, async () => ({ kind: "started", job: (await appsUpdate({ package: row.package })).id })),
    [start],
  )
  const onOpen = useCallback(
    (row: AppRow) => {
      const page = appPath(row.app)
      // Taking the screen from an agent is asked for on the page of the app, which shows what the agent does.
      if (main === "agent" || row.use) navigate(page)
      else void attempt(() => openOnPhone(row, main)).then((ok) => ok && goOn(page))
    },
    [main, goOn],
  )
  const listed = useMemo(() => new Set(all.map((r) => r.app)), [all])
  const news = new Map(updates?.items.map((u) => [u.package, u]))
  const statusOf = (row: AppRow): AppUpdateStatus | undefined => {
    const status = rowStatus(row, news.get(row.package))
    const mark = row.user === 0 ? marks[row.package] : undefined
    if (!mark || row.job || (status?.kind !== "available" && status?.kind !== "failed")) return status
    const started = markedStart(mark, jobs)
    if (started?.kind === "waiting") return started
    return mark.kind === "started" ? status : { kind: "failed", reason: mark.reason }
  }
  return (
    <>
      <StoreRowList>
        {rows.map((row) => (
          <Row
            key={row.app}
            row={row}
            news={row.user === 0 ? news.get(row.package) : undefined}
            current={isCurrent(row, updates)}
            status={statusOf(row)}
            live={live}
            bare={!listed.has(row.app)}
            now={now}
            onUpdate={onUpdate}
            onOpen={onOpen}
            onRemove={setRemoving}
          />
        ))}
      </StoreRowList>
      <Dialog open={removing !== undefined} onOpenChange={(open) => (open ? undefined : setRemoving(undefined))}>
        {removing ? (
          <DialogContent
            {...kitProps.dialogContent}
            title={nameOf(removing)}
            description={removeQuestion(all.filter((r) => r.package === removing.package).length)}
            footer={
              <>
                <Button onClick={() => setRemoving(undefined)}>{t("apps.stop.keep")}</Button>
                <Button
                  variant="danger"
                  onClick={() => {
                    setRemoving(undefined)
                    void attempt(() => devicesPackagesUninstall({ package: removing.package })).then(reload)
                  }}
                >
                  {t("common.action.remove")}
                </Button>
              </>
            }
          />
        ) : null}
      </Dialog>
    </>
  )
}
