import { AlertDialog, AlertDialogContent, LoadError, Skeleton } from "@popcan/ui"
import { useEffect, useState } from "react"
import {
  backupsKeyGet,
  backupsOwnCreate,
  backupsOwnDelete,
  backupsOwnList,
  backupsOwnPin,
  backupsOwnRestoreCancel,
  backupsOwnStatus,
  backupsPlacesList,
  backupsPlanGet,
  backupsPlanPut,
  backupsStatus,
  machinesList,
  systemRestart,
  systemRestartState,
  type BackupStatus,
  type BackupPlace,
  type OwnBackup,
  type OwnBackupStatus,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import type { RouteProps } from "../../routes"
import { PageShell } from "../../shell/page-shell"
import { followed, newestContents, readBack, splitDone, weeklyMiss, wholeIn } from "../backups-model"
import { toPhone } from "../phone-back"
import { phonePath } from "../phone-view"
import { machinesOn } from "../machines/model"
import { serverAppPath } from "../server-apps/paths"
import { ask } from "./ask"
import { Act, alertClass, Column, momentOf, Note, Open, Rows, Section } from "./bits"
import { ChecksDialog } from "./checks"
import { ContentsDialog } from "./contents"
import { CopiedLine } from "./copied"
import { useAppCopies } from "./apps"
import { BackupsHero, nextText, WorkLine } from "./hero"
import { KeyDialogs, KeyRows, showKey, type KeyAsk } from "./key"
import { BackupList, BrokenList } from "./list"
import { MovePage, MOVE_PATH, SuggestedPlaces } from "./moving"
import { PlaceDialog, PlaceForm, PlaceRows } from "./places"
import { PartsDialog, PartWorks } from "./parts"
import { PlanDialog, planOf } from "./plan"
import { readFailed, readRestored, writeFailed, writeRestored, writeSuggested } from "./restored"
import { RestoreDialog } from "./restore"
import { onWay, TROUBLE } from "./words"

const SLOW = 15_000
const FAST = 2_000
const PATH = "/backups"
const LIST = "/backups/popcan"
const OWN_PARTS = ["skill", "page"] as const
/** Among the parts of a backup that has the recordings of calls. */
const RECORDINGS = "recordings"

async function everyBackup(): Promise<{ items: OwnBackup[] }> {
  const items: OwnBackup[] = []
  let cursor: string | undefined
  do {
    // oxlint-disable-next-line no-await-in-loop
    const page = await backupsOwnList(cursor ? { limit: 200, cursor } : { limit: 200 })
    items.push(...page.items)
    cursor = page.next
  } while (cursor)
  return { items }
}

type Asked =
  | { kind: "restore" | "delete" | "part"; of: OwnBackup }
  | { kind: "contents"; of?: OwnBackup; back?: boolean }
  | { kind: "place" | "change"; id: string; again?: boolean }
  | { kind: "add" | "plan" | "checks" | "restart" }

function Things({
  st,
  good,
  places,
  phone,
  now,
}: {
  st: OwnBackupStatus
  good: OwnBackup | undefined
  places: readonly BackupPlace[]
  phone: BackupStatus | undefined
  now: number
}) {
  const whole = good ? wholeIn(good).length : 0
  const miss = phone && weeklyMiss(phone)
  const bad = miss === "noRoom" || miss === "failed" ? t(`backups.phone.${miss}`) : undefined
  const lastOf = (at: number | undefined) =>
    at ? t("backups.phone.last", { time: momentOf(at, now) }) : t("backups.phone.noCopies")
  const apps = useAppCopies()
  return (
    <Section title={t("backups.things.title")}>
      <Rows>
        <Open
          label={t("backups.things.popcan")}
          hint={[
            st.next ? nextText(st.next, now, "next") : t("backups.preset.off"),
            whole > 0 && t("backups.spot.in", { count: whole }),
            good && onWay(good, places),
          ]
            .filter(Boolean)
            .join(" · ")}
          value={lastOf(st.lastGood)}
          href={LIST}
        />
        {phone ? (
          <Open
            label={t("backups.phone.title")}
            hint={
              bad ? (
                <span className="text-warn">{bad}</span>
              ) : (
                t(
                  !phone.devicesReady
                    ? "backups.phone.none"
                    : phone.first
                      ? "backups.phone.first"
                      : "backups.phone.line",
                )
              )
            }
            value={phone.devicesReady ? lastOf(phone.phoneCopy) : undefined}
            href={phonePath("copies")}
          />
        ) : null}
        {apps.map((a) => (
          <Open
            key={a.id}
            label={<bdi>{a.title}</bdi>}
            hint={
              a.failed ? (
                <span className="text-warn">{t("backups.phone.failed")}</span>
              ) : (
                t(a.off ? "backups.preset.off" : "backups.things.app")
              )
            }
            value={a.known ? lastOf(a.last) : undefined}
            href={serverAppPath(a.id, "copies")}
          />
        ))}
      </Rows>
    </Section>
  )
}

export default function Page(props: Partial<RouteProps>) {
  return props.match?.params["thing"] === "move" ? <MovePage /> : <BackupsPage {...props} />
}

function BackupsPage({ match }: Partial<RouteProps>) {
  const listed = match?.params["thing"] === "popcan"
  const now = useNow(30_000)
  const [quick, setQuick] = useState(false)
  const [restarting, setRestarting] = useState<number>()
  const pace = quick || restarting !== undefined ? FAST : SLOW
  const status = useQuery("backups-own-status", () => backupsOwnStatus(), pace)
  const list = useQuery("backups-own", everyBackup, pace)
  const places = useQuery("backups-places", () => backupsPlacesList(), pace)
  const key = useQuery("backups-key", () => backupsKeyGet(), pace)
  const plan = useQuery("backups-plan", () => backupsPlanGet())
  const phone = useQuery("backups-status", () => backupsStatus(), SLOW)
  const restart = useQuery("system-restart", () => systemRestartState(), pace)
  const settings = useSettings()
  const several = machinesOn(settings)
  const [restored, setRestored] = useState(readRestored)
  const [read, setRead] = useState(() => readFailed("own"))
  const [keyAsk, setKeyAsk] = useState<KeyAsk>()
  const wanted = match?.query.get("disk") ?? undefined
  const [asked, setAsked] = useState<Asked | undefined>(wanted ? { kind: "add" } : undefined)
  const choosing = asked?.kind === "add" || asked?.kind === "change"
  const servers = useQuery(`backups-servers:${several && choosing}`, () =>
    several && choosing ? machinesList() : Promise.resolve([]),
  )
  const [busy, setBusy] = useState(false)
  const [turn, setTurn] = useState(0)

  const st = status.data
  const all = places.data
  const items = list.data?.items ?? []
  const started = restart.data?.started
  const working = Boolean(st?.restoring ?? st?.work) || items.some((b) => b.status === "running")
  const elsewhere = all?.items.flatMap((p) => (p.work && p.work.kind !== "backup" ? [p.work] : [])) ?? []
  const lively = working || all?.items.some((p) => p.work) === true
  if (quick !== lively) setQuick(lively)

  const pending = st?.pendingRestore
  const kept = st ? followed(restored, pending, started, (restart.updated ?? 0) > (status.updated ?? 0)) : restored
  if (kept !== restored) setRestored(kept)
  useEffect(() => writeRestored(restored), [restored])
  useEffect(() => {
    if (!listed && all && all.suggested.length > 0) writeSuggested(all.suggested)
  }, [listed, all])
  useEffect(() => {
    if (restarting !== undefined && started !== undefined && started !== restarting) window.location.reload()
  }, [restarting, started])

  const reload = () => {
    for (const q of [status, list, places, key, plan]) q.reload()
  }
  const run = (what: () => Promise<unknown>) => void ask(what).finally(reload)
  const close = () => {
    setAsked(undefined)
    if (wanted) navigate(PATH, true)
  }
  const { done, broken } = splitDone(items)
  const shown = items.filter((b) => b.status === "done" || b.status === "deleting")
  const held = working || pending !== undefined || busy
  const waits = st?.work !== undefined && !["restore", "move", "start-over"].includes(st.work.kind)
  const own = Boolean(st?.restoring) || (st?.work !== undefined && !waits) || items.some((b) => b.status === "running")
  const work = st?.work && st.work.kind !== "backup" && st.work.kind !== "restore" ? st.work : undefined
  const placeOf =
    asked?.kind === "place" || asked?.kind === "change" ? all?.items.find((p) => p.id === asked.id) : undefined
  const needs = [status, list, places, key, plan]
  const failed = needs.find((q) => q.error && !q.data)
  const readAt = all && readBack(all.items)
  const tried = all?.items.find((p) => p.trial?.error)?.trial
  const badTrial = tried && t("backups.check.trialBad", { time: momentOf(tried.at, now) })
  const low = phone.data?.free !== undefined && phone.data.free < Math.max(st?.needed ?? 0, phone.data.phoneNeeded ?? 0)
  const free = st?.free === undefined ? undefined : t("backups.phone.free", { size: bytes(st.free) })

  const main =
    st && list.data && all && key.data && plan.data ? (
      <>
        <BackupsHero
          st={st}
          items={items}
          places={all.items}
          placesBroken={all.broken}
          plan={plan.data}
          phone={phone.data}
          restart={restart.data}
          restarting={restarting !== undefined}
          restored={restored}
          read={read}
          busy={own || pending !== undefined || busy}
          now={now}
          onBackUp={() => {
            setBusy(true)
            run(() => backupsOwnCreate().finally(() => setBusy(false)))
          }}
          onRestart={() => setAsked({ kind: "restart" })}
          onCancelRestore={() =>
            run(async () => {
              await backupsOwnRestoreCancel()
              setRestored(undefined)
            })
          }
          onSeen={() => setRestored(undefined)}
          onRead={() => {
            const at = st.lastRestore?.finished ?? 0
            writeFailed("own", at)
            setRead(at)
          }}
          onSaveKey={() => showKey(setKeyAsk)}
          onPutKey={() => setKeyAsk({ kind: "put" })}
          onStartOver={() => setKeyAsk({ kind: "over" })}
          onTurnOn={() =>
            run(() =>
              backupsPlanPut({ preset: "light", schedule: plan.data!.schedule, places: [...plan.data!.places] }),
            )
          }
          onPlace={(p) => setAsked({ kind: "place", id: p.id })}
          onAddPlace={() => setAsked({ kind: "add" })}
        />
        {restarting === undefined ? (
          <>
            <CopiedLine of={st.copied} now={now} />
            {(work ? [work, ...elsewhere] : elsewhere).map((w) => (
              <WorkLine key={w.place ?? w.kind} work={w} places={all.items} />
            ))}
            {st.appFiles ? (
              <p role="status" className="border-y border-border py-3.5 text-sm">
                {t("backups.restore.appsWaiting", { count: st.appFiles })}
              </p>
            ) : null}
            <SuggestedPlaces places={all.suggested} onChanged={reload} />
            <Things st={st} good={done[0]} places={all.items} phone={phone.data} now={now} />
            <PlaceRows
              places={all}
              onOpen={(p) => setAsked({ kind: "place", id: p.id })}
              onAdd={() => setAsked({ kind: "add" })}
            />
            <KeyRows facts={key.data} places={all.items} onAsk={setKeyAsk} />
            <Section title={t("backups.more.title")}>
              <Rows>
                <Open
                  label={t("backups.plan.title")}
                  value={planOf(plan.data)}
                  onOpen={() => setAsked({ kind: "plan" })}
                />
                {st.count > 0 ? (
                  <Open
                    label={t("backups.check.title")}
                    hint={badTrial ? <span className="text-warn">{badTrial}</span> : undefined}
                    value={readAt ? t("backups.check.on", { date: shortDate(readAt) }) : t("backups.check.never")}
                    onOpen={() => setAsked({ kind: "checks" })}
                  />
                ) : null}
                <Open label={t("backups.move.row")} hint={t("backups.move.rowHint")} href={MOVE_PATH} />
                <Open label={t("backups.contents.title")} onOpen={() => setAsked({ kind: "contents" })} />
                <Open
                  label={t("backups.phone.space")}
                  hint={t("backups.phone.spaceHint")}
                  value={low ? <span className="text-warn">{free}</span> : free}
                  href={phonePath("space")}
                />
              </Rows>
            </Section>
          </>
        ) : null}
      </>
    ) : null

  const backups =
    main && st ? (
      <>
        {st.work ? <WorkLine work={st.work} places={all?.items ?? []} /> : null}
        <PartWorks kinds={OWN_PARTS} turn={turn} />
        {shown.length > 0 ? (
          <BackupList
            backups={shown}
            places={all?.items ?? []}
            size={st.bytes}
            busy={held}
            now={now}
            onRestore={(of) => setAsked({ kind: "restore", of })}
            onContents={(of) => setAsked({ kind: "contents", of })}
            onPart={(of) => setAsked({ kind: "part", of })}
            onPin={(b) => run(() => backupsOwnPin({ id: b.id }, { pinned: !b.pinned }))}
            onDelete={(of) => setAsked({ kind: "delete", of })}
          />
        ) : (
          <Section title={t("backups.list.title")}>
            <Note>{t("backups.empty.title")}</Note>
          </Section>
        )}
        <BrokenList
          items={broken}
          now={now}
          hint={t("backups.broken.hint")}
          why={(b) => t(TROUBLE[b.error ?? "failed"])}
          onDelete={(b) => run(() => backupsOwnDelete({ id: b.id }))}
        />
      </>
    ) : null

  return (
    <PageShell
      section="backups"
      pageKey={listed ? "popcan" : "all"}
      {...(listed
        ? {
            title: t("backups.things.popcan"),
            backLabel: t("shell.section.backups"),
            onBack: () => navigate(PATH),
            actions: (
              <Act variant="neutral" disabled={!st || held} onClick={() => run(() => backupsOwnCreate())}>
                {t("backups.page.backUpNow")}
              </Act>
            ),
          }
        : toPhone)}
    >
      <Column>
        {failed ? <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={reload} /> : null}
        {(listed ? backups : main) ?? (failed ? null : <Skeleton className="h-40 w-full rounded-xl" />)}
      </Column>
      <KeyDialogs ask={keyAsk} facts={key.data} onAsk={setKeyAsk} onChanged={reload} />
      {asked?.kind === "restore" ? (
        <RestoreDialog
          of={asked.of}
          places={all?.items ?? []}
          now={now}
          onContents={() => setAsked({ kind: "contents", of: asked.of, back: true })}
          onStarted={() => {
            const { id, created } = asked.of
            const next = started === undefined ? undefined : { id, created, started }
            setRestored(next)
            writeRestored(next)
            close()
            reload()
            navigate(PATH)
          }}
          onClose={close}
        />
      ) : null}
      {asked?.kind === "contents" ? (
        <ContentsDialog
          of={asked.of}
          newest={newestContents(items)}
          places={all?.items ?? []}
          sound={asked.of ? asked.of.parts.includes(RECORDINGS) : (plan.data?.sound ?? false)}
          now={now}
          onClose={() => (asked.back && asked.of ? setAsked({ kind: "restore", of: asked.of }) : close())}
        />
      ) : null}
      {asked?.kind === "part" ? (
        <PartsDialog of={asked.of} now={now} onStarted={() => setTurn(turn + 1)} onClose={close} />
      ) : null}
      {asked?.kind === "plan" && plan.data ? (
        <PlanDialog
          plan={plan.data}
          places={all?.items ?? []}
          phone={phone.data?.devicesReady ?? false}
          sound={st?.soundBytes}
          s={settings}
          onSaved={reload}
          onClose={close}
        />
      ) : null}
      {asked?.kind === "checks" && all ? (
        <ChecksDialog places={all.items} work={st?.work} busy={held} now={now} onStarted={reload} onClose={close} />
      ) : null}
      {asked?.kind === "place" && placeOf ? (
        <PlaceDialog
          place={placeOf}
          fixed={all?.broken ?? false}
          oldKey={key.data?.change?.places.some((p) => p.place === placeOf.id && !p.done) ?? false}
          now={now}
          onChange={() => setAsked({ kind: "change", id: placeOf.id })}
          onAgain={() => setAsked({ kind: "change", id: placeOf.id, again: true })}
          onChanged={reload}
          onClose={close}
        />
      ) : null}
      {asked?.kind === "add" || (asked?.kind === "change" && placeOf) ? (
        <PlaceForm
          of={placeOf}
          again={asked.kind === "change" && asked.again}
          disk={asked.kind === "add" ? wanted : undefined}
          phone={all?.phone}
          machines={servers.data?.filter((m) => !m.main && m.state === "works")}
          onSaved={() => {
            close()
            reload()
          }}
          onClose={close}
        />
      ) : null}
      <AlertDialog open={asked?.kind === "restart" || asked?.kind === "delete"} onOpenChange={(o) => !o && close()}>
        {asked?.kind === "delete" ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            className={alertClass}
            title={t("backups.delete.title")}
            description={t("backups.own.deleteText")}
            confirmLabel={t("common.action.delete")}
            onConfirm={() => run(() => backupsOwnDelete({ id: asked.of.id }))}
          />
        ) : asked?.kind === "restart" ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            className={alertClass}
            tone="primary"
            title={t("backups.restart.title")}
            description={t("backups.restart.text")}
            confirmLabel={t("backups.restart.do")}
            onConfirm={() => {
              if (started === undefined) return
              void ask(async () => {
                await systemRestart()
                setRestarting(started)
              }).then((ok) => {
                if (!ok) restart.reload()
              })
            }}
          />
        ) : null}
      </AlertDialog>
    </PageShell>
  )
}
