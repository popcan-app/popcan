import { Progress, StatusDot } from "@popcan/ui"
import { Check, Circle } from "lucide-react"
import { serverJobsStop, type ServerJob } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { Act } from "../settings/quiet"
import { tried } from "./bits"
import { canCancel, whyText } from "./model"

const WORDED = ["check", "pull", "prepare", "stop", "start", "switch", "sweep", "remove"] as const

const known = (step: string): step is (typeof WORDED)[number] => (WORDED as readonly string[]).includes(step)

export function JobSteps({ job, reload }: { job: ServerJob; reload: () => void }) {
  const now = job.steps.indexOf(job.step)
  return (
    <section aria-label={t("serverapps.job.steps")} className="grid min-w-0 gap-4">
      <ol className="grid gap-3">
        {job.steps.filter(known).map((step) => {
          const at = job.steps.indexOf(step)
          return (
            <li key={step} aria-current={at === now ? "step" : undefined} className="grid min-w-0 gap-1.5 text-sm">
              <span className={at > now ? "flex items-center gap-3 text-muted-foreground" : "flex items-center gap-3"}>
                <span aria-hidden className="grid size-4 shrink-0 place-items-center [&_svg]:size-4">
                  {at < now ? (
                    <Check />
                  ) : at === now ? (
                    <StatusDot status="busy" label={null} />
                  ) : (
                    <Circle className="opacity-40" />
                  )}
                </span>
                <span>{t(`serverapps.step.${step}`)}</span>
                {at <= now && (
                  <span className="sr-only">{t(at < now ? "serverapps.job.stepDone" : "serverapps.job.stepNow")}</span>
                )}
              </span>
              {step === "pull" && at === now && job.total > 0 && (
                <span className="ms-7 grid gap-1">
                  <Progress value={job.bytes} max={job.total} label={t("serverapps.step.pull")} />
                  <span className="text-xs text-muted-foreground tabular-nums">
                    {t("serverapps.job.pulled", { done: bytes(job.bytes), total: bytes(job.total) })}
                  </span>
                </span>
              )}
            </li>
          )
        })}
      </ol>
      {job.code !== "" && <p className="max-w-[62ch] text-sm">{whyText(job.code)}</p>}
      <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
        <span role={job.stopping ? "status" : undefined}>
          {t(job.stopping ? "serverapps.job.stopping" : "serverapps.job.leave")}
        </span>
        {canCancel(job) && (
          <Act onClick={() => void tried(() => serverJobsStop({ id: job.id }).finally(reload))}>
            {t("serverapps.job.stop")}
          </Act>
        )}
      </div>
    </section>
  )
}
