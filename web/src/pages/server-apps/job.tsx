import { cn, Progress } from "@popcan/ui"
import { Check } from "lucide-react"
import { useState, type ReactNode } from "react"
import { serverJobsStop, systemParallel, type ServerJob } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Phases } from "../machines/progress"
import { Act, Ask } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { Away, tried } from "./bits"
import { percentOf } from "./shop-model"
import { canCancel, openText, phasesOf, placeIn, waitsText } from "./model"

const LONG = 3
const MINUTE = 60_000
/** Percent of the time in which something waited for the disk */
const BUSY = 20

/** What takes long says that it goes on, how far it is and, when it is so, that the disk is slow. */
function Long({ minutes, step, steps, here }: { minutes: number; step: number; steps: number; here: boolean }) {
  const disk = useQuery("system-parallel", () => systemParallel(), MINUTE / 4).data?.pressure?.disk ?? 0
  return (
    <p className="max-w-[62ch] text-sm">
      {here && disk >= BUSY && `${t("serverapps.job.slowDisk")} `}
      {t("serverapps.job.long", { minutes, step, steps })}
    </p>
  )
}

const INSTALLS = [
  { label: "serverapps.phase.download", steps: ["check", "pull"], says: "serverapps.work.checking" },
  { label: "serverapps.work.unpack", steps: ["prepare", "stop"], says: "serverapps.work.unpacking" },
  { label: "serverapps.step.start", steps: ["start"], says: "serverapps.work.starting" },
  { label: "serverapps.work.finish", steps: ["switch", "sweep"], says: "serverapps.work.finishing" },
] as const

/** An installation as one line that fills, with its few steps in words below. */
function Installing({ job, title, children }: { job: ServerJob; title: string; children: ReactNode }) {
  const at = INSTALLS.findIndex((p) => p.steps.some((s) => s === job.step))
  const percent = percentOf(job)
  return (
    <section aria-label={t("serverapps.working.install")} className="grid min-w-0 gap-3.5">
      <Progress value={percent} label={t("serverapps.shop.installing", { title })} />
      <p role="status" className="text-base tabular-nums">
        {percent === null
          ? t(INSTALLS[at]?.says ?? "serverapps.working.install")
          : t("machines.progress.size", { done: bytes(Math.min(job.bytes, job.total)), total: bytes(job.total) })}
      </p>
      <ol className="flex flex-wrap gap-x-6 gap-y-1.5 text-sm text-muted-foreground">
        {INSTALLS.map(({ label }, n) => (
          <li
            key={label}
            aria-current={n === at ? "step" : undefined}
            className={cn("flex items-center gap-1.5", n === at && "font-medium text-foreground")}
          >
            {n < at ? (
              <Check aria-hidden className="size-3.5" />
            ) : (
              <span aria-hidden className={cn("size-1.5 rounded-full", n === at ? "bg-foreground" : "bg-control")} />
            )}
            {t(label)}
            {n < at && <span className="sr-only">, {t("machines.progress.done")}</span>}
          </li>
        ))}
      </ol>
      {children}
    </section>
  )
}

export function JobSteps({
  job,
  title,
  from,
  to,
  here,
  reload,
}: {
  job: ServerJob
  title: string
  /** The names of the servers of a move */
  from: string
  to: string
  /** The app is on the server of Popcan itself */
  here: boolean
  reload: () => void
}) {
  const [asked, setAsked] = useState(false)
  const stop = () => void tried(() => serverJobsStop({ id: job.id }).finally(reload))
  const open = openText(job)
  const waits = waitsText(job)
  const moves = job.kind === "move"
  const installs = job.kind === "install"
  const now = useNow(MINUTE / 4)
  const minutes = Math.floor((now - job.started * 1000) / MINUTE)
  const phases = phasesOf(job, to)
  const place = placeIn(phases, job)
  const rest = (
    <>
      {waits && (
        <p className="max-w-[62ch] text-sm">
          {job.code === "away" && here && !moves ? <Away>{waits}</Away> : waits}
          {job.waitsSince && ` ${t("serverapps.job.since", { when: saidWhen(job.waitsSince, now) })}`}
        </p>
      )}
      {!waits && !job.stopping && minutes >= LONG && place.step > 0 && (
        <Long minutes={minutes} {...place} here={here} />
      )}
      {open && !job.stopping && <p className="max-w-[62ch] text-sm">{open}</p>}
      <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
        <span role={job.stopping ? "status" : undefined}>
          {t(
            job.stopping
              ? "serverapps.job.stopping"
              : installs
                ? "serverapps.job.leaveInstall"
                : "serverapps.job.leave",
          )}
        </span>
        {canCancel(job) && (
          <Act onClick={moves || installs ? () => setAsked(true) : stop}>
            {t(moves ? "serverapps.move.stop.do" : "serverapps.job.stop")}
          </Act>
        )}
      </div>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t(installs ? "serverapps.work.stopTitle" : "serverapps.move.stop.title")}
        description={installs ? t("serverapps.work.stopText") : t("serverapps.move.stop.text", { title, name: from })}
        confirm={t(installs ? "serverapps.work.stop" : "serverapps.move.stop.do")}
        tone="primary"
        onConfirm={stop}
      />
    </>
  )
  return installs ? (
    <Installing job={job} title={title}>
      {rest}
    </Installing>
  ) : (
    <Phases phases={phases} work={job}>
      {rest}
    </Phases>
  )
}
