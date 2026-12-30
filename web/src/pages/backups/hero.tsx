import { BackupStrip, dayIndexOf, Progress } from "@popcan/ui"
import type { ReactNode } from "react"
import type {
  AdminRestart,
  BackupPlace,
  BackupPlan,
  BackupStatus,
  BackupWork,
  OwnBackup,
  OwnBackupStatus,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, clock, shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { attemptsOf, badPlace, badRestore, heroOf, nextDay, splitDone, type Restored } from "../backups-model"
import { phonePath } from "../phone-view"
import { settingsPath } from "../settings/map"
import { Act, Command, Hero, momentOf, RESTART } from "./bits"
import { blockedText, nameIn, placeName, RESTORING, TROUBLE, troubleText, WORK } from "./words"

const DAYS = 7

export interface HeroActions {
  onBackUp: () => void
  onRestart: () => void
  onCancelRestore: () => void
  onSeen: () => void
  onRead: () => void
  onSaveKey: () => void
  onPutKey: () => void
  onStartOver: () => void
  onTurnOn: () => void
  onPlace: (p: BackupPlace) => void
  onAddPlace: () => void
}

export interface HeroProps extends HeroActions {
  st: OwnBackupStatus
  items: readonly OwnBackup[]
  places: readonly BackupPlace[]
  placesBroken: boolean
  plan: BackupPlan | undefined
  phone: BackupStatus | undefined
  restart: AdminRestart | undefined
  restarting: boolean
  restored: Restored | undefined
  read: number
  busy: boolean
  now: number
}

const thin = "h-1.5"

export function nextText(at: number, now: number, of: "next" | "empty"): string {
  const day = nextDay(at, now)
  return t(`backups.hero.${of}.${day}`, { time: day === "other" ? `${shortDate(at)}, ${clock(at)}` : clock(at) })
}

function Strip({ items, now }: { items: readonly OwnBackup[]; now: number }) {
  const today = dayIndexOf(now, -new Date(now).getTimezoneOffset())
  return (
    <div className="grid gap-1.5 pt-1">
      <BackupStrip
        {...kitProps.backupStrip}
        label={t("backups.strip.label")}
        attempts={attemptsOf(items)}
        today={today}
        days={DAYS}
        className="h-4 gap-1.5 [&>span]:h-1.5! [&>span]:rounded-full! [&>span]:shadow-none!"
      />
      <div aria-hidden className="flex justify-between text-xs text-muted-foreground">
        <span>{shortDate(now / 1000 - (DAYS - 1) * 86_400)}</span>
        <span>{t("backups.strip.today")}</span>
      </div>
    </div>
  )
}

const percentOf = (progress: number | undefined) =>
  progress === undefined ? undefined : t("backups.hero.percent", { percent: String(progress) })

const Bar = ({ label, progress }: { label: string; progress?: number }) => (
  <Progress value={progress ?? null} valueText={percentOf(progress)} label={label} className={thin} />
)

/** Work on the backups that the first sentence does not speak about. */
export function WorkLine({ work, places }: { work: BackupWork; places: readonly BackupPlace[] }) {
  const label = t(WORK[work.kind], { place: nameIn(places, work.place) })
  return (
    <div className="grid gap-2.5 border-y border-border py-3.5">
      <p role="status" className="text-sm">
        {label}
      </p>
      <Bar label={label} progress={work.progress} />
    </div>
  )
}

function awayText(p: BackupPlace, places: readonly BackupPlace[], now: number): string {
  if ((p.error === "away" || p.error === "slow") && p.since) {
    const here = places.some((x) => x.kind === "here" && x.used && !x.error)
    if (!here && places.some((x) => x.used && !x.error)) return t(TROUBLE[p.error])
    return t(here ? "backups.places.away" : "backups.places.awayOnly", {
      place: placeName(p),
      time: momentOf(p.since, now),
    })
  }
  return troubleText(p.error ?? "failed", p.kind)
}

/** Where the backups stand now, or the step a restore is at. */
export function BackupsHero(p: HeroProps) {
  const { st, items, places, now, busy, restored } = p
  const kind = p.restarting ? "restarting" : heroOf({ ...p, started: p.restart?.started })
  const { done, broken } = splitDone(items)
  const [good] = done
  const goodAt = good ? momentOf(good.created, now) : ""
  const strip = good || broken.length > 0 ? <Strip items={items} now={now} /> : undefined
  const lastGood = good ? <p>{t("backups.hero.lastGood", { time: goodAt })}</p> : null
  const next = st.next ? <p>{nextText(st.next, now, "next")}</p> : null
  const backUp = (first = true) => (
    <Act variant={first ? "neutral" : "ghost"} disabled={busy} onClick={p.onBackUp}>
      {t("backups.page.backUpNow")}
    </Act>
  )
  const makeRoom = (
    <Act variant="neutral" onClick={() => navigate(phonePath("space"))}>
      {t("backups.hero.makeRoom")}
    </Act>
  )
  const timeOf = (id: string) => {
    const at = items.find((b) => b.id === id)?.created ?? (restored?.id === id ? restored.created : undefined)
    return at === undefined ? "" : momentOf(at, now)
  }

  switch (kind) {
    case "restarting":
      return (
        <Hero title={t("backups.hero.restarting")} below={<Bar label={t("backups.hero.restarting")} />}>
          <p>{t("backups.hero.restartingText")}</p>
        </Hero>
      )
    case "restoring": {
      const { id = "", step = "copy", progress, place } = st.restoring ?? {}
      const title = t(RESTORING[step], { place: nameIn(places, place) })
      return (
        <Hero title={title} below={<Bar label={title} progress={progress} />}>
          <p>
            {step === "copy" ? t("backups.hero.copyFirstText") : t("backups.hero.preparingText", { time: timeOf(id) })}
          </p>
        </Hero>
      )
    }
    case "ready": {
      const byHand = p.restart?.possible === false
      const skipped = st.lastRestore?.id === st.pendingRestore ? st.lastRestore?.copySkipped : undefined
      const kept = st.lastRestore?.id === st.pendingRestore && Boolean(st.lastRestore?.copy)
      return (
        <Hero
          title={t(byHand ? "backups.hero.readyByHand" : "backups.hero.ready")}
          status="warn"
          below={byHand ? <Command text={RESTART} /> : undefined}
          actions={
            <>
              {byHand ? null : (
                <Act variant="neutral" disabled={!p.restart || p.restart.busy !== undefined} onClick={p.onRestart}>
                  {t("backups.hero.restart")}
                </Act>
              )}
              <Act onClick={p.onCancelRestore}>{t("backups.restore.cancel")}</Act>
            </>
          }
        >
          <p>{t("backups.hero.readyText", { time: timeOf(st.pendingRestore ?? "") })}</p>
          <p>{t("backups.hero.anyRestart")}</p>
          {skipped ? (
            <p>
              {t("backups.hero.notKept")} {t(TROUBLE[skipped])}
            </p>
          ) : null}
          {kept ? <p>{t("backups.hero.kept")}</p> : null}
          {p.restart?.busy ? <p>{t(`backups.hero.busy.${p.restart.busy}`)}</p> : null}
          {byHand ? <p>{t("backups.hero.byHandText")}</p> : null}
        </Hero>
      )
    }
    case "restored":
      return (
        <Hero
          title={t("backups.hero.restored", { time: restored ? momentOf(restored.created, now) : "" })}
          status="ok"
          actions={
            <Act variant="neutral" onClick={p.onSeen}>
              {t("common.action.done")}
            </Act>
          }
        >
          <p>{t("backups.hero.restoredPhone")}</p>
          {st.lastRestore?.copy ? <p>{t("backups.hero.restoredCopy")}</p> : null}
          {st.lastRestore?.readableUntil ? (
            <p>{t("backups.hero.restoredReadable", { time: momentOf(st.lastRestore.readableUntil, now) })}</p>
          ) : null}
          <p>{t("backups.hero.restoredWeek")}</p>
        </Hero>
      )
    case "running":
      return (
        <Hero
          title={t("backups.hero.running")}
          actions={busy ? undefined : backUp(false)}
          below={
            <Bar
              label={t("backups.hero.running")}
              progress={(st.work ?? places.find((x) => x.work?.kind === "backup")?.work)?.progress}
            />
          }
        >
          <p>{t("backups.hero.runningText")}</p>
        </Hero>
      )
    case "restoreFailed": {
      const error = badRestore(st.lastRestore, p.read)?.error ?? "failed"
      const room = error === "no-space"
      return (
        <Hero
          title={t("backups.hero.restoreFailed")}
          status="error"
          actions={
            <>
              {room ? makeRoom : null}
              <Act variant={room ? "ghost" : "neutral"} onClick={p.onRead}>
                {t("common.action.close")}
              </Act>
            </>
          }
        >
          <p>
            {t(TROUBLE[error])} {t("backups.restoring.unchanged")}
          </p>
        </Hero>
      )
    }
    case "blocked": {
      const why = st.blocked ?? "failed"
      return (
        <Hero
          title={t("backups.blocked.title")}
          status="error"
          below={strip}
          actions={
            why === "key" ? (
              <>
                <Act variant="neutral" onClick={p.onPutKey}>
                  {t("backups.own.key.putBack")}
                </Act>
                <Act onClick={p.onStartOver}>{t("backups.own.over.do")}</Act>
              </>
            ) : why === "engine" ? (
              <Act variant="neutral" onClick={() => navigate(settingsPath("system"))}>
                {t("backups.hero.server")}
              </Act>
            ) : why === "no-space" ? (
              makeRoom
            ) : undefined
          }
        >
          <p>{t(blockedText(why))}</p>
          {lastGood}
        </Hero>
      )
    }
    case "placesBroken":
      return (
        <Hero title={t("backups.blocked.placesTitle")} status="error" below={strip} actions={backUp()}>
          <p>{t("backups.blocked.places")}</p>
          {lastGood}
        </Hero>
      )
    case "failed": {
      const error = broken[0]?.error ?? "failed"
      const room = error === "no-space"
      return (
        <Hero
          title={t("backups.hero.failed")}
          status="error"
          below={strip}
          actions={
            <>
              {room ? makeRoom : null}
              {backUp(!room)}
            </>
          }
        >
          <p>{t(TROUBLE[error])}</p>
          {lastGood}
        </Hero>
      )
    }
    case "empty":
      return (
        <Hero title={t("backups.empty.title")} actions={backUp()}>
          <p>
            {st.first
              ? t(`backups.hero.empty.${st.first}`)
              : st.next
                ? nextText(st.next, now, "empty")
                : t("backups.hero.empty.off")}
          </p>
        </Hero>
      )
    case "unsaved":
      return (
        <Hero
          title={t("backups.hero.unsaved")}
          status="warn"
          below={strip}
          actions={
            <>
              <Act variant="neutral" onClick={p.onSaveKey}>
                {t("backups.hero.save")}
              </Act>
              {backUp(false)}
            </>
          }
        >
          <p>{t("backups.hero.unsavedText")}</p>
        </Hero>
      )
    case "place": {
      const bad = badPlace(places)
      if (!bad) return null
      const away = bad.error === "away" || bad.error === "slow"
      return (
        <Hero
          title={t(away ? "backups.hero.placeAway" : "backups.hero.placeBad", { place: placeName(bad) })}
          status="warn"
          below={strip}
          actions={
            <>
              <Act variant="neutral" onClick={() => p.onPlace(bad)}>
                {t("backups.hero.look")}
              </Act>
              {backUp(false)}
            </>
          }
        >
          <p>{awayText(bad, places, now)}</p>
          {lastGood}
        </Hero>
      )
    }
    case "off":
      return (
        <Hero
          title={t("backups.hero.off")}
          status="warn"
          below={strip}
          actions={
            <>
              <Act variant="neutral" onClick={p.onTurnOn}>
                {t("backups.hero.turnOn")}
              </Act>
              {backUp(false)}
            </>
          }
        >
          <p>{t("backups.hero.offText", { time: goodAt })}</p>
        </Hero>
      )
    case "unread":
      return (
        <Hero
          title={t("backups.own.unread", { count: good?.unread ?? 0 })}
          status="warn"
          below={strip}
          actions={backUp()}
        >
          {next}
        </Hero>
      )
    case "oneDisk":
      return (
        <Hero
          title={t("backups.hero.ok", { time: goodAt })}
          status="warn"
          below={strip}
          actions={
            <>
              <Act variant="neutral" onClick={p.onAddPlace}>
                {t("backups.places.add")}
              </Act>
              {backUp(false)}
            </>
          }
        >
          <p>{t("backups.places.oneDisk")}</p>
          {next}
        </Hero>
      )
    case "noPhone":
      return (
        <Hero
          title={t("backups.hero.noPhone", { time: goodAt })}
          status="warn"
          below={strip}
          actions={
            <>
              {makeRoom}
              {backUp(false)}
            </>
          }
        >
          <Sizes st={p.phone}>{t("backups.hero.noPhoneText")}</Sizes>
          {p.phone?.phoneCopy ? <p>{t("backups.hero.phoneLast", { time: momentOf(p.phone.phoneCopy, now) })}</p> : null}
        </Hero>
      )
    default:
      return (
        <Hero title={t("backups.hero.ok", { time: goodAt })} status="ok" below={strip} actions={backUp()}>
          {next}
        </Hero>
      )
  }
}

function Sizes({ st, children }: { st: BackupStatus | undefined; children: ReactNode }) {
  return (
    <p>
      {children}{" "}
      {st?.free !== undefined && st.phoneNeeded && st.free < st.phoneNeeded
        ? t("backups.hero.noPhoneSizes", { free: bytes(st.free), needed: bytes(st.phoneNeeded) })
        : null}
    </p>
  )
}
