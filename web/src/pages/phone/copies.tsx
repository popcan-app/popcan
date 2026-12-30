import { AlertDialog, AlertDialogContent, LoadError, MoreMenu, Progress, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  backupsArrivingEmpty,
  backupsCreate,
  backupsDelete,
  backupsList,
  backupsPhonePlanGet,
  backupsPin,
  backupsPlacesList,
  backupsRestore,
  backupsStatus,
  deviceStart,
  type AppRow,
  type BackupItem,
  type BackupStatus,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { bytes, shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { nameOf } from "../apps-model"
import { useReloadOn } from "../apps/parts"
import { failureOf, splitDone, whyOf } from "../backups-model"
import { Act, alertClass, Column, Hero, momentOf, Note, Open, Row, Rows, rowTime, Section } from "../backups/bits"
import { BrokenList } from "../backups/list"
import { PartsDialog, PartWorks } from "../backups/parts"
import { readFailed, writeFailed } from "../backups/restored"
import { onWay, PRESET } from "../backups/words"
import { comesBack } from "../machines/model"
import { phonePath } from "../phone-view"
import { copiesState, cutOff } from "./copies-model"
import { PhonePlanDialog } from "./copies-plan"
import { PhoneHead, type PhoneProps } from "./parts"

const SLOW = 15_000
const FAST = 2_000
const PHONE_PARTS = ["app"] as const
const SKIPPED = { busy: "busy", "phone-off": "phoneOff", unsupported: "unsupported", timeout: "timeout" } as const

export const toBackups = { label: t("shell.section.backups"), href: "/backups" }

type Asked =
  | { kind: "save" }
  | { kind: "beginEmpty" }
  | { kind: "restore" | "delete"; of: Pick<BackupItem, "id" | "created"> }

function whyText(b: BackupItem, apps: readonly AppRow[]): string {
  const why = whyOf(b)
  if (typeof why === "string") return t(`apps.phone.copies.why.${why}`)
  const row = apps.find((a) => a.package === why.app)
  return t("apps.phone.copies.why.app", { app: row ? nameOf(row) : why.app })
}

const isWhole = (b: BackupItem) => b.places.some((p) => p.state === "done" || p.state === "kept")

function skippedText(code: string | undefined): string {
  const known = code !== undefined && Object.hasOwn(SKIPPED, code) ? SKIPPED[code as keyof typeof SKIPPED] : "other"
  return t(`apps.phone.copies.skipped.${known}`)
}

function CopiesHero({
  st,
  items,
  device,
  since,
  now,
  onSave,
  onDone,
}: {
  st: BackupStatus
  items: readonly BackupItem[]
  since: number
  now: number
  onSave: () => void
  onDone: () => void
} & Pick<PhoneProps, "device">) {
  const state = copiesState({ st, items, work: device.work?.kind, since })
  const lastAt = st.phoneCopy ? momentOf(st.phoneCopy, now) : undefined
  const save = (
    <Act variant="neutral" disabled={!st.devicesReady || device.state === "missing"} onClick={onSave}>
      {t("apps.phone.copies.save")}
    </Act>
  )
  const done = (
    <Act variant="neutral" onClick={onDone}>
      {t("common.action.done")}
    </Act>
  )
  const lastGood = lastAt ? <p>{t("apps.phone.copies.lastGood", { time: lastAt })}</p> : null
  switch (state) {
    case "waiting":
      return (
        <Hero
          title={t("apps.phone.copies.waits")}
          below={<Progress value={null} label={t("apps.phone.copies.waits")} className="h-1.5" />}
        >
          <p>{t("apps.phone.copies.waitsText")}</p>
        </Hero>
      )
    case "copying":
    case "bringing": {
      const title = t(`apps.phone.copies.${state}`)
      return (
        <Hero title={title} below={<Progress value={null} label={title} className="h-1.5" />}>
          <p>
            {t(
              comesBack(device.away)
                ? "machines.phone.away.copy"
                : state === "copying" && st.phoneThere && !device.work
                  ? "backups.hero.runningText"
                  : "apps.phone.copies.offText",
            )}
          </p>
        </Hero>
      )
    }
    case "back":
      return (
        <Hero title={t("apps.phone.copies.done")} status="ok" actions={done}>
          <p>{t("apps.phone.copies.doneText")}</p>
          {st.lastRestore?.copySkipped ? <p>{t("apps.phone.copies.doneNoCopy")}</p> : null}
        </Hero>
      )
    case "restoreFailed":
      if (cutOff(st, device.away))
        return (
          <Hero title={t("apps.phone.copies.bringing")} status="warn">
            <p>{t("machines.phone.away.copy")}</p>
          </Hero>
        )
      return (
        <Hero
          title={t("apps.phone.copies.restoreFailed")}
          status="error"
          actions={st.lastRestore?.half ? undefined : done}
        >
          <p>
            {t(
              st.lastRestore?.half
                ? "apps.phone.copies.restoreCutText"
                : st.lastRestore?.error === "phone-away"
                  ? "backups.trouble.phoneAway"
                  : "apps.phone.copies.restoreFailedText",
            )}
          </p>
        </Hero>
      )
    case "noRoom":
      return (
        <Hero
          title={t("apps.phone.copies.noRoom")}
          status="warn"
          actions={
            <>
              <Act variant="neutral" onClick={() => navigate(phonePath("space"))}>
                {t("backups.hero.makeRoom")}
              </Act>
              <Act onClick={onSave}>{t("apps.phone.copies.save")}</Act>
            </>
          }
        >
          <p>
            {st.free !== undefined && st.phoneNeeded && st.free < st.phoneNeeded
              ? t("apps.phone.copies.noRoomSizes", { needed: bytes(st.phoneNeeded), free: bytes(st.free) })
              : t("apps.phone.copies.noRoomText")}
          </p>
          {lastGood}
        </Hero>
      )
    case "failed":
      return (
        <Hero title={t("apps.phone.copies.failed")} status="error" actions={save}>
          <p>{t("apps.phone.copies.failedText")}</p>
          {lastGood}
        </Hero>
      )
    case "skipped":
      return (
        <Hero title={t("apps.phone.copies.skipped.line")} status="warn" actions={save}>
          <p>
            {skippedText(st.weekly?.code)} {st.weekly?.code === "unsupported" ? null : t("apps.phone.copies.again")}
          </p>
          {lastGood}
        </Hero>
      )
    case "slow":
      return (
        <Hero
          title={t("apps.phone.copies.lastCopied", { time: lastAt ?? "" })}
          status="warn"
          actions={
            <>
              <Act variant="neutral" onClick={() => navigate(phonePath())}>
                {t("apps.phone.copies.slowOpen")}
              </Act>
              <Act onClick={onSave}>{t("apps.phone.copies.save")}</Act>
            </>
          }
        >
          <p>{t("apps.phone.copies.slow")}</p>
        </Hero>
      )
    case "empty":
      return (
        <Hero title={t("apps.phone.copies.empty")} actions={save}>
          <p>{t(st.devicesReady ? "apps.phone.copies.about" : "backups.phone.none")}</p>
          {st.first ? <p>{t("backups.phone.first")}</p> : null}
        </Hero>
      )
    default:
      return (
        <Hero title={t("apps.phone.copies.lastCopied", { time: lastAt ?? "" })} actions={save}>
          <p>{t("apps.phone.copies.about")}</p>
          {st.phoneDue ? <p>{t("apps.phone.copies.due", { date: shortDate(st.phoneDue) })}</p> : null}
        </Hero>
      )
  }
}

function listHint(st: BackupStatus, items: readonly BackupItem[]): string {
  const values = { count: items.length }
  return st.phoneBytes > 0
    ? t("apps.phone.copies.listHint", { ...values, size: bytes(st.phoneBytes) })
    : t("apps.phone.copies.listHintNoSize", values)
}

export function CopiesPage({ device, overview, reload }: PhoneProps) {
  const now = useNow(30_000)
  const [quick, setQuick] = useState(false)
  const [since, setSince] = useState<number>()
  const [asked, setAsked] = useState<Asked>()
  const [busy, setBusy] = useState(false)
  const [planning, setPlanning] = useState(false)
  const [partOf, setPartOf] = useState<BackupItem>()
  const [turn, setTurn] = useState(0)
  const status = useQuery("backups-status", () => backupsStatus(), quick ? FAST : SLOW)
  const list = useQuery("backups-list:phone", () => backupsList({ limit: 200 }), quick ? FAST : SLOW)
  const plan = useQuery("backups-phone-plan", () => backupsPhonePlanGet())
  const places = useQuery("backups-places", () => backupsPlacesList())
  const st = status.data
  const items = list.data?.items ?? []
  const ended = st?.lastRestore?.finished ?? 0
  if (st && since === undefined) setSince(st.lastRestore?.error ? readFailed("phone") : ended)
  const working =
    device.work !== undefined ||
    Boolean(st?.restoring) ||
    items.some((b) => b.status === "running" || b.status === "deleting") ||
    busy
  if (quick !== working) setQuick(working)
  const again = () => {
    status.reload()
    list.reload()
    reload()
  }
  useReloadOn(`${device.state}:${device.work?.kind ?? ""}`, () => {
    status.reload()
    list.reload()
  })
  const run = (what: () => Promise<unknown>) => {
    setBusy(true)
    void attempt(what).then(() => {
      setBusy(false)
      again()
    })
  }
  const { done, broken } = splitDone(items)
  const confirm = () => {
    if (!asked) return
    if (asked.kind === "save") run(() => backupsCreate())
    else if (asked.kind === "beginEmpty") run(() => backupsArrivingEmpty().then(() => deviceStart()))
    else if (asked.kind === "restore") run(() => backupsRestore({ id: asked.of.id }, {}))
    else run(() => backupsDelete({ id: asked.of.id }))
  }
  const error = !st || !list.data ? (status.error ?? list.error) : undefined
  return (
    <>
      <PhoneHead title={t("apps.phone.copies.title")} above={toBackups} />
      <Column>
        {st && list.data ? (
          <CopiesHero
            st={st}
            items={items}
            device={device}
            since={since ?? ended}
            now={now}
            onSave={() => setAsked({ kind: "save" })}
            onDone={() => {
              writeFailed("phone", ended)
              setSince(ended)
            }}
          />
        ) : error ? (
          <LoadError {...kitProps.loadError} onRetry={again} />
        ) : (
          <Skeleton className="h-40 w-full rounded-xl" />
        )}
        {st?.phoneAnew ? <Note>{t("apps.phone.copies.anew")}</Note> : null}
        {st?.arriving ? (
          <Rows>
            <Row label={t("apps.phone.copies.arriving")}>
              <Act disabled={working} onClick={() => setAsked({ kind: "beginEmpty" })}>
                {t("apps.phone.copies.beginEmpty")}
              </Act>
            </Row>
          </Rows>
        ) : null}
        {st?.devicesReady && plan.data ? (
          <Rows>
            <Open
              label={t("apps.phone.copies.plan.title")}
              value={t(PRESET[plan.data.preset].name)}
              onOpen={() => setPlanning(true)}
            />
            {st.wayBack ? (
              <Row
                label={t("apps.phone.copies.way.title")}
                hint={t("apps.phone.copies.way.hint", {
                  time: rowTime(st.wayBack.created, now),
                  date: shortDate(st.wayBack.until),
                })}
              >
                <Act
                  disabled={working}
                  aria-label={t("apps.phone.copies.way.label")}
                  onClick={() => setAsked({ kind: "restore", of: st.wayBack! })}
                >
                  {t("apps.phone.copies.restore")}
                </Act>
              </Row>
            ) : null}
          </Rows>
        ) : null}
        <PartWorks
          kinds={PHONE_PARTS}
          turn={turn}
          nameOf={(w) => {
            const row = overview.apps.find((a) => a.package === w.what)
            return row && nameOf(row)
          }}
        />
        {st && done.length > 0 ? (
          <Section title={t("apps.phone.copies.list")} hint={listHint(st, done)}>
            <Rows>
              {done.map((b) => {
                const when = rowTime(b.created, now)
                return (
                  <Row
                    key={b.id}
                    label={when}
                    hint={
                      <>
                        {[
                          whyText(b, overview.apps),
                          b.size > 0 && bytes(b.size),
                          onWay(b, places.data?.items ?? []),
                          b.pinned && t("backups.list.kept"),
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                        {isWhole(b) ? null : <span className="block text-warn">{t("backups.spot.damaged")}</span>}
                        {b.unread ? (
                          <span className="block text-warn">{t("backups.own.unread", { count: b.unread })}</span>
                        ) : null}
                      </>
                    }
                  >
                    <Act
                      disabled={working || !isWhole(b)}
                      aria-label={t("apps.phone.copies.restoreOf", { when })}
                      onClick={() => setAsked({ kind: "restore", of: b })}
                    >
                      {t("apps.phone.copies.restore")}
                    </Act>
                    <MoreMenu
                      size="lg"
                      className="max-md:size-11"
                      label={t("backups.list.moreOf", { when })}
                      disabled={working}
                      items={[
                        {
                          id: "part",
                          label: t("backups.part.title"),
                          disabled: !isWhole(b),
                          onSelect: () => setPartOf(b),
                        },
                        {
                          id: "pin",
                          label: t(b.pinned ? "backups.list.unkeep" : "backups.list.keep"),
                          onSelect: () => run(() => backupsPin({ id: b.id }, { pinned: !b.pinned })),
                        },
                        {
                          id: "delete",
                          label: t(b.pinned ? "backups.list.deleteKept" : "common.action.delete"),
                          tone: "danger",
                          separated: true,
                          disabled: b.pinned,
                          onSelect: () => setAsked({ kind: "delete", of: b }),
                        },
                      ]}
                    />
                  </Row>
                )
              })}
            </Rows>
          </Section>
        ) : null}
        <BrokenList
          items={broken}
          now={now}
          hint={t("apps.phone.copies.brokenHint")}
          why={(b) => t(`backups.broken.${failureOf(b)}`)}
          onDelete={(b) => run(() => backupsDelete({ id: b.id }))}
        />
      </Column>
      {partOf ? (
        <PartsDialog of={partOf} now={now} onStarted={() => setTurn(turn + 1)} onClose={() => setPartOf(undefined)} />
      ) : null}
      {planning && plan.data ? (
        <PhonePlanDialog
          plan={plan.data}
          places={places.data?.items ?? []}
          onSaved={() => {
            plan.reload()
            again()
          }}
          onClose={() => setPlanning(false)}
        />
      ) : null}
      <AlertDialog open={asked !== undefined} onOpenChange={(o) => !o && setAsked(undefined)}>
        {asked ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            className={alertClass}
            tone={asked.kind === "save" ? "primary" : "danger"}
            title={t(`apps.phone.copies.${asked.kind}Title`)}
            description={
              asked.kind === "save"
                ? t("apps.phone.copies.saveText")
                : asked.kind === "beginEmpty"
                  ? t("apps.phone.copies.beginEmptyText")
                  : t(`apps.phone.copies.${asked.kind}Text`, { time: momentOf(asked.of.created, now) })
            }
            confirmLabel={t(
              asked.kind === "save"
                ? "apps.phone.copies.saveDo"
                : asked.kind === "beginEmpty"
                  ? "apps.phone.copies.beginEmpty"
                  : asked.kind === "restore"
                    ? "apps.phone.copies.restore"
                    : "common.action.delete",
            )}
            onConfirm={confirm}
          />
        ) : null}
      </AlertDialog>
    </>
  )
}
