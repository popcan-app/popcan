import { useState } from "react"
import { serverJobsStop, type ServerJob } from "../../api/api.gen"
import { t } from "../../i18n"
import { Phases } from "../machines/progress"
import { Act, Ask } from "../settings/quiet"
import { tried } from "./bits"
import { canCancel, openText, phasesOf, waitsText } from "./model"

export function JobSteps({
  job,
  title,
  from,
  to,
  reload,
}: {
  job: ServerJob
  title: string
  /** The names of the servers of a move */
  from: string
  to: string
  reload: () => void
}) {
  const [asked, setAsked] = useState(false)
  const stop = () => void tried(() => serverJobsStop({ id: job.id }).finally(reload))
  const open = openText(job)
  const waits = waitsText(job)
  const moves = job.kind === "move"
  return (
    <Phases phases={phasesOf(job, to)} work={job}>
      {waits && <p className="max-w-[62ch] text-sm">{waits}</p>}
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
