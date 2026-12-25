import type { RecentTask } from "../api/api.gen"
import { t } from "../i18n"
import { chatPath } from "../pages/agent-model"
import { skillPath } from "../pages/skills-model"
import { taskPath } from "../pages/tasks-model"

export const RUN_QUERY = "run"

/** The page of one row of the list of tasks: the chat, or the run under its task or its skill. */
export function recentPath(r: Pick<RecentTask, "id" | "kind" | "skill" | "task">): string {
  if (r.kind === "chat") return chatPath(r.id)
  return `${r.task ? taskPath(r.task) : skillPath(r.skill)}?${RUN_QUERY}=${encodeURIComponent(r.id)}`
}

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
