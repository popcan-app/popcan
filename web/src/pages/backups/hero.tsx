import { BackupStrip, dayIndexOf, Progress } from "@popcan/ui"
import type { ReactNode } from "react"
import type { AdminRestart, BackupItem, BackupStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, clock, shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { attemptsOf, badRestore, heroOf, nextDay, splitDone, type HeroKind, type Restored } from "../backups-model"
import { phonePath } from "../phone-view"
import { Act, Command, Hero, momentOf, RESTART } from "./bits"

const DAYS = 7
const FAILED = { "no-space": "failedRoom", "too-large": "failedLarge", interrupted: "failedCut" } as const
const RESTORE = {
  failed: "failed",
  "no-space": "noSpace",
  damaged: "damaged",
  newer: "newer",
  older: "older",
  key: "key",
  interrupted: "interrupted",
} as const
const NOT_KEPT = { "no-space": "noSpace", failed: "failed", key: "key" } as const

export interface HeroActions {
  onBackUp: () => void
  onRestore: (b: BackupItem) => void
  onRestart: () => void
  onCancelRestore: () => void
  onSeen: () => void
  onRead: () => void
  onSaveKey: () => void
  onNewKey: () => void
  onTurnOn: () => void
}

export interface HeroProps extends HeroActions {
  st: BackupStatus
  items: readonly BackupItem[]
  restart: AdminRestart | undefined
  restarting: boolean
  restored: Restored | undefined
  read: number
  busy: boolean
  now: number
}

const thin = "h-1.5"

function nextText(at: number, now: number, of: "next" | "empty"): string {
  const day = nextDay(at, now)
  return t(`backups.hero.${of}.${day}`, { time: day === "other" ? `${shortDate(at)}, ${clock(at)}` : clock(at) })
}

function Strip({ items, now }: { items: readonly BackupItem[]; now: number }) {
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

/** Where the backups stand now, or the step a restore is at. */
export function BackupsHero(p: HeroProps) {
  const { st, items, now, busy, restored } = p
  const kind: HeroKind | "restarting" = p.restarting
    ? "restarting"
    : heroOf({ st, items, restored, started: p.restart?.started, read: p.read })
  const { done, broken } = splitDone(items)
  const [good] = done
  const goodAt = good ? momentOf(good.created, now) : ""
  const strip = good || broken.length > 0 ? <Strip items={items} now={now} /> : undefined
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
        <Hero
          title={t("backups.hero.restarting")}
          below={<Progress value={null} label={t("backups.hero.restarting")} className={thin} />}
        >
          <p>{t("backups.hero.restartingText")}</p>
        </Hero>
      )
    case "copyFirst":
      return (
        <Hero
          title={t("backups.hero.copyFirst")}
          below={<Progress value={null} label={t("backups.hero.copyFirst")} className={thin} />}
        >
          <p>{t("backups.hero.copyFirstText")}</p>
        </Hero>
      )
    case "preparing": {
      const { id = "", progress } = st.restoring ?? {}
      const percent = progress === undefined ? undefined : t("backups.hero.percent", { percent: String(progress) })
      return (
        <Hero
          title={t("backups.hero.preparing")}
          below={
            <Progress
              value={progress ?? null}
              valueText={percent}
              label={t("backups.hero.preparing")}
              className={thin}
            />
          }
        >
          <p>
            {t("backups.hero.preparingText", { time: timeOf(id) })} {percent}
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
          {skipped ? <p>{t(`backups.hero.notKept.${NOT_KEPT[skipped]}`)}</p> : null}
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
          <p>{t(restored?.foreign ? "backups.hero.restoredForeign" : "backups.hero.restoredPhone")}</p>
          <p>{t("backups.hero.restoredWeek")}</p>
        </Hero>
      )
    case "running":
      return (
        <Hero
          title={t("backups.hero.running")}
          below={<Progress value={null} label={t("backups.hero.running")} className={thin} />}
        >
          <p>{t("backups.hero.runningText")}</p>
        </Hero>
      )
    case "restoreFailed": {
      const error = badRestore(st.lastRestore, p.read)?.error ?? "failed"
      return (
        <Hero
          title={t("backups.hero.restoreFailed")}
          status="error"
          actions={
            <>
              {error === "no-space" ? makeRoom : null}
              <Act variant={error === "no-space" ? "ghost" : "neutral"} onClick={p.onRead}>
                {t("common.action.close")}
              </Act>
            </>
          }
        >
          <p>{t(`backups.restore.error.${RESTORE[error]}`)}</p>
        </Hero>
      )
    }
    case "stopped":
      return (
        <Hero
          title={t("backups.hero.stopped")}
          status="error"
          below={strip}
          actions={
            <Act variant="neutral" onClick={p.onNewKey}>
              {t("backups.key.new.confirm")}
            </Act>
          }
        >
          <p>{t("backups.hero.stoppedText")}</p>
          {good ? (
            <p>{t(good.keyHere ? "backups.hero.lastGood" : "backups.hero.stoppedLast", { time: goodAt })}</p>
          ) : null}
        </Hero>
      )
    case "failed": {
      const error = broken[0]?.error ?? ""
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
          <p>
            {t(
              Object.hasOwn(FAILED, error)
                ? `backups.hero.${FAILED[error as keyof typeof FAILED]}`
                : "backups.hero.failedPlain",
            )}{" "}
            {good ? t("backups.hero.lastGood", { time: goodAt }) : null}
          </p>
        </Hero>
      )
    }
    case "once":
      return (
        <Hero title={t("backups.hero.once")} status="warn" actions={backUp()}>
          <p>{t("backups.hero.onceText")}</p>
        </Hero>
      )
    case "foreign":
      return (
        <Hero
          title={t("backups.hero.foreign")}
          actions={
            <>
              <Act variant="neutral" disabled={busy} onClick={() => good && p.onRestore(good)}>
                {t("backups.hero.foreignDo")}
              </Act>
              {backUp(false)}
            </>
          }
        >
          <p>{t("backups.hero.foreignText")}</p>
        </Hero>
      )
    case "empty":
      return (
        <Hero title={t("backups.empty.title")} actions={backUp()}>
          <p>{st.next ? nextText(st.next, now, "empty") : t("backups.hero.empty.off")}</p>
        </Hero>
      )
    case "unsaved": {
      const key = st.keys.find((k) => k.current)
      const own = done.some((b) => b.keyId === key?.id)
      return (
        <Hero
          title={t(own ? "backups.hero.unsaved" : "backups.hero.unsavedNew")}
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
          <p>{t(own ? "backups.hero.unsavedText" : "backups.hero.unsavedNewText")}</p>
        </Hero>
      )
    }
    case "newKey":
      return (
        <Hero title={t("backups.hero.newKey")} status="warn" below={strip} actions={backUp()}>
          <p>{t("backups.hero.newKeyText")}</p>
        </Hero>
      )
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
          <Sizes st={st}>{t("backups.hero.noPhoneText")}</Sizes>
          {st.phoneCopy ? <p>{t("backups.hero.phoneLast", { time: momentOf(st.phoneCopy, now) })}</p> : null}
        </Hero>
      )
    default:
      return (
        <Hero title={t("backups.hero.ok", { time: goodAt })} below={strip} actions={backUp()}>
          {st.next ? <p>{nextText(st.next, now, "next")}</p> : null}
          <p>{t("backups.hero.apart")}</p>
        </Hero>
      )
  }
}

function Sizes({ st, children }: { st: BackupStatus; children: ReactNode }) {
  return (
    <p>
      {children}{" "}
      {st.free !== undefined && st.phoneNeeded
        ? t("backups.hero.noPhoneSizes", { free: bytes(st.free), needed: bytes(st.phoneNeeded) })
        : null}
    </p>
  )
}
