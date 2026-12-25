import type { RecentTask } from "../api/api.gen"
import { t } from "../i18n"

export const RUN_QUERY = "run"

/** The kit's row has four states; a queued run waits, but not for the owner, and a stopped one is over. */
export function recentLook(state: RecentTask["state"]): {
  state: "live" | "waiting" | "failed" | "done"
  waitingLabel?: string
  doneLabel?: string
} {
  if (state === "queued") return { state: "waiting", waitingLabel: t("shell.tasks.queued") }
  if (state === "stopped") return { state: "done", doneLabel: t("shell.tasks.stopped") }
  return { state }
}
