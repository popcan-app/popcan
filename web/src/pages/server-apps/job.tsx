import { useState } from "react"
import { serverJobsStop, systemParallel, type ServerJob } from "../../api/api.gen"
import { t } from "../../i18n"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Phases } from "../machines/progress"
import { Act, Ask } from "../settings/quiet"
import { Away, tried } from "./bits"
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
  const minutes = Math.floor((useNow(MINUTE / 4) - job.started * 1000) / MINUTE)
  const phases = phasesOf(job, to)
  const place = placeIn(phases, job)
  return (
    <Phases phases={phases} work={job}>
      {waits && (
        <p className="max-w-[62ch] text-sm">{job.code === "away" && here && !moves ? <Away>{waits}</Away> : waits}</p>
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
              : job.kind === "install"
                ? "serverapps.job.leaveInstall"
                : "serverapps.job.leave",
          )}
        </span>
        {canCancel(job) && (
          <Act onClick={moves ? () => setAsked(true) : stop}>
            {t(moves ? "serverapps.move.stop.do" : "serverapps.job.stop")}
          </Act>
        )}
      </div>
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("serverapps.move.stop.title")}
        description={t("serverapps.move.stop.text", { title, name: from })}
        confirm={t("serverapps.move.stop.do")}
        tone="primary"
        onConfirm={stop}
      />
    </Phases>
  )
}
