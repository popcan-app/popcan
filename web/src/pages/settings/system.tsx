import { cn, StatusDot, StatusLabel, type Status } from "@popcan/ui"
import { ChevronDown } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import {
  backupsOwnStatus,
  deviceGet,
  storageUsage,
  systemAbout,
  systemDoctor,
  systemRestartState,
  upkeepStatus,
  type AdminCheck,
  type AdminRestart,
  type AdminStopped,
} from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { attempt } from "../../lib/act"
import { bytes } from "../../lib/format"
import { restartPopcan } from "../../lib/restart"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { chatPath, runPath } from "../addresses"
import { downloadText } from "../apps-model"
import { phonePath } from "../phone-view"
import type { BodyProps } from "./body"
import { doctorName } from "./doctor"
import { settingsPath } from "./map"
import { DisksMark, useDisks } from "./disks-parts"
import { HolesMark, useHoles } from "./holes"
import { diskFull } from "./model"
import { Act, Ask, Group, OpenRow, PageRow, Row } from "./quiet"
import { saidWhen } from "./said"
import {
  machineOf,
  releaseHead,
  ReleaseLook,
  releaseText,
  SetupCommand,
  UpdateActs,
  UpdateRows,
  useRelease,
  useUpdates,
} from "./system-updates"
import { updateHead, type UpdateHead } from "./system-updates-model"

const RESTART_COMMAND = "podman restart popcan"

const DOT: Record<AdminCheck["status"], Status> = { ok: "ok", warn: "warn", fail: "error" }

/** The one warning the owner can do something about. The others hold for as long as the server has this hardware. */
const shortOfMemory = (checks: readonly AdminCheck[] | undefined) => checks?.find((c) => c.short)

