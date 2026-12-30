import { StatusDot, type Status } from "@popcan/ui"
import type { PackStep, PackStepDo, PackView } from "../../api/api.gen"
import { t } from "../../i18n"
import { appPath, listPath } from "../apps-model"
import { serverAppPath } from "../server-apps/paths"
import { Act } from "../settings/quiet"
import { canSkip, isGoing, stepWhy } from "./model"
import { Goes } from "./parts"

const DOTS: Readonly<Record<PackStep["state"], Status>> = {
  waits: "off",
  runs: "busy",
  asks: "warn",
  done: "ok",
  failed: "error",
  skipped: "off",
}

/** Where the owner does what the step waits for. */
function Way({ v, step }: { v: PackView; step: PackStep }) {
  const app = v.header.app?.package
  if (step.name === "keys") return <Goes to="/stash">{t("packs.steps.toStash")}</Goes>
  if (step.name === "server") return <Goes to={serverAppPath(v.header.id)}>{t("packs.steps.toServer")}</Goes>
  if (!app) return null
  if (step.code === "no-store" || step.code === "install")
    return <Goes to={listPath("all", "", app)}>{t("packs.steps.toStore")}</Goes>
  if (step.name === "signin" || step.code === "old" || step.code === "signer")
    return <Goes to={appPath(app, step.name === "signin" ? "now" : "app")}>{t("packs.steps.toPhone")}</Goes>
  return null
}

/** How far a pack is, and what to do where it stands still. */
export function Steps({
  v,
  busy,
  onStep,
  onAgent,
}: {
  v: PackView
  busy: boolean
  onStep: (step: PackStepDo) => void
  onAgent: () => void
}) {
  const steps = (v.steps ?? []).filter((s) => s.state !== "skipped")
  if (steps.length === 0) return null
  return (
    <section aria-label={t("packs.steps.title")} className="grid min-w-0 gap-3">
      <h2 className="text-title font-medium">{t("packs.steps.title")}</h2>
      <ol className="grid min-w-0 gap-3">
        {steps.map((s) => {
          const why = stepWhy(s)
          return (
            <li
              key={s.name}
              aria-current={s.state === "runs" || why ? "step" : undefined}
              className="grid grid-cols-[1rem_minmax(0,1fr)] gap-x-3"
            >
              <span className="grid h-6 place-items-center">
                <StatusDot status={DOTS[s.state]} label={null} />
              </span>
              <div className="grid min-w-0 gap-2">
                <p className={s.state === "waits" ? "text-muted-foreground" : undefined}>
                  {t(`packs.steps.${s.name}`)}
                  <span className="sr-only">, {t(`packs.steps.state.${s.state}`)}</span>
                </p>
                {why && (
                  <>
                    <p role="status" className="max-w-[62ch] text-sm text-muted-foreground">
                      {why}
                    </p>
                    <div className="flex min-w-0 flex-wrap gap-2">
                      <Way v={v} step={s} />
                      <Act variant="neutral" loading={busy} onClick={() => onStep({ name: s.name, do: "again" })}>
                        {t(s.state === "asks" ? "packs.steps.goOn" : "packs.steps.again")}
                      </Act>
                      {canSkip(s) && (
                        <Act disabled={busy} onClick={() => onStep({ name: s.name, do: "skip" })}>
                          {t("packs.steps.skip")}
                        </Act>
                      )}
                      {s.state === "failed" && (
                        <Act disabled={busy} onClick={onAgent}>
                          {t("packs.steps.agent")}
                        </Act>
                      )}
                    </div>
                  </>
                )}
              </div>
            </li>
          )
        })}
      </ol>
      {isGoing(v) && <p className="text-sm text-muted-foreground">{t("packs.steps.leave")}</p>}
    </section>
  )
}
