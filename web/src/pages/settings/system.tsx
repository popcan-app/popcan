import { cn, Progress, StatusDot, StatusLabel, type Status } from "@popcan/ui"
import { ChevronDown } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import {
  backupsStatus,
  storageUsage,
  systemAbout,
  systemDoctor,
  upkeepStatus,
  type AdminCheck,
  type AdminRestart,
  type AdminStopped,
} from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { chatPath, runPath } from "../addresses"
import type { BodyProps } from "./body"
import { settingsPath } from "./map"
import { diskFull } from "./model"
import { Act, Ask, Group, OpenRow, PageRow, Row } from "./quiet"
import { useRestart, type RestartPhase } from "./restart"
import { saidWhen } from "./said"

const RESTART_COMMAND = "podman restart popcan"

const doctorKeys: Readonly<Record<string, MessageKey>> = {
  binder: "settings.panel.doctor.binder",
  "dma-heap": "settings.panel.doctor.dmaHeap",
  "cgroup-v2": "settings.panel.doctor.cgroupV2",
  docker: "settings.panel.doctor.docker",
  memory: "settings.panel.doctor.memory",
  phone: "settings.panel.doctor.phone",
  "nft-tproxy": "settings.panel.doctor.nftTproxy",
}

function doctorName(id: string): string {
  const key = Object.hasOwn(doctorKeys, id) ? doctorKeys[id] : undefined
  return key ? t(key) : id
}

const DOT: Record<AdminCheck["status"], Status> = { ok: "ok", warn: "warn", fail: "error" }

function Health({ checks }: { checks: readonly AdminCheck[] }) {
  const bad = checks.filter((c) => c.status !== "ok")
  const worst: Status = bad.some((c) => c.status === "fail") ? "error" : bad.length > 0 ? "warn" : "ok"
  const [toggled, setToggled] = useState<boolean>()
  const open = toggled ?? worst === "error"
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
  text?: string
  action?: ReactNode
}

function SystemHead({ head, phase, stopped }: { head: HeadState; phase: RestartPhase; stopped: AdminStopped[] }) {
  return (
    <section className="grid min-w-0 gap-4">
      <div className="grid min-w-0 gap-1.5" role="status">
        <h3 className="flex min-w-0 items-baseline gap-2.5 text-lg font-medium tracking-tight">
          <StatusDot status={head.status} label={null} className="-translate-y-px" />
          <span className="min-w-0 [overflow-wrap:anywhere]">{head.title}</span>
        </h3>
        {head.text && <p className="max-w-[60ch] ps-4.5 text-base text-muted-foreground">{head.text}</p>}
      </div>
      {phase === "restarting" && (
        <div className="ps-4.5">
          <Progress label={t("settings.system.restarting.title")} value={null} />
        </div>
      )}
      {phase === "lost" && (
        <ul className="grid max-w-[60ch] list-disc gap-2 ps-9 text-sm">
          <li>{t("settings.system.lost.power")}</li>
          <li>{t("settings.system.lost.network")}</li>
          <li>{t("settings.system.lost.command", { command: RESTART_COMMAND })}</li>
        </ul>
      )}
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
  const night = useQuery("settings-upkeep", () => upkeepStatus(), 60_000).data
  const backups = useQuery("backups-status", () => backupsStatus()).data
  const { state, phase, restart, retry } = useRestart()
  const [asking, setAsking] = useState(false)

  const failing = checks?.filter((c) => c.status === "fail") ?? []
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
  if (phase === "restarting")
    head = {
      status: "busy",
      title: t("settings.system.restarting.title"),
      text: t("settings.system.restarting.text"),
    }
  else if (phase === "lost")
    head = {
      status: "error",
      title: t("settings.system.lost.title"),
      text: t("settings.system.lost.text"),
      action: (
        <Act variant="neutral" onClick={retry}>
          {t("settings.system.lost.retry")}
        </Act>
      ),
    }
  else if (failing.length > 0)
    head = {
      status: "error",
      title: t("settings.system.bad.title", { name: doctorName(failing[0]!.id) }),
      text: t("settings.system.bad.text"),
      action: open("system/log", "settings.system.openLog"),
    }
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
  else if (phase === "back" && state)
    head = {
      status: "ok",
      title: t("settings.system.back.title"),
      text: t("settings.system.back.text", { when: saidWhen(state.started, now) }),
    }

  const away = phase === "restarting" || phase === "lost"
  const recent = state && now / 1000 - state.started < DAY_SECONDS
  const phone = about?.versions.find((v) => v.part === "phone")
  const popcan = about?.versions.find((v) => v.part === "popcan")
  const last = backups?.last
  return (
    <>
      <SystemHead head={head} phase={phase} stopped={!away && recent ? state.stopped : []} />
      {!away && (
        <>
          <Group title={t("settings.system.versions")}>
            <Row
              label={t("settings.system.popcan")}
              hint={popcan && t("settings.system.versionSince", { when: saidWhen(popcan.since, now) })}
              value={version}
            />
            <OpenRow
              label={t("settings.system.phone")}
              hint={phone && t("settings.system.versionSince", { when: saidWhen(phone.since, now) })}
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
          <Group title={t("settings.system.server")}>
            {checks && checks.length > 0 && <Health checks={checks} />}
            <PageRow
              page="system/storage"
              value={usage && t("settings.system.free", { size: bytes(usage.diskFree) })}
            />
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
        </>
      )}
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        tone="primary"
        title={t("settings.system.restart.question")}
        description={t("settings.system.restart.explain")}
        confirm={t("common.action.restart")}
        onConfirm={() => {
          setAsking(false)
          restart()
        }}
      />
    </>
  )
}