function Health({ checks }: { checks: readonly AdminCheck[] }) {
  const bad = checks.filter((c) => c.status !== "ok")
  const worst: Status = bad.some((c) => c.status === "fail") ? "error" : bad.length > 0 ? "warn" : "ok"
  const [toggled, setToggled] = useState<boolean>()
  const open = toggled ?? (worst === "error" || shortOfMemory(checks) !== undefined)
  const list = useId()
  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={list}
        onClick={() => setToggled(!open)}
        className="flex min-h-13 w-full min-w-0 items-center gap-3 py-2.5 text-start focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        <span className="min-w-0 flex-1 text-sm font-medium">{t("settings.system.health")}</span>
        <StatusLabel status={worst}>
          {bad.length > 0
            ? t("settings.system.checksBad", { count: bad.length, total: checks.length })
            : t("settings.system.checksFine", { count: checks.length })}
        </StatusLabel>
        <ChevronDown
          aria-hidden
          className={cn(
            "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
            open && "rotate-180",
          )}
        />
      </button>
      <ul id={list} hidden={!open} className="grid min-w-0 gap-3 pt-1 pb-5 text-sm [&[hidden]]:hidden">
        {checks.map((c) => (
          <li
            key={c.id}
            className="grid min-w-0 grid-cols-[1rem_9rem_minmax(0,1fr)] items-baseline gap-x-2.5 max-md:grid-cols-[1rem_minmax(0,1fr)]"
          >
            <StatusDot status={DOT[c.status]} label={t(`settings.panel.doctor.status.${c.status}`)} />
            <span>{doctorName(c.id)}</span>
            <span dir="auto" className="[overflow-wrap:anywhere] text-muted-foreground max-md:col-start-2">
              {c.detail}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

interface HeadState {
  status: Status
  title: string
  text?: ReactNode
  action?: ReactNode
}

function SystemHead({ head, stopped }: { head: HeadState; stopped: AdminStopped[] }) {
  return (
    <section className="grid min-w-0 gap-4">
      <div className="grid min-w-0 gap-1.5" role="status">
        <h3 className="flex min-w-0 items-baseline gap-2.5 text-lg font-medium tracking-tight">
          <StatusDot status={head.status} label={null} className="-translate-y-px" />
          <span className="min-w-0 [overflow-wrap:anywhere]">{head.title}</span>
        </h3>
        {head.text && <p className="max-w-[60ch] ps-4.5 text-base text-muted-foreground">{head.text}</p>}
      </div>
      {stopped.length > 0 && (
        <ul className="grid min-w-0 gap-2 ps-4.5 text-sm">
          {stopped.map((x) => (
            <li key={`${x.kind}:${x.id}`} className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
              <span className="min-w-0 [overflow-wrap:anywhere]">
                {t(`settings.system.stopped.${x.kind}`, { title: x.title })}
              </span>
              <Act onClick={() => navigate(x.kind === "chat" ? chatPath(x.id) : runPath(x.id))}>
                {t("common.action.open")}
              </Act>
            </li>
          ))}
        </ul>
      )}
      {head.action && <div className="flex flex-wrap gap-2 ps-4.5">{head.action}</div>}
    </section>
  )
}

const restartHint = (st: AdminRestart, now: number): ReactNode =>
  !st.possible ? (
    <>
      {t("settings.system.restart.byHand")} <code className="font-mono select-all">{RESTART_COMMAND}</code>
    </>
  ) : st.busy ? (
    t(`settings.system.restart.busy.${st.busy}`)
  ) : (
    t("settings.system.since", { when: saidWhen(st.started, now) })
  )

const open = (page: "system/storage" | "system/night" | "system/log", label: MessageKey) => (
  <Act variant="neutral" onClick={() => navigate(settingsPath(page))}>
    {t(label)}
  </Act>
)

const DAY_SECONDS = 86_400

export function System({ s, now }: BodyProps) {
  const about = useQuery("settings-about", () => systemAbout()).data
  const checks = useQuery("settings-doctor", () => systemDoctor(), 60_000).data
  const usage = useQuery("settings-storage", () => storageUsage()).data
  const download = useQuery("device", () => deviceGet(), 30_000).data?.download
  const night = useQuery("settings-upkeep", () => upkeepStatus(), 60_000).data
  const backups = useQuery("backups-own-status", () => backupsOwnStatus()).data
  const { data: state, reload } = useQuery("system-restart", () => systemRestartState(), 30_000)
  const updates = useUpdates(now)
  const release = useRelease()
  const holes = useHoles().data
  const disks = useDisks().data
  const [asking, setAsking] = useState(false)

  const machine = machineOf(updates.machines)
  const update = machine && updateHead(machine, now, updates.goneMs)
  const updating = (weight: UpdateHead["weight"]): HeadState | undefined =>
    machine && update?.weight === weight
      ? {
          status: update.status,
          title: update.title,
          text: update.text,
          action: (update.setup || update.acts.length > 0) && (
            <>
              {update.setup && (
                <div className="w-full min-w-0">
                  <SetupCommand helper={false} />
                </div>
              )}
              <UpdateActs m={machine} head={update} reload={updates.reload} />
            </>
          ),
        }
      : undefined
  const working = updating("work")
  const pressing = updating("bad")
  const calm = updating("plain") ?? releaseHead(release.data)
  const failing = checks?.filter((c) => c.status === "fail") ?? []
  const short = shortOfMemory(checks)
  const full = usage !== undefined && diskFull(usage)
  const version = about?.version ?? ""
  let head: HeadState = {
    status: about ? "ok" : "off",
    title: about ? t("settings.system.ok.title", { version }) : t("settings.system.loading"),
    text:
      about &&
      t(
        checks?.length && checks.every((c) => c.status === "ok")
          ? "settings.system.ok.fine"
          : "settings.system.ok.text",
        { when: saidWhen(about.started, now) },
      ),
  }
  if (working) head = working
  else if (failing.length > 0)
    head = {
      status: "error",
      title: t("settings.system.bad.title", { name: doctorName(failing[0]!.id) }),
      text: t("settings.system.bad.text"),
      action: open("system/log", "settings.system.openLog"),
    }
  else if (pressing) head = pressing
  else if (full)
    head = {
      status: "warn",
      title: t("settings.system.full.title"),
      text: t("settings.system.full.text", { free: bytes(usage.diskFree), total: bytes(usage.diskTotal) }),
      action: open("system/storage", "settings.system.openStorage"),
    }
  else if (night && night.failed > 0 && !night.running)
    head = {
      status: "warn",
      title: t("settings.system.night.title"),
      text: t("settings.system.night.text", { count: night.failed }),
      action: open("system/night", "settings.system.openNight"),
    }
  else if (short)
    head = {
      status: "warn",
      title: t("settings.system.memory.title"),
      text: t("settings.system.memory.text", { free: bytes((short.freeMiB ?? 0) * (1 << 20)) }),
      action: (
        <Act variant="neutral" onClick={() => navigate(phonePath())}>
          {t("a11y.alerts.open")}
        </Act>
      ),
    }
  else if (calm) head = calm

  const recent = state && now / 1000 - state.started < DAY_SECONDS
  const phone = about?.versions.find((v) => v.part === "phone")
  const popcan = about?.versions.find((v) => v.part === "popcan")
  const last = backups?.last
  return (
    <>
      <SystemHead head={head} stopped={recent ? state.stopped : []} />
      <Group title={t("settings.system.versions")}>
        <Row
          label={t("settings.system.popcan")}
          hint={
            releaseText(release.data, now) ??
            (popcan && t("settings.system.versionSince", { when: saidWhen(popcan.since, now) }))
          }
          value={version}
        >
          {release.data && release.data.kind !== "own" && <ReleaseLook reload={release.reload} />}
        </Row>
        <OpenRow
          label={t("settings.system.phone")}
          hint={
            (download?.update && downloadText(download, false)?.title) ||
            (phone && t("settings.system.versionSince", { when: saidWhen(phone.since, now) }))
          }
          href="/phone/android"
        />
        <PageRow
          page="system/night"
          value={
            night &&
            (night.failed > 0 ? (
              <StatusLabel status="error">{t("settings.system.nightFailed", { count: night.failed })}</StatusLabel>
            ) : (
              s.ready &&
              t(s.get("upkeep.every") === "weekly" ? "settings.system.weeklyAt" : "settings.system.dailyAt", {
                time: s.get("upkeep.start"),
              })
            ))
          }
        />
      </Group>
      {machine && <UpdateRows m={machine} now={now} looks={!update?.acts.includes("look")} reload={updates.reload} />}
      <Group title={t("settings.system.server")}>
        {checks && checks.length > 0 && <Health checks={checks} />}
        <PageRow page="system/holes" value={holes && <HolesMark r={holes} />} />
        <PageRow page="system/disks" value={disks && <DisksMark all={disks} now={now} />} />
        <PageRow page="system/storage" value={usage && t("settings.system.free", { size: bytes(usage.diskFree) })} />
        <OpenRow
          label={t("settings.links.backups")}
          hint={
            backups &&
            (last
              ? t(last.status === "failed" ? "settings.system.backupFailed" : "settings.system.backup", {
                  when: saidWhen(last.finished ?? last.created, now),
                })
              : t("settings.system.backupNone"))
          }
          href="/backups"
        />
        <PageRow page="system/log" />
        <Row label={t("settings.system.restart.label")} hint={state && restartHint(state, now)}>
          {state?.possible && (
            <Act disabled={state.busy !== undefined} onClick={() => setAsking(true)}>
              {t("common.action.restart")}
            </Act>
          )}
        </Row>
      </Group>
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        tone="primary"
        title={t("settings.system.restart.question")}
        description={t("settings.system.restart.explain")}
        confirm={t("common.action.restart")}
        onConfirm={() => {
          setAsking(false)
          void attempt(restartPopcan).then((ok) => {
            if (!ok) reload()
          })
        }}
      />
    </>
  )
}
